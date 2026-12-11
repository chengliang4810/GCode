package desktop

import (
	"fmt"
	"runtime"
	"strings"
	"unicode"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/workflow"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

type promptChoice struct {
	ref         contracts.PromptReference
	description string
}

type promptShapeKey struct {
	label string
	font  ui.Font
}

// TODO(mygo 1.0): ui.TextLayout is gone: lay text out with ui.ShapeText(s, style, width) (p.ShapeText in a Draw) and paint it with p.Text(l, x, y, color)
type promptShape struct {
	layout        *ui.TextLayout
	width, ascent float32
}

// workflowCommandName 是内置工作流命令的名字。它是保留字：同名用户命令
// 既不列出也不展开。
const workflowCommandName = "workflow"

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// Document owns text, atomic references, selection and attributed undo.
// No UI Element or Context survives a frame.
type promptEditor struct {
	scope, raw     string
	doc            *richtext.Document
	state          richtext.EditorState
	history        promptHistory
	start, end     int
	query, trigger string
	dismissed      string
	open           bool
	selected       int
	choices        []promptChoice
	list           ui.ListState
	panel          ui.Handle
	// blockedReason is the inline reason the send key last met. It holds only
	// while the composer still reports that reason, so fixing the condition
	// clears it on the next snapshot without a timer or a toast.
	blockedReason   string
	teamChoiceScope string
}

func (a *App) promptReferenceLabel(ref contracts.PromptReference) string {
	if ref.Kind == "command" {
		switch ref.ID {
		case "init":
			return a.t("Init")
		case "goal":
			return a.t("Goal mode")
		case "compact":
			return a.t("Compact")
		case "team-creator":
			return a.t("Create team")
		case workflowCommandName:
			return a.t("Workflow")
		}
	}
	return ref.Label
}

func (a *App) promptDisplay(raw string) string {
	var display strings.Builder
	for _, part := range contracts.ParsePrompt(raw) {
		if part.Reference == nil {
			display.WriteString(part.Text)
		} else {
			display.WriteString(a.promptReferenceLabel(*part.Reference))
		}
	}
	return display.String()
}

func promptCanonical(text richtext.Text) string {
	var out strings.Builder
	for _, run := range text.Runs(0, text.Len()) {
		if parts := contracts.ParsePrompt(run.Attributes.Tag); len(parts) == 1 && parts[0].Reference != nil && run.Attributes.Attachment != nil {
			for _, char := range run.Text {
				if char == richtext.ObjectReplacement {
					out.WriteString(run.Attributes.Tag)
				} else {
					out.WriteRune(char)
				}
			}
		} else {
			out.WriteString(run.Text)
		}
	}
	return out.String()
}

func (a *App) promptAttachment(ref contracts.PromptReference) *richtext.Attachment {
	attachment := &richtext.Attachment{URL: ref.Markdown(), Data: ref}
	a.stylePromptAttachment(attachment, ref)
	return attachment
}

func (a *App) stylePromptAttachment(attachment *richtext.Attachment, ref contracts.PromptReference) {
	// Reference chips are atomic inline objects; embedded line breaks must not
	// paint outside their single-baseline box. Keep the original label in ref.
	label := strings.Join(strings.Fields(a.promptReferenceLabel(ref)), " ")
	attachment.Name = label
	size := float32(a.state.Settings.Appearance.FontSize)
	if size <= 0 {
		size = design.UIFontSize
	}
	font := ui.Font{Family: design.Font(a.state.Settings.Appearance.Font), Size: size, Weight: 500}
	key := promptShapeKey{label, font}
	shape, found := a.promptShapes[key]
	if !found {
		// TODO(mygo 1.0): ui.ShapeText takes style attributes in place of a ui.Font in 1.0: s.Of(s.Font(family), s.FontSize(size), s.FontWeight(weight), s.Italic(…), s.FontFeatures(…), s.LineHeight(…))
		shape.layout = ui.ShapeText(label, font, 0)
		shape.width, _ = shape.layout.Size()
		shape.ascent = font.Metrics().Ascent
		if lines := shape.layout.Lines(); len(lines) > 0 {
			shape.ascent = lines[0].Baseline
		}
		if a.promptShapes == nil || len(a.promptShapes) >= 128 {
			a.promptShapes = make(map[promptShapeKey]promptShape)
		}
		a.promptShapes[key] = shape
	}
	layout, width := shape.layout, shape.width
	// The editor seats an attachment's box on the line's baseline: the box
	// reaches up by its height and never below it. The box's height is the
	// label's ascent, so the label's baseline is the line's baseline, and the
	// chip's icon, drawn on the same baseline, sits with the text beside it.
	ascent := shape.ascent
	attachment.Width, attachment.Height = width+size+5, ascent
	attachment.Draw = func(painter *ui.Painter, bounds ui.Rect) {
		baseline := bounds.Y + bounds.H
		if glyph := assets.Icon(promptGlyph(ref)); glyph != nil {
			painter.Icon(glyph, ui.Rect{X: bounds.X, Y: baseline - size*.86, W: size, H: size}, a.palette.Muted)
		}
		painter.TextLayout(layout, bounds.X+size+5, bounds.Y, a.palette.Muted)
	}
}

func (a *App) promptText(raw string) richtext.Text {
	text := richtext.NewText("")
	for _, part := range contracts.ParsePrompt(raw) {
		if part.Reference == nil {
			text = text.ReplaceString(text.Len(), text.Len(), part.Text, richtext.Attributes{})
		} else {
			text = text.ReplaceString(text.Len(), text.Len(), string(richtext.ObjectReplacement), richtext.Attributes{
				Tag: part.Reference.Markdown(), Attachment: a.promptAttachment(*part.Reference),
			})
		}
	}
	return text
}

func (a *App) syncPrompt(s *promptEditor, raw string) {
	text := a.promptText(raw)
	if s.doc == nil {
		s.doc = richtext.NewDocument(text)
	} else {
		s.doc.SetText(text)
	}
	s.raw = raw
	s.state = richtext.EditorState{}
	s.history = promptHistory{}
}

func promptMeasureSpans(s *promptEditor, display string) []ui.Span {
	var objects []*richtext.Attachment
	for _, run := range s.doc.Text().Runs(0, s.doc.Text().Len()) {
		if run.Attributes.Attachment != nil {
			objects = append(objects, run.Attributes.Attachment)
		}
	}
	var spans []ui.Span
	var text strings.Builder
	index := 0
	flush := func() {
		if text.Len() > 0 {
			spans = append(spans, ui.Span{Text: text.String()})
			text.Reset()
		}
	}
	for _, char := range display {
		if char == richtext.ObjectReplacement && index < len(objects) {
			flush()
			attachment := objects[index]
			spans = append(spans, ui.Span{Text: string(char), ObjectWidth: attachment.Width, ObjectHeight: attachment.Height})
			index++
		} else {
			text.WriteRune(char)
		}
	}
	flush()
	return spans
}

func promptQuery(text string, caret int) (start int, trigger, query string, ok bool) {
	runes := []rune(text)
	if caret < 0 || caret > len(runes) {
		return
	}
	start = caret
	for start > 0 && !unicode.IsSpace(runes[start-1]) {
		start--
	}
	if start == caret || runes[start] != '/' && runes[start] != '@' {
		return
	}
	trigger, query, ok = string(runes[start]), string(runes[start+1:caret]), true
	return
}

func (a *App) promptChoices(trigger, query, sessionID string) []promptChoice {
	if trigger != "/" && trigger != "@" {
		return nil
	}
	query = strings.ToLower(query)
	var result []promptChoice
	add := func(kind, id, label, description string) {
		if query == "" || strings.Contains(strings.ToLower(label), query) ||
			strings.Contains(strings.ToLower(id), query) || strings.Contains(strings.ToLower(description), query) {
			result = append(result, promptChoice{contracts.PromptReference{Kind: kind, ID: id, Label: label}, description})
		}
	}
	if trigger == "/" {
		builtin := func(id, description string) {
			add("command", id, a.promptReferenceLabel(contracts.PromptReference{Kind: "command", ID: id}), a.t(description))
		}
		builtin("init", "Create workspace instructions")
		builtin("goal", "Start a goal")
		builtin("compact", "Compact conversation context")
		builtin("team-creator", "Build a team you can reuse")
		if workflowCommandOffered(a.state.Settings.WorkflowMode) {
			builtin(workflowCommandName, "Design and run a workflow")
		}
		for _, entry := range a.state.UserResources.Commands {
			if entry.Enabled && !builtinCommandName(entry.Name) {
				add("command", entry.Name, entry.Name, entry.Description)
			}
		}
		for _, entry := range a.state.UserResources.Skills {
			if entry.Enabled {
				add("skill", entry.ID, entry.Name, entry.Description)
			}
		}
	}
	if trigger == "@" {
		for _, entry := range a.state.UserResources.MCPServers {
			if entry.Enabled {
				add("mcp", entry.ID, entry.Name, "MCP")
			}
		}
		projectID := a.projectID
		for _, session := range a.state.Sessions {
			if session.ID == sessionID {
				projectID = session.ProjectID
				break
			}
		}
		for _, team := range a.state.TeamTemplateChoices[contracts.TeamTemplateChoiceScope(sessionID, projectID)] {
			label := a.t("Global team")
			if team.Scope == "project" {
				label = a.t("Project team")
			}
			add("team", team.ID, team.Name, label)
		}
		pluginLabel, sessionLabel := a.t("Plugin"), a.t("Conversation")
		for _, plugin := range a.state.Plugins.Installed {
			if plugin.Enabled {
				add("plugin", plugin.ID, plugin.Name, pluginLabel)
			}
		}
		for _, session := range a.state.Sessions {
			if session.ID != sessionID && session.TopLevel() {
				add("session", session.ID, session.Title, sessionLabel)
			}
		}
		for _, file := range a.state.Files {
			if projectID != "" && file.ProjectID == projectID && file.Kind != "directory" && file.Path != "" {
				add("file", file.Path, file.Name, file.Path)
			}
		}
	}
	return result
}

func (s *promptEditor) signature() string {
	return fmt.Sprintf("%s:%d:%d", s.raw, s.start, s.end)
}

func (a *App) completePrompt(s *promptEditor, choice promptChoice, draft *string) {
	end := s.end
	text := []rune(s.doc.Text().String())
	// Consume only the matching remainder of a partially typed candidate.
	// A bare trigger before existing prose must never delete that prose.
	if s.query != "" {
		query := strings.ToLower(s.query)
		for _, candidate := range []string{choice.ref.ID, choice.ref.Label} {
			name := []rune(candidate)
			if !strings.HasPrefix(strings.ToLower(candidate), query) {
				continue
			}
			tail := name[len([]rune(s.query)):]
			if len(tail) > 0 && end+len(tail) <= len(text) && strings.EqualFold(string(text[end:end+len(tail)]), string(tail)) {
				end += len(tail)
				break
			}
		}
	}
	s.doc.Edit(func(edit *richtext.Edit) {
		edit.ReplaceString(s.start, end, string(richtext.ObjectReplacement), richtext.Attributes{Tag: choice.ref.Markdown(), Attachment: a.promptAttachment(choice.ref)})
		edit.ReplaceString(s.start+1, s.start+1, " ", richtext.Attributes{})
		edit.Select(s.start+2, s.start+2)
	})
	s.raw = promptCanonical(s.doc.Text())
	*draft = s.raw
	s.open = false
	s.dismissed = s.signature()
}

func (a *App) preparePromptEditor(p composerSurfaceProps) *promptEditor {
	s := &p.controls.prompt
	scope := p.controls.sessionID
	if s.scope != scope {
		*s = promptEditor{scope: scope}
	}
	if s.raw != *p.draft || s.doc == nil {
		a.syncPrompt(s, *p.draft)
	}
	return s
}

func (a *App) promptInput(input ui.Element, p composerSurfaceProps, s *promptEditor) {
	s.raw = promptCanonical(s.doc.Text())
	*p.draft = s.raw
	for _, run := range s.doc.Text().Runs(0, s.doc.Text().Len()) {
		parts := contracts.ParsePrompt(run.Attributes.Tag)
		if len(parts) == 1 && parts[0].Reference != nil && run.Attributes.Attachment != nil {
			a.stylePromptAttachment(run.Attributes.Attachment, *parts[0].Reference)
		}
	}
	start, end := s.doc.Selection()
	oldStart, oldEnd, oldQuery := s.start, s.end, s.query
	var ok bool
	s.start, s.trigger, s.query, ok = promptQuery(s.doc.Text().String(), end)
	s.end = end
	s.choices = a.promptChoices(s.trigger, s.query, p.controls.sessionID)
	s.open = ok && !s.state.Composing && start == end && (p.input.FocusWithin() || s.panel.FocusWithin()) && s.dismissed != s.signature()
	if s.open && s.trigger == "@" {
		sessionID, projectID := p.controls.sessionID, a.projectID
		scope := contracts.TeamTemplateChoiceScope(sessionID, projectID)
		if scope != s.teamChoiceScope {
			s.teamChoiceScope = scope
			a.dispatch(contracts.Command{Kind: "team.template.choices",
				Team: &contracts.TeamCommand{SessionID: sessionID, ProjectID: projectID}})
		}
	} else {
		s.teamChoiceScope = ""
	}
	if oldStart != s.start || oldEnd != s.end || oldQuery != s.query {
		s.selected = 0
	}
	if len(s.choices) > 0 {
		s.selected = min(s.selected, len(s.choices)-1)
	}
}

func (a *App) promptKey(p composerSurfaceProps, s *promptEditor, key ui.Key, mods ui.Modifiers, font ui.Font, textWidth float32) bool {
	if s.state.Composing {
		// IME confirmation belongs to the editor and must never send a draft.
		return key == ui.KeyEnter
	}
	if s.open && mods == 0 {
		switch key {
		case ui.KeyUp, ui.KeyDown:
			if count := len(s.choices); count > 0 {
				delta := 1
				if key == ui.KeyUp {
					delta = -1
				}
				s.selected = (s.selected + delta + count) % count
				s.list.ScrollIntoView(s.selected)
				return true
			}
		case ui.KeyEnter, ui.KeyTab:
			switch {
			case len(s.choices) > 0:
				a.completePrompt(s, s.choices[s.selected], p.draft)
				return true
			case key == ui.KeyTab:
				// Tab keeps its editing meaning once the query matches nothing.
				return true
			default:
				// Nothing to complete: a complete prompt such as an absolute
				// path must still be sendable without dismissing the picker.
				s.dismissed, s.open = s.signature(), false
			}
		case ui.KeyEscape:
			s.dismissed, s.open = s.signature(), false
			return true
		}
	}
	if mods == 0 && (key == ui.KeyUp || key == ui.KeyDown) {
		return a.browsePromptHistory(s, p.draft, key, font, textWidth)
	}
	if mods == 0 && (key == ui.KeyTab || key == ui.KeyEscape) {
		if suggestion := a.inlinePrediction(p); suggestion != "" && s.doc.Text().Len() == 0 {
			a.predictions[p.controls.sessionID].dismissed = true
			if key == ui.KeyTab {
				s.doc.Insert(a.promptText(suggestion))
				s.raw = promptCanonical(s.doc.Text())
				*p.draft = s.raw
			}
			return true
		}
	}
	if key == ui.KeyEscape && mods == 0 && p.stopWithEscape && p.running && p.onStop != nil {
		p.onStop()
		return true
	}
	behavior := a.state.Settings.General.SendBehavior
	shift := behavior == "shiftEnter" || behavior == "Shift+Enter"
	mod := behavior == "modEnter" || behavior == "mod-enter"
	if key == ui.KeyEnter && ((!shift && !mod && mods == 0) || (shift && mods == ui.Shift) || (mod && modEnterAccepted(mods, runtime.GOOS))) {
		s.raw = promptCanonical(s.doc.Text())
		*p.draft = s.raw
		if p.onSend(s.raw) {
			s.blockedReason = ""
			a.syncPrompt(s, *p.draft)
		} else {
			// The send path refused: keep the draft and say why instead of
			// leaving the key silent.
			s.blockedReason = p.sendBlockReason
		}
		return true
	}
	return false
}

// modEnterAccepted reports whether the held modifiers submit in modEnter mode:
// Command on macOS and Control elsewhere, as the setting names them.
func modEnterAccepted(mods ui.Modifiers, goos string) bool {
	if goos == "darwin" {
		return mods == ui.Super
	}
	return mods == ui.Ctrl
}

// sendBlockedHint is the reason to show under the composer, if any. The frame
// that finds the reason gone drops it, so a correction hides it by itself.
func (a *App) sendBlockedHint(s *promptEditor, reason string) string {
	if reason != "" && s.blockedReason == reason {
		return reason
	}
	s.blockedReason = ""
	return ""
}

func (a *App) promptPanel(anchor ui.Element, p composerSurfaceProps, s *promptEditor) {
	c := ui.Current()
	if !s.open {
		return
	}
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep s.open in a *ui.Signal and pass it
	ui.PopoverBase(anchor, &s.open, func(panel ui.Element) {
		// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
		panel.Key("prompt-picker").Bind(&s.panel)
		budget := promptMenuHeight(panel, anchor)
		designsystem.SelectPopup(panel).Width(min(float32(420), max(float32(160), anchor.Bounds().W))).MaxHeight(budget).
			AttachTo(anchor, style.AnchorTopStart, style.AnchorBottomStart).Margin(0, 0, 6, 0).SnapToWindow(8)
		panel.Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(s.choices) == 0 {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("No matching resources")).Style(style.Padding(8), style.TextColor(a.palette.Muted))
				return
			}
			s.list.Key = func(i int) any { return s.choices[i].ref.Kind + ":" + s.choices[i].ref.ID }
			// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
			// TODO(mygo 1.0): .MaxHeight(max(0, min(290, budget-10))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.List(&s.list, len(s.choices), func(i int) {
				choice := s.choices[i]
				key := "prompt-choice:" + choice.ref.Kind + ":" + choice.ref.ID
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				button := designsystem.PromptChoice(c.Key(key), i == s.selected).FillWidth().Label(choice.ref.Label)
				button.Children(func() {
					icon(promptGlyph(choice.ref), 15)
					// 名称是这一行的主标识：它按内容定宽、不参与压缩，中间
					// 的空档吃掉剩余宽度，长描述只能压缩自己。否则一条长
					// 描述会把名称挤成省略号，候选行看起来没有名字。
					ui.Text(choice.ref.Label).Style(style.MinWidth(0), style.NoShrink(true), style.SingleLine(true))
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if choice.description != "" {
						ui.Box().Style(style.Grow(1))
						// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(choice.description).Style(style.MinWidth(0), style.Shrink(1), style.SingleLine(true), style.TextColor(a.palette.Muted))
					}
				})
				button.OnClick(func() {
					a.completePrompt(s, choice, p.draft)
					p.input.Focus()
				})
			}).Style(style.MaxHeight(max(0, min(290, budget-10))), style.Width(style.Fill))
		})
		// TODO(mygo 1.0): Dismissed() is gone: overlays close by their open signal
		if panel.Dismissed() {
			s.dismissed = s.signature()
		}
	})
}

// builtinCommandName 报告一个名字是否被内置命令占用。内置命令是保留字：
// 同名用户命令既不列出也不展开，插件不能顶替它们的含义。
func builtinCommandName(name string) bool {
	switch name {
	case "init", "goal", "compact", "team-creator", workflowCommandName:
		return true
	}
	return false
}

// workflowCommandOffered 报告命令菜单要不要给出工作流入口。关闭模式连
// 名字都不出现，已有运行仍可查看。
func workflowCommandOffered(mode string) bool {
	return workflow.NormalizeMode(mode) != contracts.WorkflowModeDisabled
}

func promptGlyph(ref contracts.PromptReference) string {
	switch ref.Kind {
	case "skill":
		return "magic-stick-3"
	case "mcp":
		return "remote-server"
	case "file":
		return "document"
	case "session":
		return "chat-round-line"
	case "plugin":
		return "command"
	case "team":
		return "bot"
	}
	if ref.ID == "goal" {
		return "checklist"
	}
	if ref.ID == workflowCommandName {
		return "git-branch"
	}
	return "terminal"
}
