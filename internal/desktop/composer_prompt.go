package desktop

import (
	"fmt"
	"runtime"
	"slices"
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

type promptShape struct {
	paint         func(*ui.Painter, float32, float32, style.Color)
	lines         int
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
	preedit        string
	history        promptHistory
	start, end     int
	query, trigger string
	dismissed      string
	open           bool
	selected       int
	choices        []promptChoice
	menuRevision   *ui.Signal[uint64]
	menuFocused    bool
	// blockedReason is the inline reason the send key last met. It holds only
	// while the composer still reports that reason, so fixing the condition
	// clears it on the next snapshot without a timer or a toast.
	blockedReason   *ui.Signal[string]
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
		layout := ui.ShapeText(label, style.Of(style.Font(font.Family), style.FontSize(font.Size), style.FontWeight(font.Weight)), 0)
		shape.width = layout.Width
		shape.lines = len(layout.Lines)
		shape.ascent = font.Metrics().Ascent
		if shape.lines > 0 {
			shape.ascent = layout.Lines[0].Baseline
		}
		shape.paint = func(p *ui.Painter, x, y float32, color style.Color) {
			p.Text(layout, x, y, color)
		}
		if a.promptShapes == nil || len(a.promptShapes) >= 128 {
			a.promptShapes = make(map[promptShapeKey]promptShape)
		}
		a.promptShapes[key] = shape
	}
	// The editor seats an attachment's box on the line's baseline: the box
	// reaches up by its height and never below it. The box's height is the
	// label's ascent, so the label's baseline is the line's baseline, and the
	// chip's icon, drawn on the same baseline, sits with the text beside it.
	ascent := shape.ascent
	attachment.Width, attachment.Height = shape.width+size+5, ascent
	// A drop that repeats a reference already in the draft lights this chip
	// instead of adding a second one, so the answer is where the user is
	// looking (section 8).
	markdown := ref.Markdown()
	attachment.Draw = func(painter *ui.Painter, bounds ui.Rect) {
		baseline := bounds.Y + bounds.H
		ink := a.palette.Muted
		if a.promptFlash == markdown {
			ink = a.palette.Accent
		}
		if glyph := assets.Icon(promptGlyph(ref)); glyph != nil {
			painter.Icon(glyph, ui.Rect{X: bounds.X, Y: baseline - size*.86, W: size, H: size}, ink)
		}
		shape.paint(painter, bounds.X+size+5, bounds.Y, ink)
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
	s.preedit = ""
	s.history = promptHistory{}
}

func (s *promptEditor) displayText() string {
	text := s.doc.Text().String()
	if s.preedit == "" {
		return text
	}
	anchor, caret := s.doc.Selection()
	runes := []rune(text)
	start, end := min(anchor, caret), max(anchor, caret)
	return string(runes[:start]) + s.preedit + string(runes[end:])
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
		projectID := a.promptProjectID(sessionID)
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

func (a *App) promptProjectID(sessionID string) string {
	for _, session := range a.state.Sessions {
		if session.ID == sessionID {
			return session.ProjectID
		}
	}
	return a.projectID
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
	s.refreshMenu()
}

func (a *App) preparePromptEditor(p composerSurfaceProps) *promptEditor {
	s := &p.controls.prompt
	scope := p.controls.sessionID
	if s.scope != scope {
		*s = promptEditor{scope: scope}
	}
	if s.menuRevision == nil {
		s.menuRevision = ui.NewSignal(uint64(0))
		s.blockedReason = ui.NewSignal("")
	}
	if s.raw != *p.draft || s.doc == nil {
		a.syncPrompt(s, *p.draft)
	}
	return s
}

func (s *promptEditor) refreshMenu() {
	if s.menuRevision != nil {
		s.menuRevision.Update(func(revision uint64) uint64 { return revision + 1 })
	}
}

func (a *App) promptInput(focused bool, p composerSurfaceProps, s *promptEditor) {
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
	s.open = ok && s.preedit == "" && start == end && (focused || s.menuFocused) && s.dismissed != s.signature()
	if s.open && s.trigger == "@" {
		sessionID := p.controls.sessionID
		projectID := a.promptProjectID(sessionID)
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
	s.refreshMenu()
}

func (a *App) promptKey(p composerSurfaceProps, s *promptEditor, key ui.Key, mods ui.Modifiers, font ui.Font, textWidth float32) bool {
	// The rich-text editor's link command also uses Mod+K. Give the
	// configured command palette binding priority while composing.
	if !a.shortcutRecording() {
		for _, binding := range a.state.Settings.Shortcuts {
			if binding.ID == "commandPalette" {
				bindingMods, bindingKey, ok := parseSettingsShortcut(binding.Keys)
				if ok && bindingMods == mods && bindingKey == key {
					a.toggleCommandPalette()
					return true
				}
				break
			}
		}
	}
	if s.preedit != "" {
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
				s.refreshMenu()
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
				s.refreshMenu()
			}
		case ui.KeyEscape:
			s.dismissed, s.open = s.signature(), false
			s.refreshMenu()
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
			a.publishTranscriptUpdates()
			return true
		}
	}
	if key == ui.KeyEscape && mods == 0 && a.state.Settings.General.StopWithEscape && p.isRunning() && p.onStop != nil {
		if p.stopping == nil || !p.stopping() {
			p.onStop()
		}
		return true
	}
	behavior := a.state.Settings.General.SendBehavior
	shift := behavior == "shiftEnter" || behavior == "Shift+Enter"
	mod := behavior == "modEnter" || behavior == "mod-enter"
	if key == ui.KeyEnter && ((!shift && !mod && mods == 0) || (shift && mods == ui.Shift) || (mod && modEnterAccepted(mods, runtime.GOOS))) {
		s.raw = promptCanonical(s.doc.Text())
		*p.draft = s.raw
		if p.onSend(s.raw) {
			s.blockedReason.Set("")
			a.syncPrompt(s, *p.draft)
		} else {
			// The send path refused: keep the draft and say why instead of
			// leaving the key silent.
			if p.sendBlockReason != nil {
				s.blockedReason.Set(p.sendBlockReason())
			}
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

func (a *App) promptPanel(anchor ui.Element, p composerSurfaceProps, s *promptEditor, focusInput func()) {
	open := ui.NewSignal(s.open)
	// The host can deliver team choices after the picker has already opened.
	ui.Watch(a.transcriptUpdates().Get, func(_, _ uint64) {
		if !s.open || s.trigger != "@" || s.scope != p.controls.sessionID {
			return
		}
		next := a.promptChoices(s.trigger, s.query, s.scope)
		if slices.Equal(s.choices, next) {
			return
		}
		selected := 0
		if s.selected >= 0 && s.selected < len(s.choices) {
			ref := s.choices[s.selected].ref
			selected = max(0, slices.IndexFunc(next, func(choice promptChoice) bool {
				return choice.ref.Kind == ref.Kind && choice.ref.ID == ref.ID
			}))
		}
		s.choices, s.selected = next, selected
		s.refreshMenu()
	})
	ui.Watch(s.menuRevision.Get, func(_, _ uint64) { open.Set(s.open) })
	ui.Watch(open.Get, func(shown, _ bool) {
		if !shown && s.open {
			s.dismissed, s.open = s.signature(), false
		}
	})
	anchorSize := anchor.Size()
	viewport := ui.Current().Size()
	budget := func() float32 {
		viewport.Get()
		if anchorSize.Get().Height <= 0 {
			return 320
		}
		return min(320, max(0, anchor.Bounds().Y-14))
	}
	choices := func() []promptChoice {
		s.menuRevision.Get()
		return s.choices
	}
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		panel.Key("prompt-picker").Label(tr("Prompt suggestions"))
		ui.Watch(panel.FocusWithin, func(focused, _ bool) { s.menuFocused = focused })
		ui.OnCleanup(func() { s.menuFocused = false })
		designsystem.SelectPopup(panel).Style(
			style.Width(func() float32 { return min(420, max(160, anchorSize.Get().Width)) }),
			style.MaxHeight(budget),
		).Children(func() {
			ui.Show(func() bool { return len(choices()) == 0 }, func() {
				ui.Text(tr("No matching resources")).Style(style.Padding(8), style.TextColor(a.palette.Muted))
			})
			list := ui.List(choices, func(choice promptChoice) string {
				return choice.ref.Kind + ":" + choice.ref.ID
			}, func(choice promptChoice, row ui.ListRow) {
				ui.DynamicOn(func() bool {
					s.menuRevision.Get()
					return row.Index() == s.selected
				}, func(selected bool) {
					button := designsystem.PromptChoice(selected).Key("prompt-choice:" + choice.ref.Kind + ":" + choice.ref.ID).
						Style(style.Width(style.Fill)).Label(choice.ref.Label)
					button.Children(func() {
						icon(promptGlyph(choice.ref), 15)
						ui.Text(choice.ref.Label).Style(style.MinWidth(0), style.NoShrink(true), style.SingleLine(true))
						if choice.description != "" {
							ui.Box().Style(style.Grow(1))
							ui.Text(choice.description).Style(style.MinWidth(0), style.Shrink(1), style.SingleLine(true), style.TextColor(a.palette.Muted))
						}
					}).OnClick(func() {
						a.completePrompt(s, choice, p.draft)
						focusInput()
					})
				})
			}).KeepFocus()
			list.Style(style.MaxHeight(func() float32 { return max(0, min(290, budget()-10)) }), style.Width(style.Fill))
			ui.Watch(func() int { s.menuRevision.Get(); return s.selected }, func(selected, _ int) {
				list.ScrollTo(selected, 0)
			})
		})
	}, ui.Placement{Side: ui.SideTop, Align: style.Start, Offset: 6, EdgeMargin: 8})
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
