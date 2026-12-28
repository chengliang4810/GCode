package workbench

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestBrowserRestorePinMenu(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			s := linkWorkspace(t)
			s.snapshot.Settings.Appearance.Mode = mode
			s.OpenBrowser("https://example.test/")
			tt := tabStripTester(s, 320, false)
			for _, label := range []string{"Pin tab", "Unpin tab"} {
				if err := tt.RightClick("Browser"); err != nil {
					t.Fatal(err)
				}
				if err := tt.ChooseMenuItem(label); err != nil {
					t.Fatal(err, tt.Menu())
				}
				tt.Frame()
				_, closeVisible := tt.Find("Close tab Browser")
				if s.HasPinnedBrowser() != (label == "Pin tab") || closeVisible == s.HasPinnedBrowser() {
					t.Fatalf("%s: pinned %v, close %v", label, s.HasPinnedBrowser(), closeVisible)
				}
			}
			s.CloseActive()
			s.OpenBrowser("")
			tt.Frame()
			if err := tt.Focus("Browser"); err != nil {
				t.Fatal(err)
			}
			tt.Key(ui.Cmd|ui.Shift, ui.KeyT)
			tt.Frame()
			if len(s.tabs) != 1 || s.browsers[s.tabs[0].id].data.URL != "https://example.test/" {
				t.Fatal("shortcut did not reuse the focused empty tab")
			}
		})
	}
}

func TestBrowserRestorePinProtection(t *testing.T) {
	s, dst := linkWorkspace(t), linkWorkspace(t)
	first := s.openBrowser("", "https://first.test/")
	for i := range 17 {
		id := s.openBrowser("", fmt.Sprintf("https://example.test/%d", i))
		s.setBrowserPinned(id, true)
		if s.tabs[s.active].id != id || s.browsers[id].pinned != (i < 16) {
			t.Fatalf("lost selection or pin limit at %d", i)
		}
	}
	tab := s.tabs[0]
	s.selectTab(0)
	s.CloseActive()
	s.closeOtherTabs(s.tabs[s.tabIndex("browser", first)])
	s.moveTab(TabDrag{Kind: "browser", ID: first}, TabDrag{Kind: "browser", ID: tab.id})
	if s.pinCount() != 16 || len(s.tabs) != 17 || s.tabs[0] != tab || len(s.closedBrowsers) != 1 {
		t.Fatalf("pin boundary broken: %+v", s.tabs)
	}
	if _, ok := s.TransferTab(dst, "browser", tab.id); ok || dst.TabCount() != 0 || s.DetachTab("browser", tab.id) {
		t.Fatal("detached a pinned tab")
	}
	s.setBrowserPinned(tab.id, false)
	if s.tabs[15] != tab || s.active != 15 {
		t.Fatal("unpin lost the selected tab or moved it past regular tabs")
	}
}

func TestBrowserRestorePinnedAddressAndReopen(t *testing.T) {
	s := linkWorkspace(t)
	s.BrowserEnvironments = OpenBrowserEnvironments("")
	s.BrowserEnvironments.items.Set([]browserEnvironment{{ID: "env-one", Name: "One", Color: browserEnvironmentColors[0]}})
	id := s.openBrowserIn("https://pinned.test/", "env-one")
	s.setBrowserPinned(id, true)
	b := s.browsers[id]
	if s.openFromPinned(b, b.data.URL) {
		t.Fatal("reload opened a new tab")
	}
	b.address.Set("https://next.test/")
	if !s.openFromPinned(b, b.address.Peek()) || s.TabCount() != 2 || b.address.Peek() != b.data.URL || b.data.URL != "https://pinned.test/" {
		t.Fatal("address bar replaced the pin")
	}
	s.CloseActive()
	if !s.ReopenClosedBrowser() || s.TabCount() != 2 || !s.pinnedTab(s.tabs[0]) {
		t.Fatal("reopen replaced the pin")
	}
	if got := s.browsers[s.tabs[s.active].id]; got.environment != "env-one" || got.data.URL != "https://next.test/" {
		t.Fatalf("reopened %s in %s", got.data.URL, got.environment)
	}
}

func TestBrowserRestoreClosedScopeAndLimit(t *testing.T) {
	s := linkWorkspace(t)
	for i := range 27 {
		s.OpenBrowser(fmt.Sprintf("https://example.test/%d", i))
		s.CloseActive()
	}
	s.SwitchSession("child")
	if s.ReopenClosedBrowser() {
		t.Fatal("another conversation inherited the closed stack")
	}
	s.SwitchSession("root")
	for i := 26; i >= 2; i-- {
		if !s.ReopenClosedBrowser() || s.browsers[s.tabs[s.active].id].data.URL != fmt.Sprintf("https://example.test/%d", i) {
			t.Fatalf("wrong closed page at %d", i)
		}
	}
	if s.ReopenClosedBrowser() {
		t.Fatal("retained more than 25 closed tabs")
	}
}

func TestBrowserRestoreSessionsAndPrivacy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tabs.json")
	env := OpenBrowserEnvironments("")
	env.items.Set([]browserEnvironment{{ID: "env-work", Name: "Work", Color: env.nextColor()}})
	s, leaf := linkWorkspace(t), linkWorkspace(t)
	s.ProjectID, leaf.ProjectID, leaf.Host = "project", "project", "pane"
	s.BrowserEnvironments, leaf.BrowserEnvironments = env, env
	s.BrowserSessions = OpenBrowserSessions(path)
	leaf.BrowserSessions = s.BrowserSessions
	normal := s.openBrowser("", "https://normal.test/")
	s.browsers[normal].data.Title = "Normal"
	pin := s.openBrowserIn("https://pin.test/", "env-work")
	s.setBrowserPinned(pin, true)
	for _, kind := range []string{"automated", "remote", "private", "temporary"} {
		id := s.browserTabID("")
		b := newBrowser(id, "https://excluded.test/"+kind)
		b.automated, b.remote = kind == "automated", kind == "remote"
		if !b.automated && !b.remote {
			b.environment = kind
		}
		s.browsers[id] = b
		s.choose("browser", id, "Excluded")
		s.setBrowserPinned(id, true)
		if _, ok := s.TransferTab(leaf, "browser", id); ok || leaf.TabCount() > 0 || b.pinned {
			t.Fatalf("transferred or pinned %s tab", kind)
		}
		s.CloseActive()
	}
	if err := s.OpenFilePreview(filepath.Join(t.TempDir(), "excluded.html"), "excluded.html"); err != nil {
		t.Fatal(err)
	}
	s.CloseActive()
	if s.ReopenClosedBrowser() {
		t.Fatal("excluded page entered closed stack")
	}
	s.selectTab(0)
	s.SwitchSession("child")
	s.browsers[normal].syncPageURL("https://background.test/")
	s.OpenBrowser("https://child.test/")
	s.OpenBrowser("https://closed.test/")
	s.CloseActive()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "excluded") || strings.Contains(string(data), "closed.test") {
		t.Fatalf("unexpected session data %s, %v", data, err)
	}
	next := linkWorkspace(t)
	next.BrowserEnvironments, next.BrowserSessions = env, OpenBrowserSessions(path)
	next.ProjectID = "project"
	next.SwitchSession("child")
	if len(next.tabs) != 1 || next.browsers[next.tabs[0].id].data.URL != "https://child.test/" || next.ReopenClosedBrowser() {
		t.Fatal("child session or closed stack leaked across restart")
	}
	next.SwitchSession("root")
	next.RestoreBrowsers()
	if len(next.tabs) != 2 || next.active != 0 || !next.pinnedTab(next.tabs[0]) || next.tabs[1].title != "Normal" || next.browsers[next.tabs[0].id].environment != "env-work" {
		t.Fatalf("restored tabs %+v active %d", next.tabs, next.active)
	}
	if next.browsers[next.tabs[1].id].data.URL != "https://background.test/" {
		t.Fatal("background navigation lost on shutdown")
	}
	next.PruneSessions(map[string]bool{"root": true})
	next.SwitchSession("child")
	if next.TabCount() != 0 {
		t.Fatal("deleted session restored")
	}
}

func TestBrowserRestoreLeafLayout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tabs.json")
	src, dst := linkWorkspace(t), linkWorkspace(t)
	env := OpenBrowserEnvironments("")
	env.items.Set([]browserEnvironment{{ID: "env-one", Name: "One", Color: env.nextColor()}})
	src.BrowserEnvironments, dst.BrowserEnvironments = env, env
	src.BrowserSessions = OpenBrowserSessions(path)
	dst.BrowserSessions = src.BrowserSessions
	dst.ProjectID, dst.Host = "project", "pane-2"
	dst.OpenSurface("changes")
	id := src.openBrowserIn("https://leaf.test/", "env-one")
	if _, ok := src.TransferTab(dst, "browser", id); !ok || src.ReopenClosedBrowser() || dst.browsers[id].environment != "env-one" {
		t.Fatal("drag did not preserve environment or polluted closed stack")
	}
	dst.setBrowserPinned(id, true)
	dst.SetConversation("child")
	dst.OpenBrowser("https://more.test/")
	dst.selectTab(1)
	want, active := dst.Tabs()
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
	for _, project := range []string{"other", "project"} {
		reopened := linkWorkspace(t)
		reopened.Host, reopened.ProjectID = dst.Host, project
		reopened.BrowserSessions, reopened.BrowserEnvironments = OpenBrowserSessions(path), env
		reopened.Reopen(want, active)
		if project == "other" {
			if len(reopened.browsers) != 0 {
				t.Fatal("another project restored this pane")
			}
			continue
		}
		got, pick := reopened.Tabs()
		if !slices.Equal(got, want) || active != pick || !reopened.browsers[id].pinned || reopened.browsers[id].environment != "env-one" {
			t.Fatalf("got %v @%d want %v @%d", got, pick, want, active)
		}
		reopened.setBrowserPinned(id, false)
		reopened.closeOtherTabs(reopened.tabs[1])
		if len(reopened.savedBrowsers().Tabs) != 0 {
			t.Fatal("closed leaf pages retained in storage")
		}
	}
}

func TestBrowserSessionFlushRetriesOnlyUnpublishedState(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(parent, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parent, "tabs.json")
	store := OpenBrowserSessions(path)
	s := linkWorkspace(t)
	s.ProjectID = "project"
	s.BrowserSessions = store
	s.OpenBrowser("https://saved.test/")
	if err := store.Flush(); err == nil {
		t.Fatal("write through regular file succeeded")
	}
	if err := store.Flush(); err == nil {
		t.Fatal("failed write lost its pending state")
	}
	if err := os.Remove(parent); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := OpenBrowserSessions(path)
	if len(reopened.sessions) != 1 {
		t.Fatalf("close failed to publish tabs: %+v", reopened.sessions)
	}
}
