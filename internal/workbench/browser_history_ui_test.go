package workbench

import (
	"strings"
	"testing"

	"gcode/internal/design"
	"gcode/internal/designsystem"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestBrowserHistoryScope(t *testing.T) {
	s := New(nil, nil)
	defer s.Close()
	s.BrowserHistory = OpenBrowserHistory("")
	for _, b := range []*browser{{file: "preview.html"}, {automated: true}, {remote: true}} {
		s.historyFor(b).visit("https://private.test/")
		s.historyFor(b).title("https://private.test/", "Private")
	}
	if len(s.BrowserHistory.visits) != 0 {
		t.Fatal(s.BrowserHistory.visits)
	}
}

func TestBrowserShortcutsStayInFocusedPane(t *testing.T) {
	s := linkWorkspace(t)
	const page = "https://one.test/"
	id := s.openBrowserIn(page, "work")
	b := s.browsers[id]
	outside := ui.NewSignal("")
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(s.palette().UI())
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.TextInputBase(outside).Label("Composer")
			ui.Column().Style(style.Grow(1), style.Width(style.Fill)).Children(s.Body)
		})
	}, 720, 500)
	focus := func(label string) {
		t.Helper()
		if err := tt.Focus(label); err != nil {
			t.Fatal(err)
		}
	}
	focus("Composer")
	for _, key := range []ui.Key{ui.KeyL, ui.KeyT, ui.KeyW, ui.KeyF} {
		tt.Key(ui.Cmd, key)
	}
	tt.Type("draft")
	if s.TabCount() != 1 || s.tabs[s.active].id != id || outside.Peek() != "draft" || b.address.Peek() != page {
		t.Fatalf("browser captured an unrelated shortcut: %+v %q %q", s.tabs, outside.Peek(), b.address.Peek())
	}
	focus("Reload page")
	tt.Key(ui.Cmd, ui.KeyL)
	tt.Type("replacement.test")
	if !tt.Focused("Website address") || b.address.Peek() != "replacement.test" {
		t.Fatalf("address was not selected: %q", b.address.Peek())
	}
	tt.Key(ui.Cmd, ui.KeyT)
	if s.TabCount() != 2 || s.tabs[s.active].id == id || s.browsers[s.tabs[s.active].id].environment != b.environment {
		t.Fatalf("new tab in wrong environment: %+v", s.tabs)
	}
	focus("Website address")
	tt.Key(ui.Cmd, ui.KeyW)
	if s.TabCount() != 1 || s.tabs[s.active].id != id || b.address.Peek() != "replacement.test" {
		t.Fatalf("closing the new tab lost the draft: %+v %q", s.tabs, b.address.Peek())
	}
	b.pinned = true
	focus("Website address")
	tt.Key(ui.Cmd, ui.KeyW)
	if s.TabCount() != 1 {
		t.Fatal("closed a pinned tab")
	}
}

func TestBrowserHistoryRejectsNonWebInput(t *testing.T) {
	s := New(nil, nil)
	defer s.Close()
	s.BrowserHistory = OpenBrowserHistory("")
	const page = "https://example.test/"
	s.OpenBrowser(page)
	id := s.tabs[s.active].id
	b := s.browsers[id]
	s.BrowserHistory.visit(page)
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(s.palette().UI())
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { s.browserView(id) })
	}, design.RightMin, 440)
	if err := tt.Click("Website address"); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{"file:///local", "ftp://example.test/", "https://user:pass@example.test/", "two words"} {
		tt.Key(ui.Cmd, ui.KeyL)
		tt.Type(input)
		tt.Key(0, ui.KeyEnter)
		if b.data.URL != page || b.address.Peek() != input || b.addressError.Peek() == "" || len(s.BrowserHistory.visits) != 1 {
			t.Fatalf("invalid input %q changed navigation: %q, %q, %q", input, b.data.URL, b.address.Peek(), b.addressError.Peek())
		}
	}
}

func TestBrowserHistoryAddressKeys(t *testing.T) {
	const first, second = "https://one.test/", "https://two.test/"
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			s := New(nil, nil)
			defer s.Close()
			s.snapshot.Settings.Appearance.Mode = mode
			s.BrowserHistory = OpenBrowserHistory("")
			s.OpenBrowser("")
			id := s.tabs[s.active].id
			b := s.browsers[id]
			h := s.historyFor(b)
			h.visit(first)
			h.title(first, "检索 "+strings.Repeat("long ", 60))
			h.visit(second)
			tt := ui.NewTester(func() {
				ui.Current().SetTheme(s.palette().UI())
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { s.browserView(id) })
			}, design.RightMin, 440)
			if err := tt.Click("Website address"); err != nil {
				t.Fatal(err)
			}
			if popup, ok := tt.Find("Browsing history"); !ok || popup.X < 0 || popup.X+popup.W > design.RightMin {
				t.Fatalf("popup bounds %v, texts %v", popup, tt.Texts())
			}
			tt.Key(0, ui.KeyDown)
			tt.Key(ui.Shift, ui.KeyDelete)
			if len(h.visits) != 1 || h.visits[0].URL != first || !tt.Focused("Website address") {
				t.Fatalf("delete: %v, %v", h.visits, tt.Texts())
			}
			empty, _ := tt.Find("Website address")
			tt.Type("检索")
			tt.Key(0, ui.KeyDown)
			field, _ := tt.Find("Website address")
			if field != empty {
				t.Fatalf("typing moved field: %v -> %v", empty, field)
			}
			tt.Key(0, ui.KeyEscape)
			if _, ok := tt.Find("Browsing history"); ok || b.address.Peek() != "检索" || b.data.URL != "" {
				t.Fatalf("Escape changed address or left popup open: %q %v", b.address.Peek(), tt.Texts())
			}
			if after, _ := tt.Find("Website address"); after != field {
				t.Fatalf("field moved: %v -> %v", field, after)
			}
			tt.Key(0, ui.KeyUp)
			tt.Key(0, ui.KeyEnter)
			if b.data.URL != first || b.address.Peek() != first {
				t.Fatalf("wrong page: %q %q", b.data.URL, b.address.Peek())
			}
		})
	}
}

func TestBrowserHistoryAddressMouseAndClear(t *testing.T) {
	s := New(nil, nil)
	defer s.Close()
	h := OpenBrowserHistory("")
	s.BrowserHistory = h
	const one, two = "https://one.test/", "https://two.test/"
	h.visit(one)
	h.visit(two)
	s.OpenBrowser("https://current.test/")
	id := s.tabs[s.active].id
	b := s.browsers[id]
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(s.palette().UI())
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { s.browserView(id) })
	}, design.RightMin, 440)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Website address")
	click("Remove from history: " + two)
	if len(h.visits) != 1 || !tt.Focused("Website address") {
		t.Fatalf("mouse delete: %v, %v", h.visits, tt.Texts())
	}
	click(one)
	if b.data.URL != one {
		t.Fatalf("mouse pick: %q", b.data.URL)
	}
	tt.Key(0, ui.KeyDown)
	click("Clear browsing history")
	click("Cancel")
	if len(h.visits) != 1 {
		t.Fatal("cancel cleared history")
	}
	tt.Key(0, ui.KeyDown)
	click("Clear browsing history")
	tt.Advance(designsystem.DialogEnterDuration)
	confirm, ok := tt.AccessByRole(ui.RoleButton, "Clear browsing history")
	if !ok {
		t.Fatal("clear confirmation missing")
	}
	tt.Press(confirm.Bounds.Center(), 0)
	tt.Advance(designsystem.DeleteHold)
	tt.Release(confirm.Bounds.Center())
	if len(h.visits) != 0 || b.data.URL != one {
		t.Fatalf("clear: history=%v address=%q", h.visits, b.data.URL)
	}
}
