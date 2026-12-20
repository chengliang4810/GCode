package desktop

import (
	"strings"
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestAnnotationSendKeepsStructuredContent(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.selectSession(firstID)
	a.attachAnnotation(contracts.Annotation{Index: 1, Title: "Example", URL: "https://example.com", Element: "button", Text: "Save"})
	a.draft = "Change this button"
	a.send(a.draft, "")
	var user contracts.Message
	for _, message := range a.state.Messages[firstID] {
		if message.Role == "user" {
			user = message
		}
	}
	if len(user.Blocks) != 2 || user.Blocks[0].Text != "Change this button" || user.Blocks[1].Annotation == nil {
		t.Fatalf("message lost native annotation or duplicated its encoded token: %#v", user.Blocks)
	}
	if len(a.annotations) != 0 {
		t.Fatal("sent annotation remained in draft")
	}
}

func TestFailedAnnotatedSendRetainsEditableDraft(t *testing.T) {
	a := testApp(t)
	if err := a.service.Close(); err != nil {
		t.Fatal(err)
	}
	a.draft = "Change this button"
	a.attachAnnotation(contracts.Annotation{Index: 2, URL: "https://example.com", Element: "button"})
	a.send(a.draft, "")
	if a.draft != "Change this button" || len(a.annotations) != 1 || strings.Contains(a.draft, "gcode-annotation:") {
		t.Fatal("failed send lost structured annotation or exposed the protocol token")
	}
	a.removeAnnotation(0)
	if len(a.annotations) != 0 {
		t.Fatal("annotation chip was not removed")
	}
}

func TestFoldedUserPreview(t *testing.T) {
	head := strings.Repeat("## Details\n\nA **formatted** paragraph.\n\n", 4)
	code := "```go\n" + strings.Repeat("println(42)\n", 500) + "```\n"
	if got := foldedUserPreview(head + code); got != head {
		t.Fatalf("unexpected preview length %d", len(got))
	}
	for _, full := range []string{code + head, head + code + "\n[link]: https://example.com"} {
		if foldedUserPreview(full) != full {
			t.Fatal("split a visible fence or lost reference definitions")
		}
	}
	text := strings.Repeat("中文", 2048)
	if preview := foldedUserPreview(text); preview != text[:2046] {
		t.Fatal("preview split a character or retained the entire paragraph")
	}
	for _, rich := range []string{"[title](" + text + ")", "**" + text + "**", "```\n" + text + "\n```"} {
		if foldedUserPreview(rich) != rich {
			t.Fatal("preview broke markdown")
		}
	}
}

func TestUserPreviewRestoresFullText(t *testing.T) {
	for name, body := range map[string]string{
		"plain": strings.Repeat("long paragraph ", 180),
		"markdown": strings.Repeat("## Details\n\n**Value**\n\n", 4) +
			"```go\n// " + strings.Repeat("sample ", 300) + "\n```\n\n",
	} {
		t.Run(name, func(t *testing.T) {
			checkUserPreviewToggle(t, body+"tail-marker")
		})
	}
}

func checkUserPreviewToggle(t *testing.T, body string) {
	t.Helper()
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	message := contracts.Message{ID: "long", SessionID: a.sessionID, Role: "user", Blocks: []contracts.Block{{ID: "text", Kind: "text", Text: body}}}
	tt := ui.NewTester(func() { a.userMessageBubble(message) }, 1000, 1200)
	hasTail := func() bool { return strings.Contains(strings.Join(tt.Texts(), ""), "tail-marker") }
	if hasTail() {
		t.Fatal("folded message laid out the tail")
	}
	if err := tt.Click("Expand message"); err != nil || !hasTail() {
		t.Fatalf("full text not restored: %v", err)
	}
	if err := tt.Click("Collapse message"); err != nil || hasTail() || contracts.MessageText(message) != body {
		t.Fatalf("collapse changed the source or retained full layout: %v", err)
	}
}

func TestUserMarkdownCollapsesLongPrompt(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.state.Messages[a.sessionID] = []contracts.Message{{ID: "long", Role: "user", Blocks: []contracts.Block{{ID: "text", Kind: "text", Text: strings.Repeat("A long **formatted** prompt with context.\n", 12)}}}}
	tt := ui.NewTester(a.View, 1320, 880)
	if err := tt.Click("Expand message"); err != nil {
		t.Fatal(err)
	}
	if !a.expanded["user:long"] {
		t.Fatal("long prompt did not expand")
	}
	if err := tt.Click("Collapse message"); err != nil {
		t.Fatal(err)
	}
	if a.expanded["user:long"] {
		t.Fatal("long prompt did not collapse")
	}
}

func TestExplicitMotionPreferences(t *testing.T) {
	a := testApp(t)
	var reduced bool
	preference := ui.NewSignal("system")
	tt := ui.NewTester(func() {
		ui.Effect(func() {
			a.state.Settings.Appearance.MotionPreference = preference.Get()
			a.configureMotion()
		})
		ui.Effect(func() { reduced = ui.Current().Preferences().ReduceMotion })
	}, 1320, 880)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Advance(1)
	if !reduced {
		t.Fatal("system reduce motion was ignored")
	}
	preference.Set("off")
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Advance(1)
	if reduced {
		t.Fatal("explicit off did not override system preference")
	}
	preference.Set("on")
	tt.SetPreferences(ui.Preferences{})
	tt.Advance(1)
	if !reduced {
		t.Fatal("explicit on did not reduce motion")
	}
}
