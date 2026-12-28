package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/designsystem"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestBrowserEnvironmentPersistenceAndSessions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "environments.json")
	s := linkWorkspace(t)
	s.BrowserEnvironments = OpenBrowserEnvironments(path)
	save := func(before browserEnvironment, name string) browserEnvironment {
		t.Helper()
		after := browserEnvironment{ID: before.ID, Name: name, Color: s.BrowserEnvironments.nextColor()}
		var saved browserEnvironment
		s.applyEnvironment(environmentDialog{environmentEdit, before}, after, func(item browserEnvironment, err error) {
			if err != nil {
				t.Fatal(err)
			}
			saved = item
		})
		if saved.ID == "" {
			t.Fatal("missing environment ID")
		}
		return saved
	}
	session := func(id string) *mygo.Session {
		t.Helper()
		got, err := s.browserSession(&browser{environment: id})
		if err != nil || got == nil || got.IsEphemeral() || got == mygo.DefaultSession() {
			t.Fatalf("wrong session for %q: %p, %v", id, got, err)
		}
		return got
	}
	a := save(browserEnvironment{}, "工作")
	b := save(browserEnvironment{}, "Personal")
	defaultSession, work, personal := session(""), session(a.ID), session(b.ID)
	if a.Color == b.Color || work == personal || work == defaultSession || defaultSession == personal {
		t.Fatal("environment colors or sessions overlap")
	}
	edited := save(a, "测试")
	s.BrowserEnvironments = OpenBrowserEnvironments(path)
	if items := s.BrowserEnvironments.items.Peek(); len(items) != 2 || items[0] != edited || items[1] != b || a.ID != edited.ID || a.Color == edited.Color {
		t.Fatalf("metadata after restart: %+v", items)
	}
	if work != session(a.ID) || personal != session(b.ID) || defaultSession != session("") {
		t.Fatal("rename or reopen changed the session")
	}
	e := s.BrowserEnvironments
	for _, name := range []string{"", " ", "DEFAULT", "默认", "perSONal", "a\nb", strings.Repeat("字", 41)} {
		if _, err := e.updateList(browserEnvironment{}, browserEnvironment{Name: name, Color: e.nextColor()}); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
	if _, err := e.updateList(a, browserEnvironment{}); err == nil {
		t.Fatal("deleted a newer edit")
	}
	list, err := e.updateList(edited, browserEnvironment{})
	if err != nil || len(list) != 1 || list[0] != b {
		t.Fatalf("delete: %+v %v", list, err)
	}
	e.items.Set(list)
	if missing, err := s.browserSession(&browser{environment: a.ID}); err == nil || missing != nil {
		t.Fatal("deleted environment used another session")
	}
	s.BrowserEnvironments = OpenBrowserEnvironments(filepath.Join(t.TempDir(), "environments.json"))
	if session("") == defaultSession {
		t.Fatal("default store leaked across desktop directories")
	}
}

func TestBrowserEnvironmentRefusesDamagedMetadata(t *testing.T) {
	for _, data := range []string{`[`, `[{"id":"env-X","name":"Work","color":"not a color"}]`, `[{"id":"env-X","name":"One","color":"#3b82f6"},{"id":"env-X","name":"Two","color":"#22a55b"}]`} {
		path := filepath.Join(t.TempDir(), "environments.json")
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		e := OpenBrowserEnvironments(path)
		if e.loadErr == nil || len(e.items.Peek()) != 0 {
			t.Fatalf("accepted %q", data)
		}
		if _, err := e.updateList(browserEnvironment{}, browserEnvironment{Name: "New", Color: e.nextColor()}); err == nil {
			t.Fatal("allowed overwrite")
		}
	}
}

func TestBrowserEnvironmentExcludesPreviewsAndControlledTabs(t *testing.T) {
	s := linkWorkspace(t)
	s.BrowserEnvironments = OpenBrowserEnvironments("")
	for _, b := range []*browser{{file: "preview.html"}, {automated: true}, {remote: true}} {
		b.session = mygo.NewEphemeralSession()
		before := b.session
		if session, err := s.browserSession(b); session != nil || err != nil || before != b.session {
			t.Fatal("replaced isolated session")
		}
		tt := ui.NewTester(func() { s.browserEnvironmentButton(b) }, 320, 320)
		tt.Frame()
		if _, ok := tt.Find("Browser environments — Default"); ok {
			t.Fatal("environment controls visible")
		}
	}
	if len(s.BrowserEnvironments.owners) != 0 {
		t.Fatal("registered a controlled tab")
	}
}

func TestBrowserEnvironmentCloseAcrossWorkspaces(t *testing.T) {
	e := OpenBrowserEnvironments("")
	e.items.Set([]browserEnvironment{{ID: "env-work", Name: "Work", Color: e.nextColor()}})
	left, right := linkWorkspace(t), linkWorkspace(t)
	for _, s := range []*State{left, right} {
		s.BrowserEnvironments = e
		s.OpenBrowser("")
		id := s.openBrowserIn("https://example.test", "env-work")
		s.browsers[id].pinned = true
		if _, err := s.browserSession(s.browsers[id]); err != nil {
			t.Fatal(err)
		}
	}
	left.SwitchSession("child")
	left.openBrowserIn("", "env-work")
	e.forEachOwner(func(s *State) { s.closeEnvironmentTabs("env-work") })
	left.SwitchSession("root")
	for _, s := range []*State{left, right} {
		if len(s.tabs) != 1 || len(s.browsers) != 1 || s.browsers[s.tabs[0].id].environment != "" || len(s.closedBrowsers) != 0 {
			t.Fatalf("remaining tabs: %+v", s.tabs)
		}
	}
}

func TestBrowserEnvironmentReturnToDefault(t *testing.T) {
	s := linkWorkspace(t)
	e := OpenBrowserEnvironments("")
	s.BrowserEnvironments = e
	item := browserEnvironment{ID: "env-work", Name: "Work", Color: e.nextColor()}
	e.items.Set([]browserEnvironment{item})
	id := s.openBrowserIn("https://example.test/", item.ID)
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(s.palette().UI())
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { s.browserView(id) })
	}, 340, 440)
	for _, label := range []string{"Browser environments — Work", "Clear site data"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	tt.Advance(designsystem.DialogEnterDuration)
	confirm, ok := tt.AccessByRole(ui.RoleButton, "Clear")
	if !ok {
		t.Fatal("clear site data confirmation missing")
	}
	tt.Press(confirm.Bounds.Center(), 0)
	tt.Advance(designsystem.DeleteHold)
	tt.Release(confirm.Bounds.Center())
	if _, ok := tt.Find("Browser environment operation failed — WebView unavailable"); !ok || len(e.items.Peek()) != 1 || e.busy.Peek() {
		t.Fatal("unavailable store silently cleared", tt.Texts())
	}
	for _, label := range []string{"Cancel", "Browser environments — Work", "Default"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.tabs) != 2 || s.browsers[id].environment != item.ID || s.browsers[s.tabs[s.active].id].environment != "" {
		t.Fatal("switch to default lost source environment")
	}
}

func TestBrowserEnvironmentDialogs(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			s := linkWorkspace(t)
			s.snapshot.Settings.Appearance.Mode = mode
			s.BrowserEnvironments = OpenBrowserEnvironments("")
			s.OpenBrowser("https://example.test/page")
			original := s.browsers[s.tabs[s.active].id]
			original.address.Set("https://draft.test")
			tt := ui.NewTester(func() {
				ui.Current().SetTheme(s.palette().UI())
				s.browserEnvironmentButton(original)
			}, 320, 420)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			trigger := "Browser environments — Default"
			click(trigger)
			click("New environment")
			tt.Type("Work")
			click("Green")
			click("Create")
			items := s.BrowserEnvironments.items.Peek()
			if len(items) != 1 || items[0].Name != "Work" || items[0].Color != browserEnvironmentColors[1] {
				t.Fatalf("create: %+v", items)
			}
			active := s.browsers[s.tabs[s.active].id]
			if len(s.tabs) != 2 || active == original || active.environment != items[0].ID || active.data.URL != original.data.URL || original.environment != "" || original.address.Peek() != "https://draft.test" {
				t.Fatal("switch replaced source tab or used unsubmitted address")
			}
			click(trigger)
			click("Edit environment — Work")
			click("Purple")
			click("Save")
			if s.BrowserEnvironments.items.Peek()[0].Color != browserEnvironmentColors[4] {
				t.Fatal("edit lost")
			}
			click(trigger)
			click("Delete environment — Work")
			click("Cancel")
			click(trigger)
			click("Clear site data")
			click("Cancel")
			if len(s.BrowserEnvironments.items.Peek()) != 1 || len(s.tabs) != 2 || s.BrowserEnvironments.busy.Peek() {
				t.Fatal("cancel mutated state")
			}
			click(trigger)
			click("Work")
			if len(s.tabs) != 3 || s.browsers[s.tabs[s.active].id].environment != items[0].ID {
				t.Fatal("did not open in existing environment")
			}
		})
	}
}
