//go:build e2e && windows

package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"gcode/internal/contracts"

	"github.com/lxn/win"
	"golang.org/x/sys/windows"
)

func TestDesktopBrowserPersonal(t *testing.T) {
	requireNativeDesktop(t)
	binary, artifacts := testPaths(t)
	data := browserTestDirectory(t)
	t.Setenv("WEBVIEW2_USER_DATA_FOLDER", "")
	t.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "")
	core := openProfile(t, data)
	execute(t, core, contracts.CreateSession{Name: "Another conversation"})
	execute(t, core, contracts.CreateSession{Name: "Personal browser"})
	sessions := snapshot(t, core).Sessions
	if len(sessions) != 2 {
		t.Fatalf("created %d conversations", len(sessions))
	}
	session, other := sessions[0].ID, sessions[1].ID
	closeProfile(t, core)

	// A fresh response after restart must read the existing marker, even if
	// the desktop has already restored the saved title and URL.
	var restarted atomic.Bool
	var loads atomic.Int32
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/home" && r.URL.Path != "/note" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		loads.Add(1)
		fmt.Fprintf(w, `<!doctype html><p>Personal browser</p><p>Personal tab</p><script>
			const restored = %t;
			if (!restored && !localStorage.owner)
				localStorage.owner = location.pathname === "/home" ? "default" : "work";
			document.title = (restored ? "Restored " : "") + location.pathname + " " + localStorage.owner;
		</script>`, restarted.Load())
	}))
	defer site.Close()
	home, note := site.URL+"/home", site.URL+"/note"
	start := func(phase string) *nativeApp {
		t.Helper()
		app := startApp(t, binary, artifacts, phase, data, "--local")
		app.act("back-to-conversations", "press", "")
		app.act("sidebar-session:"+session, "press", "")
		app.waitKey("titlebar-session-info")
		app.act("titlebar-right-pane", "press", "")
		return app
	}
	app := start("personal")
	app.act("browser", "press", "")
	first := strings.TrimPrefix(app.awaitKeyPrefix("browser-address:"), "browser-address:")
	address := "browser-address:" + first
	app.act(address, "setValue", home)
	app.act("browser-go:"+first, "press", "")
	app.personalPage(home, "/home default", "Default")
	preview := func() {
		t.Helper()
		app.act("browser-more:"+first, "press", "")
		app.act("browser-preview:"+first, "press", "")
		app.waitChecked("titlebar-right-pane", false)
		app.waitKey("browser-show-page:" + first)
	}
	waitHidden := func() {
		t.Helper()
		app.await("personal preview hidden", func() error {
			tree, err := app.client.tree()
			if err != nil {
				return err
			}
			if _, err := tree.findKey("browser-show-page:" + first); err == nil {
				return fmt.Errorf("preview still open")
			}
			return nil
		})
	}
	beforePreview := loads.Load()
	preview()
	app.capture("personal-preview")
	app.act("sidebar-session:"+other, "press", "")
	waitHidden()
	app.act("sidebar-session:"+session, "press", "")
	app.waitKey("browser-show-page:" + first)
	app.act("browser-show-page:"+first, "press", "")
	app.personalPage(home, "/home default", "Default")
	preview()
	app.act("browser-hide-preview:"+first, "press", "")
	waitHidden()
	app.act("titlebar-right-pane", "press", "")
	app.personalPage(home, "/home default", "Default")
	if loads.Load() != beforePreview {
		t.Fatal("moving the page through a floating preview reloaded it")
	}
	app.act(address, "setValue", note)
	app.act("browser-go:"+first, "press", "")
	app.personalPage(note, "/note default", "Default")
	app.act("browser-back:"+first, "press", "")
	app.personalPage(home, "/home default", "Default")
	app.act("browser-forward:"+first, "press", "")
	app.personalPage(note, "/note default", "Default")
	pageKey := "browser-page:" + first
	for _, key := range []string{"CmdOrCtrl+R", "CmdOrCtrl+Shift+R", "F5"} {
		app.act(pageKey, "focus", "")
		before := loads.Load()
		app.personalKey(key)
		app.await("web view refreshed by "+key, func() error {
			if loads.Load() <= before {
				return fmt.Errorf("no new page request after %s", key)
			}
			return nil
		})
		app.personalPage(note, "/note default", "Default")
	}
	app.act(pageKey, "focus", "")
	app.personalKey("Alt+Left")
	app.personalPage(home, "/home default", "Default")
	app.act(pageKey, "focus", "")
	app.personalKey("Alt+Right")
	app.personalPage(note, "/note default", "Default")
	app.act(pageKey, "focus", "")
	app.personalKey("CmdOrCtrl+L")
	app.waitKey("browser-history-visit:" + home)
	app.act(address, "setValue", "hom")
	app.waitKey("browser-history-visit:" + home)
	app.capture("history")
	app.act("browser-history-visit:"+home, "press", "")
	app.personalPage(home, "/home default", "Default")
	app.pinPersonalPage(first)
	app.checkPersonalFind(first)

	app.act(address, "setValue", note)
	app.act("browser-go:"+first, "press", "")
	second := app.personalPage(note, "/note default", "Default")
	if second == first {
		t.Fatal("address submission replaced the pinned page")
	}
	app.act("workspace-close:browser:"+second, "press", "")
	app.personalPage(home, "/home default", "Default")
	app.personalKey("CmdOrCtrl+Shift+T")
	reopened := app.personalPage(note, "/note default", "Default")

	app.act("browser-environments:"+reopened, "press", "")
	app.act("environment-create", "press", "")
	app.act("environment-name", "setValue", "Work")
	app.act("environment-confirm", "press", "")
	work := app.personalPage(note, "/note work", "Work")
	app.act("browser-environments:"+work, "press", "")
	app.act("environment-open:", "press", "")
	back := app.personalPage(note, "/note default", "Default")
	app.act("workspace-close:browser:"+back, "press", "")
	app.personalPage(note, "/note work", "Work")
	app.act("browser:"+first, "press", "")
	app.personalPage(home, "/home default", "Default")

	app.capture("pinned")
	app.closeBrowserWindow()
	checkSaved := func() error {
		var saved []struct {
			Session, Active string
			Tabs            []struct {
				ID, URL, Environment string
				Pinned               bool
			}
		}
		if err := readProfileFile(data, "browser-tabs.json", &saved); err != nil {
			return err
		}
		if len(saved) != 1 || saved[0].Session != session || saved[0].Active != first || len(saved[0].Tabs) != 3 {
			return fmt.Errorf("saved tabs: %+v", saved)
		}
		tabs := saved[0].Tabs
		if tabs[0].ID != first || !tabs[0].Pinned || tabs[0].URL != home || tabs[0].Environment != "" ||
			tabs[1].ID != reopened || tabs[1].Pinned || tabs[1].URL != note || tabs[1].Environment != "" ||
			tabs[2].ID != work || tabs[2].Pinned || tabs[2].URL != note || tabs[2].Environment == "" {
			return fmt.Errorf("unexpected saved tabs: %+v", tabs)
		}
		return nil
	}
	if err := checkSaved(); err != nil {
		t.Fatal(err)
	}

	restarted.Store(true)
	app = start("restart")
	pinned := app.personalPage(home, "Restored /home default", "Default")
	var restoredKeys []string
	app.await("restored personal tabs in order", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		if _, err := tree.findKey("workspace-close:browser:" + pinned); err == nil {
			return fmt.Errorf("restored pin can be closed")
		}
		var keys, titles []string
		for _, n := range tree.Nodes {
			var key string
			if json.Unmarshal(n.Key, &key) == nil && strings.HasPrefix(key, "browser:") {
				keys = append(keys, key)
				titles = append(titles, n.Label)
			}
		}
		if !slices.Equal(titles, []string{"Restored /home default", "Restored /note default", "Restored /note work"}) {
			return fmt.Errorf("titles: %v", titles)
		}
		restoredKeys = keys
		return nil
	})
	app.act(restoredKeys[1], "press", "")
	app.personalPage(note, "Restored /note default", "Default")
	app.act(restoredKeys[2], "press", "")
	work = app.personalPage(note, "Restored /note work", "Work")
	app.capture("restored")

	waitHistory := func(want ...string) {
		t.Helper()
		app.await(fmt.Sprintf("saved history %v", want), func() error {
			var visits []struct{ URL string }
			if err := readProfileFile(data, "browser-history.json", &visits); err != nil {
				return err
			}
			var got []string
			for _, visit := range visits {
				got = append(got, visit.URL)
			}
			if !slices.Equal(got, want) {
				return fmt.Errorf("visits: %v", got)
			}
			return nil
		})
	}
	app.act("browser-address:"+work, "focus", "")
	app.act("browser-history-remove:"+home, "press", "")
	waitHistory(note)
	app.act("browser-history-clear:"+work, "press", "")
	app.waitKey("browser-history-confirm:" + work)
	app.captureAfterIdle("clear-confirmation")
	app.holdClearHistory("browser-history-confirm:" + work)
	waitHistory()
	app.personalPage(note, "Restored /note work", "Work")
	app.closeBrowserWindow()
}

// A native mouse move from outside the test window cancels a held pointer.
// Hold Enter on the focused confirmation without moving the system cursor.
func (app *nativeApp) holdClearHistory(key string) {
	app.t.Helper()
	app.act(key, "focus", "")
	app.await("clear history confirmation focused", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		node, err := tree.findKey(key)
		if err != nil {
			return err
		}
		if tree.Focus != node.ID {
			return fmt.Errorf("clear history does not have focus")
		}
		return nil
	})
	enter := func(kind string) {
		app.t.Helper()
		events := []map[string]string{{"type": kind, "key": "Enter"}}
		if err := app.client.call("input", map[string]any{"events": events}, nil); err != nil {
			app.t.Fatal(err)
		}
	}
	start := time.Now()
	enter("keyDown")
	defer enter("keyUp")
	app.awaitDeleteConfirmation(key, start)
}

func (app *nativeApp) checkPersonalFind(id string) {
	app.t.Helper()
	waitMatch := func(want string) {
		app.t.Helper()
		app.await("find in page "+want, func() error {
			tree, err := app.client.tree()
			if err != nil {
				return err
			}
			for _, n := range tree.Nodes {
				if n.Role == "text" && n.Label == want {
					return nil
				}
			}
			return fmt.Errorf("missing match counter %q", want)
		})
	}
	app.act("browser-more:"+id, "press", "")
	app.act("browser-find:"+id, "press", "")
	app.act("browser-find-input:"+id, "setValue", "Personal")
	waitMatch("1/2")
	app.act("browser-find-next:"+id, "press", "")
	waitMatch("2/2")
	app.act("browser-find-prev:"+id, "press", "")
	waitMatch("1/2")
	app.act("browser-find-close:"+id, "press", "")
	find := "browser-find-input:" + id
	for i := 0; i < 2; i++ {
		app.act("browser-page:"+id, "focus", "")
		app.personalKey("CmdOrCtrl+F")
		app.await("search field has focus", func() error {
			tree, err := app.client.tree()
			if err != nil {
				return err
			}
			node, err := tree.findKey(find)
			if err != nil || tree.Focus != node.ID {
				return fmt.Errorf("focus = %q, expected %s: %v", tree.Focus, find, err)
			}
			return nil
		})
		if i == 0 {
			app.act(find, "setValue", "Personal")
			waitMatch("1/2")
		}
	}
	app.personalKey("Escape")
	app.await("Esc closes find", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		if _, err = tree.findKey(find); err == nil {
			return fmt.Errorf("find remains open")
		}
		return nil
	})
}

func (app *nativeApp) closeBrowserWindow() {
	app.t.Helper()
	app.waitKey("window-close")
	// Closing the last window can end the automation connection before the
	// click is acknowledged. The exit code is the authoritative outcome.
	clickErr := app.client.call("act", map[string]string{"key": "window-close", "action": "press"}, nil)
	select {
	case <-app.done:
		app.stop()
		if app.waitErr != nil {
			app.t.Fatalf("browser desktop exited with %v (close: %v)", app.waitErr, clickErr)
		}
	case <-time.After(stateTimeout):
		app.stop()
		app.t.Fatalf("browser desktop did not exit after close: %v", clickErr)
	}
}

func (app *nativeApp) personalPage(url, title, environment string) string {
	app.t.Helper()
	var id string
	app.awaitWithin(30*time.Second, title+" in "+environment, func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		for _, n := range tree.Nodes {
			var key string
			if json.Unmarshal(n.Key, &key) != nil || !strings.HasPrefix(key, "browser-address:") {
				continue
			}
			id = strings.TrimPrefix(key, "browser-address:")
			tab, err := tree.findKey("browser:" + id)
			if err != nil {
				return err
			}
			env, err := tree.findKey("browser-environments:" + id)
			if err != nil {
				return err
			}
			if !tab.checked() || tab.Label != title || n.Value != url || env.Label != "Browser environments — "+environment {
				return fmt.Errorf("tab %s: %q, address %q, %q", id, tab.Label, n.Value, env.Label)
			}
			if _, err := tree.findKey("browser-page:" + id); err != nil {
				return err
			}
			_, err = tree.findKey("browser-reload:" + id)
			return err
		}
		return fmt.Errorf("no browser address")
	})
	return id
}

func (app *nativeApp) personalKey(key string) {
	app.t.Helper()
	events := []map[string]string{{"type": "key", "key": key}}
	if err := app.client.call("input", map[string]any{"events": events}, nil); err != nil {
		app.t.Fatal(err)
	}
}

func (app *nativeApp) pinPersonalPage(id string) {
	app.t.Helper()
	app.act("browser:"+id, "focus", "")
	app.personalKey("Shift+F10")
	// The native menu is outside the MyGo tree. Match the test process
	// and the menu command before posting keys to that popup alone.
	const menuClass, mnGetHMenu = 0x8000, 0x01e1
	find := windows.NewLazySystemDLL("user32.dll").NewProc("FindWindowExW")
	var moved bool
	app.await("native Pin tab command", func() error {
		var after uintptr
		for {
			raw, _, _ := find.Call(0, after, menuClass, 0)
			if raw == 0 {
				return fmt.Errorf("no menu for the test desktop")
			}
			after = raw
			hwnd := win.HWND(raw)
			var pid uint32
			win.GetWindowThreadProcessId(hwnd, &pid)
			if pid != uint32(app.cmd.Process.Pid) || !win.IsWindowVisible(hwnd) {
				continue
			}
			menu := win.HMENU(win.SendMessage(hwnd, mnGetHMenu, 0, 0))
			var buf [64]uint16
			item := win.MENUITEMINFO{
				CbSize: uint32(unsafe.Sizeof(win.MENUITEMINFO{})), FMask: win.MIIM_STRING | win.MIIM_STATE,
				DwTypeData: &buf[0], Cch: uint32(len(buf)),
			}
			if !win.GetMenuItemInfo(menu, 0, 1, &item) || windows.UTF16ToString(buf[:]) != "Pin tab" || item.FState&win.MFS_DISABLED != 0 {
				return fmt.Errorf("expected Pin tab first, got %q state=%d", windows.UTF16ToString(buf[:]), item.FState)
			}
			if item.FState&win.MFS_HILITE == 0 {
				if !moved {
					if win.PostMessage(hwnd, win.WM_KEYDOWN, win.VK_DOWN, 0) == 0 {
						app.t.Fatal("could not highlight Pin tab")
					}
					moved = true
				}
				return fmt.Errorf("Pin tab is not highlighted, state=%d", item.FState)
			}
			if win.PostMessage(hwnd, win.WM_KEYDOWN, win.VK_RETURN, 0) == 0 {
				app.t.Fatal("could not choose Pin tab")
			}
			return nil
		}
	})
	app.await("pin hides the close button", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		if _, err := tree.findKey("browser:" + id); err != nil {
			return err
		}
		if _, err := tree.findKey("workspace-close:browser:" + id); err == nil {
			return fmt.Errorf("close button still visible")
		}
		return nil
	})
}
