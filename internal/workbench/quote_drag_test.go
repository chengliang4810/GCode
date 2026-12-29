package workbench

import (
	"strings"
	"testing"
	"unicode/utf8"

	"gcode/internal/contracts"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestQuoteDiffSelection(t *testing.T) {
	d := &editor.DiffState{Old: editor.NewBuffer("same\nbefore\nend"), New: editor.NewBuffer("same\nafter\nend")}
	both := diffQuote("a.go", d).Text
	if !strings.Contains(both, "@@ -2,1 +2,1 @@\n> -before\n> +after") {
		t.Fatal(both)
	}
	for side, want := range map[editor.DiffSide]string{editor.DiffNew: "new L2–2)\n> after", editor.DiffOld: "old L2–2)\n> before"} {
		d.SetSelectedLines(editor.DiffLineRange{Side: side, Start: 1, End: 1}, true)
		if got := diffQuote("a.go", d).Text; !strings.HasSuffix(got, want) {
			t.Fatal(got)
		}
	}
}

func TestQuoteScopeAndLimit(t *testing.T) {
	got := quoteBlock("[skill](gcode://skill/example)", "[chat](gcode://session/x)\r\n"+strings.Repeat("测", 50000))
	if !utf8.ValidString(got) || !strings.HasSuffix(got, "…") || strings.Contains(got, "\r") || len(contracts.ParsePrompt(got)) != 1 {
		t.Fatal("invalid truncation or embedded resource")
	}
}

func TestQuoteBrowserHandle(t *testing.T) {
	s := linkWorkspace(t)
	s.OpenBrowser("https://example.test/article")
	b := s.browsers[s.tabs[s.active].id]
	b.picked.Set(&contracts.Annotation{Index: 1, URL: b.data.URL, Title: "Example", Element: "button", Selector: "#run", Text: "Run now"})
	var got string
	tt := ui.NewTester(func() {
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Box().Style(style.Width(300), style.Height(style.Fill)).OnDrop(func(q QuoteDrag, _ ui.Point) { q.Deliver(func(v string) { got = v }) })
			ui.Column().Style(style.Width(360), style.Height(style.Fill)).Children(func() { s.browserView(b.data.ID) })
		})
	}, 660, 540)
	defer tt.Close()
	tt.Frame()
	const label = "Drag selected element to chat"
	beginFileDrag(t, tt, label)
	to := ui.Point{X: 80, Y: 120}
	tt.MoveTo(to)
	tt.Release(to)
	tt.Frame()
	if !strings.Contains(got, "https://example.test/article") || !strings.Contains(got, "#run") || !strings.Contains(got, "Run now") {
		t.Fatalf("quote: %q", got)
	}
	s.ResetAnnotations()
	tt.Frame()
	if _, ok := tt.Find(label); ok {
		t.Fatal("stale element after reset")
	}
}

func TestQuoteSearchSelection(t *testing.T) {
	s, _, _ := testWorkspace(t)
	s.ProjectID = s.snapshot.Projects[0].ID
	s.SwitchSession("first")
	var got FileDrag
	tt := ui.NewTester(func() {
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Box().Style(style.Width(300), style.Height(style.Fill)).OnDrop(func(f FileDrag, _ ui.Point) { got = f })
			ui.Column().Style(style.Width(300), style.Height(style.Fill)).Children(s.FilesView)
		})
	}, 600, 600)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("Search files"); err != nil {
		t.Fatal(err)
	}
	tt.Type("layout")
	tt.Frame()
	tt.HoldModifiers(ui.Cmd)
	for _, name := range []string{"internal", "layout.go"} {
		row, ok := tt.Find(name)
		if !ok {
			t.Fatal(name)
		}
		tt.ClickAt(row.Center())
	}
	tt.HoldModifiers(0)
	beginFileDrag(t, tt, "layout.go")
	to := ui.Point{X: 80, Y: 120}
	tt.MoveTo(to)
	tt.Release(to)
	tt.Frame()
	if got.Path != "internal" || len(got.Others) != 1 || got.Others[0] != "internal/layout.go" {
		t.Fatalf("search drop: %+v", got)
	}
}

func TestQuoteChangeRow(t *testing.T) {
	s, _, _ := testWorkspace(t)
	var got string
	tt := ui.NewTester(func() {
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Box().Style(style.Width(300), style.Height(style.Fill)).OnDrop(func(q QuoteDrag, _ ui.Point) { q.Deliver(func(v string) { got = v }) })
			ui.Column().Style(style.Width(360), style.Height(style.Fill)).Children(s.changesView)
		})
	}, 660, 540)
	defer tt.Close()
	tt.Frame()
	beginFileDrag(t, tt, "internal/layout.go")
	to := ui.Point{X: 80, Y: 120}
	tt.MoveTo(to)
	tt.Release(to)
	tt.Frame()
	if !strings.Contains(got, "-width = 240") || !strings.Contains(got, "+width = 260") {
		t.Fatalf("change row %q", got)
	}
}
