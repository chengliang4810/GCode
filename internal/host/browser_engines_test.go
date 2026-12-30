package host

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gcode/internal/browser"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestBrowserEngineCapabilities(t *testing.T) {
	e := new(Host)
	for _, engine := range []browser.Engine{browser.Embedded, browser.Isolated, browser.Chrome} {
		t.Run(string(engine), func(t *testing.T) {
			for _, vision := range []bool{true, false} {
				r := browserRoute{browserPage: &browserPage{engine: engine}}
				tools := e.browserTools(r, vision, false)
				var names []string
				for _, tool := range tools {
					def := tool.Definition()
					names = append(names, def.Name)
					if def.Name == "browser_read" {
						_, err := parseBrowserArgs(def, []byte(`{"mode":"console"}`))
						if (err == nil) != (engine == browser.Embedded) {
							t.Fatalf("unexpected console capability for %s", engine)
						}
					}
					if engine == browser.Chrome && strings.Contains(def.Description, "temporary") {
						t.Fatalf("incorrect Chrome scope in %s", def.Name)
					}
					if engine == browser.Chrome && def.Name == "browser_navigate" && !strings.Contains(def.Description, "stays open") {
						t.Fatal("incorrect close behavior")
					}
				}
				for _, name := range contracts.BrowserToolNames() {
					want := true
					switch name {
					case "browser_eval":
						want = engine == browser.Embedded
					case "browser_screenshot":
						want = vision && engine != browser.Chrome
					}
					if slices.Contains(names, name) != want {
						t.Errorf("unexpected capability %s for vision=%t", name, vision)
					}
				}
			}
		})
	}
}

func TestHeadlessBrowserUnavailable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("GCODE_PINCHTAB", filepath.Join(home, "missing.exe"))
	e := openStorageTestCore(t, home)
	defer e.Close()
	if err := e.CreateSession(t.Context(), contracts.CreateSession{Name: "Local"}); err != nil {
		t.Fatal(err)
	}
	id := e.state.Sessions[0].ID
	status := e.BrowserStatus(id)
	if status.CanSelect || status.Installed || status.Effective != browser.Automatic || e.Browser() != nil {
		t.Fatalf("unavailable host advertised a browser: %+v", status)
	}
	if code, err := e.InviteChrome(id); code != "" || !errors.Is(err, browser.ErrChromeAuthorization) {
		t.Fatal("headless host issued a Chrome invitation")
	}
	if err := e.SelectBrowser(id, browser.Isolated); !errors.Is(err, browser.ErrUnavailable) {
		t.Fatalf("headless client selected a local engine: %v", err)
	}
	if err := e.InstallBrowser(t.Context()); err == nil {
		t.Fatal("ignored a missing explicitly selected executable")
	}
	e.mu.Lock()
	route := e.browserRouteLocked(id, false)
	e.mu.Unlock()
	if !errors.Is(route.check(), browser.ErrUnavailable) {
		t.Fatal("headless run received a browser without an executable")
	}
}

// Exercise the exact tools a turn receives without a desktop or a model API.
func TestHeadlessBrowserTools(t *testing.T) {
	path := os.Getenv("GCODE_TEST_PINCHTAB")
	if path == "" {
		t.Skip("set GCODE_TEST_PINCHTAB to a pinned release")
	}
	t.Setenv("GCODE_PINCHTAB", path)
	t.Setenv("GCODE_CHROME", os.Getenv("GCODE_TEST_CHROME"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><title>Server tools</title><main>Headless browser</main>
			<input aria-label="Message"><button onclick="document.querySelector('main').textContent='Saved '+document.querySelector('input').value">Save</button>`)
	}))
	defer server.Close()
	e := openStorageTestCore(t, t.TempDir())
	defer e.Close()
	ctx := t.Context()
	if err := e.CreateSession(ctx, contracts.CreateSession{Name: "Headless"}); err != nil {
		t.Fatal(err)
	}
	id := e.state.Sessions[0].ID
	status := e.BrowserStatus(id)
	if !status.Installed || status.CanSelect || status.NeedsChrome || status.Effective != browser.Isolated || e.Browser() != nil {
		t.Fatalf("unexpected engine or remote exposure: %+v", status)
	}
	e.mu.Lock()
	route := e.browserRouteLocked(id, false)
	e.mu.Unlock()
	if err := route.check(); err != nil {
		t.Fatal(err)
	}
	tools := e.browserTools(route, true, false)
	call := func(name string, args map[string]string) (model.ToolOutput, error) {
		t.Helper()
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		for _, tool := range tools {
			if tool.Definition().Name == name {
				return tool.Execute(ctx, "", raw)
			}
		}
		t.Fatalf("missing tool %s", name)
		return model.ToolOutput{}, nil
	}
	invoke := func(name string, args map[string]string) model.ToolOutput {
		t.Helper()
		result, err := call(name, args)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return result
	}
	invoke("browser_navigate", map[string]string{"action": "open", "url": server.URL})
	selector := func(name string) string {
		t.Helper()
		dom := invoke("browser_read", map[string]string{"mode": "dom"})
		var rows []struct{ Selector, Name string }
		if err := json.Unmarshal([]byte(dom.Text), &rows); err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.Name == name {
				return row.Selector
			}
		}
		t.Fatalf("could not find %s on local page", name)
		return ""
	}
	invoke("browser_interact", map[string]string{"action": "type", "selector": selector("Message"), "text": "GCode"})
	invoke("browser_interact", map[string]string{"action": "click", "selector": selector("Save")})
	if got := invoke("browser_read", map[string]string{"mode": "text"}); !strings.Contains(got.Text, "Saved GCode") {
		t.Fatal("could not verify form through the browser tools")
	}
	if got := invoke("browser_screenshot", map[string]string{}); len(got.Images) != 1 {
		t.Fatal("missing visual verification")
	}
	if err := e.ArchiveSession(ctx, contracts.ArchiveSession{ID: id, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := call("browser_navigate", map[string]string{"action": "open", "url": server.URL}); !errors.Is(err, browser.ErrEngineChanged) {
		t.Fatalf("archived conversation retained access: %v", err)
	}
	if err := e.ArchiveSession(ctx, contracts.ArchiveSession{ID: id, Enabled: false}); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	next := e.browserRouteLocked(id, false)
	e.mu.Unlock()
	if next.driver == route.driver || next.check() != nil {
		t.Fatal("a retired browser was recycled")
	}
	if _, err := next.driver.Read(ctx, next.target, false); !errors.Is(err, browser.ErrTab) {
		t.Fatal("previous page survived archive")
	}
	if err := e.DeleteSession(ctx, contracts.DeleteSession{ID: id}); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(next.check(), browser.ErrEngineChanged) {
		t.Fatal("deleted session still has browser access")
	}
}
