package desktop

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

func promptTester(t *testing.T, a *App, width float32, sends, stops *int) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(a.palette.UI())
		ui.Column().Style(style.Width(width), style.Padding(300, 0, 0, 0)).Children(func() {
			a.nativeComposerSurface(composerSurfaceProps{
				draft: &a.draft, input: &a.composer, surface: &a.composerSurface, controls: a.centralControls(),
				inputLabel: "Draft", attachLabel: "Attach", sendLabel: "Send", stopLabel: "Stop",
				hero: func() bool { return true }, widthHint: width, action: func(bool) (composerSendMode, bool) { return composerSend, true },
				onSend: func(string) bool { *sends++; return false }, onStop: func() { *stops++ }, onChooseAttach: func() {},
			})
		})
	}, float32(int(width)+40), 700)
	tt.Advance(time.Second)
	return tt
}

func TestComposerPromptPickerKeyboardAndDismissal(t *testing.T) {
	a := testApp(t, "default")
	sends, stops := 0, 0
	tt := promptTester(t, a, 600, &sends, &stops)
	if err := tt.Click("Draft"); err != nil {
		t.Fatal(err)
	}
	tt.Type("/go")
	if !a.prompt.open || len(a.prompt.choices) != 1 {
		t.Fatalf("goal search did not open: %+v", a.prompt)
	}
	tt.Key(0, ui.KeyEnter)
	if sends != 0 || !strings.Contains(a.draft, "gcode://command/goal") || a.prompt.doc.Text().Len() != 2 {
		t.Fatalf("Enter did not insert one atomic reference and space: %q, sends %d", a.draft, sends)
	}
	tt.Type("完成任务")
	tt.Key(0, ui.KeyEnter)
	if sends != 1 {
		t.Fatal("second Enter did not send")
	}
	tt.Command("selectAll")
	tt.Type("@")
	tt.Key(0, ui.KeyEscape)
	if a.prompt.open || stops != 0 {
		t.Fatal("Escape stopped a run instead of closing the picker")
	}
	tt.Frame()
	if a.prompt.open {
		t.Fatal("dismissed query reopened")
	}
	tt.Type("d")
	if !a.prompt.open {
		t.Fatal("editing query did not reopen picker")
	}
}

func TestComposerPromptBuiltinLabelsFollowLanguage(t *testing.T) {
	a := testApp(t, "default")
	a.state.Settings.General.Language = "zh-CN"
	for id, label := range map[string]string{
		"init": "初始化", "goal": "目标模式", "compact": "压缩上下文",
	} {
		for _, query := range []string{id, label} {
			choices := a.promptChoices("/", query, "")
			if len(choices) != 1 || choices[0].ref.ID != id || choices[0].ref.Label != label {
				t.Fatalf("search %q returned %+v, want %s (%s)", query, choices, label, id)
			}
		}
	}
	ref := contracts.PromptReference{Kind: "command", ID: "goal", Label: "Goal"}
	raw := ref.Markdown()
	attachment := a.promptAttachment(ref)
	if attachment.Name != "目标模式" || a.promptDisplay(raw) != attachment.Name {
		t.Fatalf("stored command was not localized: %q", attachment.Name)
	}
	a.state.Settings.General.Language = "en"
	a.stylePromptAttachment(attachment, ref)
	if attachment.Name != "Goal mode" || a.promptDisplay(raw) != attachment.Name || contracts.PlainPrompt(raw) != "/goal" {
		t.Fatalf("language switch changed command identity or failed to update label: %q", attachment.Name)
	}
}

func TestComposerPromptMultilineReferenceStaysOnOneLine(t *testing.T) {
	for _, theme := range []string{"gcode-light", "gcode-dark"} {
		t.Run(theme, func(t *testing.T) {
			a := testApp(t, "default")
			a.palette = design.Palette(theme, false)
			ref := contracts.PromptReference{Kind: "session", ID: "session-example", Label: "名称: 示例\r\n地址: example.invalid\n端口: 22\u2028用户: demo"}
			a.draft = ref.Markdown()
			sends, stops := 0, 0
			tt := promptTester(t, a, 360, &sends, &stops)
			for _, run := range a.prompt.doc.Text().Runs(0, a.prompt.doc.Text().Len()) {
				at := run.Attributes.Attachment
				if at == nil || at.Name != "名称: 示例 地址: example.invalid 端口: 22 用户: demo" {
					t.Fatalf("reference is not a single-line label: %+v", at)
				}
			}
			for _, shape := range a.promptShapes {
				if shape.lines != 1 {
					t.Fatal("reference still shapes multiple lines")
				}
			}
			if got := promptCanonical(a.prompt.doc.Text()); got != ref.Markdown() {
				t.Fatal("display normalization changed the original reference")
			}
			_ = tt.Click("Draft")
			tt.Key(0, ui.KeyEnd)
			tt.Key(0, ui.KeyBackspace)
			if a.draft != "" {
				t.Fatal("reference no longer deletes atomically")
			}
			tt.Command("undo")
			if a.draft != ref.Markdown() {
				t.Fatal("undo lost the original multiline reference")
			}
		})
	}
}

func TestComposerPromptSendsTextWithoutMatchingChoice(t *testing.T) {
	a := testApp(t, "default")
	sends, stops := 0, 0
	tt := promptTester(t, a, 600, &sends, &stops)
	if err := tt.Click("Draft"); err != nil {
		t.Fatal(err)
	}
	tt.Type("/tmp/notes.txt")
	if !a.prompt.open || len(a.prompt.choices) != 0 {
		t.Fatalf("path query state: open=%v choices=%+v", a.prompt.open, a.prompt.choices)
	}
	tt.Key(0, ui.KeyEnter)
	if sends != 1 || a.draft == "" || !strings.HasPrefix(a.draft, "/tmp/notes.txt") {
		t.Fatalf("unmatched prompt: sends=%d draft=%q", sends, a.draft)
	}
	if a.prompt.open {
		t.Fatal("unmatched picker stayed open after sending")
	}
}

func TestComposerPromptAtomicUndoAndSameNameIdentity(t *testing.T) {
	a := testApp(t, "default")
	a.state.UserResources.Skills = []contracts.UserSkill{
		{ID: "one", Name: "Same", Enabled: true},
		{ID: "two", Name: "Same", Enabled: true},
	}
	sends, stops := 0, 0
	tt := promptTester(t, a, 600, &sends, &stops)
	_ = tt.Click("Draft")
	tt.Type("/two")
	tt.Key(0, ui.KeyTab)
	if !strings.Contains(a.draft, "gcode://skill/two") {
		t.Fatalf("wrong same-name resource selected: %q", a.draft)
	}
	tt.Key(0, ui.KeyBackspace) // following space
	tt.Key(0, ui.KeyBackspace) // whole reference
	if a.draft != "" {
		t.Fatalf("token was not atomic: %q", a.draft)
	}
	tt.Command("undo")
	if !strings.Contains(a.draft, "gcode://skill/two") {
		t.Fatalf("native undo lost token identity: %q", a.draft)
	}
	a.prompt.doc.SetText(richtext.NewText("Same"))
	tt.Frame()
	if a.draft != "Same" {
		t.Fatalf("plain text acquired an old identity: %q", a.draft)
	}
}

func TestComposerPromptMentionResources(t *testing.T) {
	a := testApp(t, "default")
	a.projectID = "project"
	a.state.Files = []contracts.File{
		{ProjectID: "project", Name: "notes.md", Path: "docs/design notes.md"},
		{ProjectID: "project", Name: "docs", Path: "docs", Kind: "directory"},
		{ProjectID: "other", Name: "another.md", Path: "another.md"},
	}
	a.state.Sessions = []contracts.Session{
		{ID: "current", Title: "Current", ProjectID: "project"},
		{ID: "prior", Title: "Prior"},
		{ID: "child", Title: "Child", ParentSessionID: "prior"},
	}
	a.state.Plugins.Installed = []contracts.InstalledPlugin{
		{ID: "enabled", Name: "Enabled", Enabled: true},
		{ID: "disabled", Name: "Disabled"},
	}
	a.state.UserResources.Skills = []contracts.UserSkill{{ID: "skill", Name: "Skill", Enabled: true}}
	a.state.UserResources.MCPServers = []contracts.MCPServer{{ID: "tools", Name: "Tools", Enabled: true}}
	choices := a.promptChoices("@", "", "current")
	want := map[string]string{
		"file:docs/design notes.md": "docs/design notes.md",
		"file:docs":                 "docs",
		"session:prior":             "prior",
		"plugin:enabled":            "enabled",
		"mcp:tools":                 "tools",
	}
	if len(choices) != len(want) {
		t.Fatalf("unexpected @ choices: %+v", choices)
	}
	for _, choice := range choices {
		ref := choice.ref
		key := ref.Kind + ":" + ref.ID
		parts := contracts.ParsePrompt(ref.Markdown())
		if want[key] != ref.ID || len(parts) != 1 || parts[0].Reference == nil || *parts[0].Reference != ref {
			t.Fatalf("unexpected or invalid reference: %+v", ref)
		}
		delete(want, key)
	}
	if len(want) != 0 {
		t.Fatalf("missing @ choices: %v", want)
	}

	sends, stops := 0, 0
	tt := promptTester(t, a, 360, &sends, &stops)
	if err := tt.Click("Draft"); err != nil {
		t.Fatal(err)
	}
	tt.Type("$skill")
	if a.prompt.open || a.draft != "$skill" {
		t.Fatalf("dollar input opened the picker or changed the draft: %q", a.draft)
	}
	tt.Command("selectAll")
	tt.Type("@notes")
	tt.Key(0, ui.KeyEnter)
	if sends != 0 || !strings.Contains(a.draft, "gcode://file/docs%2Fdesign%20notes.md") {
		t.Fatalf("file choice did not insert a reference: %q", a.draft)
	}
}

func TestComposerPromptAdjacentCopiesKeepBothReferences(t *testing.T) {
	a := testApp(t, "default")
	raw := (contracts.PromptReference{Kind: "skill", ID: "docs", Label: "文档"}).Markdown()
	text := a.promptText(raw)
	text = text.Insert(text.Len(), text)
	if got := promptCanonical(text); got != raw+raw {
		t.Fatalf("adjacent references merged during serialization: %q", got)
	}
}

func TestComposerPromptIMEAndMiddleCompletion(t *testing.T) {
	a := testApp(t, "default")
	sends, stops := 0, 0
	tt := promptTester(t, a, 360, &sends, &stops)
	_ = tt.Click("Draft")
	tt.Type("/goal")
	a.prompt.doc.SetSelection(3, 3)
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	if a.promptDisplay(a.draft) != "Goal mode " {
		t.Fatalf("completion left a suffix: %q", a.draft)
	}
	tt.Compose("你好", 2)
	tt.Key(0, ui.KeyEnter)
	if sends != 0 || a.prompt.preedit == "" || strings.Contains(a.draft, "你好") {
		t.Fatal("IME confirmation sent or committed the draft")
	}
}

func TestComposerPromptMouseSelectionKeepsPickerMounted(t *testing.T) {
	a := testApp(t, "default")
	sends, stops := 0, 0
	tt := promptTester(t, a, 600, &sends, &stops)
	_ = tt.Click("Draft")
	tt.Type("/in")
	if err := tt.Click("Init"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(a.draft, "gcode://command/init") || !tt.Focused("Draft") {
		t.Fatalf("pointer selection lost token or focus: %q", a.draft)
	}
}

func TestComposerPromptCompletionPreservesFollowingProse(t *testing.T) {
	for _, test := range []struct {
		name, draft, query, want string
		caret                    int
	}{
		{"bare trigger", "@正文", "", "文档 正文", 1},
		{"partial query", "/go完成任务", "go", "Goal 完成任务", 3},
		{"candidate suffix", "/goal完成任务", "go", "Goal 完成任务", 3},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := testApp(t, "default")
			ref := contracts.PromptReference{Kind: "command", ID: "goal", Label: "Goal"}
			if test.query == "" {
				ref = contracts.PromptReference{Kind: "skill", ID: "docs", Label: "文档"}
			}
			s := &promptEditor{start: 0, end: test.caret, query: test.query}
			a.syncPrompt(s, test.draft)
			draft := test.draft
			a.completePrompt(s, promptChoice{ref: ref}, &draft)
			if got := contracts.DisplayPrompt(draft); got != test.want {
				t.Fatalf("following prose was changed: %q, want %q", got, test.want)
			}
		})
	}
}

func TestComposerPromptPickerAboveAndCoversGoalTodos(t *testing.T) {
	for _, test := range []struct {
		name, trigger    string
		width, top       float32
		hero, side, dark bool
	}{
		{"home-light", "/", 600, 350, true, false, false},
		{"home-narrow-dark", "@", 360, 350, true, false, true},
		{"thread-short-dark", "/", 600, 130, false, false, true},
		{"side-narrow-light", "/", 360, 350, false, true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := testApp(t, "default")
			a.selectSession("chat-0")
			a.palette = design.Palette("gcode", test.dark)
			for i := range 20 {
				id := fmt.Sprintf("choice-%02d", i)
				a.state.UserResources.Commands = append(a.state.UserResources.Commands, contracts.UserCommand{ID: id, Name: id, Enabled: true})
				a.state.UserResources.Skills = append(a.state.UserResources.Skills, contracts.UserSkill{ID: id, Name: id, Enabled: true})
			}
			session := a.currentSession()
			session.Goal = &contracts.SessionGoal{ID: "overlap", Objective: "Goal behind completions", Status: contracts.GoalPaused, Iteration: 1}
			a.state.Messages[session.ID] = []contracts.Message{{ID: "todo-message", Role: "assistant",
				Blocks: []contracts.Block{{ID: "todos", Kind: "todos", Todos: []contracts.Todo{{Text: "Todo behind completions", Status: "pending"}}}}}}
			a.state.Revision++
			controller := a.centralControls()
			draft, input, surface := &a.draft, &a.composer, &a.composerSurface
			if test.side {
				state := a.sideComposer(session.ID)
				controller = a.sideControls(session.ID, state)
				draft, input, surface = &state.Draft, &state.Input, &state.Surface
			}
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(a.palette.UI())
				// TODO(mygo 1.0): .Background(a.palette.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				c.Root().Style(style.Background(a.palette.Background))
				// The clipped composer is built before the goal/todos, so the
				// popup must escape clipping and paint over later normal content.
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
					// TODO(mygo 1.0): .Top(test.top) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Width(test.width) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Column().Style(style.Position(style.Absolute), style.Top(test.top), style.Left(20), style.Width(test.width), style.Height(130), style.Overflow(style.Clip)).Children(func() {
						a.nativeComposerSurface(composerSurfaceProps{
							draft: draft, input: input, surface: surface, controls: controller,
							inputLabel: "Overlay draft", attachLabel: "Attach", sendLabel: "Send", stopLabel: "Stop",
							hero: func() bool { return test.hero }, widthHint: test.width,
							onSend: func(string) bool { return false }, onChooseAttach: func() {},
						})
					})
					// TODO(mygo 1.0): .Top(max(20, test.top-220)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Width(test.width) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Column().Style(style.Position(style.Absolute), style.Top(max(20, test.top-220)), style.Left(20), style.Width(test.width)).Children(func() {
						a.goalBanner(session)
						a.todoTray(session, "overlay")
					})
				})
			}, float32(int(test.width)+40), 700)
			tt.Advance(time.Second)
			if err := tt.Click("Overlay draft"); err != nil {
				t.Fatal(err)
			}
			tt.Type(test.trigger)
			tt.Advance(time.Second)
			panel, _ := tt.Find("Prompt suggestions")
			composer := *surface
			if panel.H <= 0 || panel.Y < 0 || panel.Y+panel.H > composer.Y {
				t.Fatalf("completion list did not stay above input: panel=%+v input=%+v", panel, composer)
			}
			goal, _ := tt.Find("Goal")
			todo, _ := tt.Find("Todo behind completions")
			overlap := func(a, b ui.Rect) bool { return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H }
			if !overlap(panel, goal) || !overlap(panel, todo) {
				t.Fatalf("fixture did not cover both goal and todo: panel=%+v goal=%+v todo=%+v", panel, goal, todo)
			}
			var selected *promptChoice
			for _, choice := range controller.prompt.choices {
				// "Goal" also names the underlying attached accessibility
				// group; use a uniquely named fixture candidate for pointer input.
				if choice.ref.Kind == "command" && choice.ref.ID == "goal" {
					continue
				}
				bounds, ok := tt.Find(choice.ref.Label)
				if ok && overlap(bounds, goal) {
					value := choice
					selected = &value
					break
				}
			}
			if selected == nil {
				t.Fatal("no candidate overlaps the goal control")
			}
			editorsBefore := len(a.goalEditors)
			if err := tt.Click(selected.ref.Label); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(*draft, selected.ref.Markdown()) || len(a.goalEditors) != editorsBefore {
				t.Fatalf("popup click was clipped or reached the underlying goal: draft=%q want=%q editors=%d->%d", *draft, selected.ref.Markdown(), editorsBefore, len(a.goalEditors))
			}
		})
	}
}

// The editor seats an attachment's box on the line's baseline with the box
// reaching up by its height: the chip's label and icon must sit on that same
// baseline as the prose typed beside them, not float above it.
func TestComposerPromptChipSitsOnTheProseBaseline(t *testing.T) {
	a := testApp(t, "default")
	a.palette = design.Palette("gcode-light", false)
	ref := contracts.PromptReference{Kind: "command", ID: "goal", Label: "Goal"}
	at := a.promptAttachment(ref)
	var box ui.Rect
	drawn := at.Draw
	at.Draw = func(painter *ui.Painter, bounds ui.Rect) {
		box = bounds
		drawn(painter, bounds)
	}
	text := richtext.NewText("")
	text = text.ReplaceString(0, 0, string(richtext.ObjectReplacement), richtext.Attributes{Tag: ref.Markdown(), Attachment: at})
	text = text.ReplaceString(1, 1, " 中文审查", richtext.Attributes{})
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(a.palette.UI())
		// TODO(mygo 1.0): .Background(a.palette.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		c.Root().Style(style.Background(a.palette.Background))
		design.ApplyReferenceTypography()
		ui.Column().Style(style.Width(400), style.Padding(20)).Children(func() {
			richtext.EditorBase(richtext.NewDocument(text), richtext.EditorOptions{
				Label: "Draft", Font: design.Font(a.state.Settings.Appearance.Font), FontSize: design.UIFontSize,
			}).Style(style.Width(style.Fill), style.Height(80))
		})
	}, 400, 160)
	tt.Advance(time.Second)
	img := tt.Image()
	background := img.RGBAAt(390, 150)
	ink := func(x0, x1 int) (top, bottom int) {
		top, bottom = -1, -1
		for x := x0; x < x1; x++ {
			for y := 0; y < img.Bounds().Dy(); y++ {
				if img.RGBAAt(x, y) == background {
					continue
				}
				if top < 0 || y < top {
					top = y
				}
				if y > bottom {
					bottom = y
				}
			}
		}
		return top, bottom
	}
	if box.H <= 0 {
		t.Fatalf("chip was not painted: %+v", box)
	}
	// The chip's height is the label's ascent, so the box's bottom is the
	// line's baseline and the labelless descent never lifts the box.
	ascent := float32(ui.ShapeText(ref.Label, style.Of(style.Font(design.Font(a.state.Settings.Appearance.Font)), style.FontSize(design.UIFontSize), style.FontWeight(500)), 0).Lines[0].Baseline)
	if abs := box.H - ascent; abs > .5 || abs < -.5 {
		t.Fatalf("chip box height %g is not the label ascent %g: the chip floats off the baseline", box.H, ascent)
	}
	iconTop, iconBottom := ink(int(box.X), int(box.X)+14)
	labelTop, labelBottom := ink(int(box.X)+19, int(box.X+box.W))
	proseTop, proseBottom := ink(int(box.X+box.W)+2, int(box.X+box.W)+40)
	center := func(top, bottom int) float64 { return float64(top+bottom) / 2 }
	if iconTop < 0 || labelTop < 0 || proseTop < 0 {
		t.Fatalf("nothing painted: icon %d..%d label %d..%d prose %d..%d", iconTop, iconBottom, labelTop, labelBottom, proseTop, proseBottom)
	}
	for _, got := range []float64{center(iconTop, iconBottom), center(labelTop, labelBottom)} {
		if delta := got - center(proseTop, proseBottom); delta > 2 || delta < -2 {
			t.Fatalf("chip ink centered at %.1f, prose at %.1f: icon %d..%d label %d..%d prose %d..%d",
				got, center(proseTop, proseBottom), iconTop, iconBottom, labelTop, labelBottom, proseTop, proseBottom)
		}
	}
}
