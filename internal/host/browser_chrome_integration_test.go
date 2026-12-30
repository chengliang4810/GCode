//go:build integration

package host

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/browser"
	"gcode/internal/browser/extension"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/workbench"
)

// The test uses Chrome's real toolbar action and the shipping extension.
// Pairing codes travel through the child's stdin, never argv or a test log.
func TestChromeAction(t *testing.T) {
	if os.Getenv("GCODE_TEST_CFT") == "" {
		t.Skip("set GCODE_TEST_CFT to an isolated Chrome for Testing executable")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	site := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/details":
			fmt.Fprint(w, `<!doctype html><title>Second</title><p>Details loaded</p>`)
			return
		case "/protected":
			fmt.Fprint(w, `<!doctype html><title>Private</title><input type="password">`)
			return
		}
		fmt.Fprint(w, `<!doctype html><meta charset="utf-8"><title>Local test</title>
			<h1>Check this page</h1>
			<input id="name" aria-label="Name">
			<button id="save" onclick="document.querySelector('output').textContent=document.querySelector('#name').value+' verified'">Check</button>
			<output></output><input id="protected" autocomplete="cc-number" placeholder="private-field">`)
	})
	server, other := httptest.NewServer(site), httptest.NewServer(site)
	defer server.Close()
	defer other.Close()
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	workspace := new(workbench.State)
	embedded := workspace.BrowserController(core.HasBrowserSession)
	detach := core.BindBrowser(embedded)
	defer detach()
	for _, name := range []string{"Other conversation", "Authorized conversation"} {
		if err := core.CreateSession(ctx, contracts.CreateSession{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	session, sibling := state.Sessions[0].ID, state.Sessions[1].ID
	begin := func(id string) browserRoute {
		t.Helper()
		core.mu.Lock()
		defer core.mu.Unlock()
		return core.browserRouteLocked(id, false)
	}
	dir, err := core.ExportChromeExtension()
	if err != nil {
		t.Fatal(err)
	}
	driver := filepath.Join("..", "browser", "extension", "testdata", "chrome.mjs")
	cmd := exec.CommandContext(ctx, "node", driver, dir, t.TempDir(), extension.ID, server.URL+"/")
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		in.Close()
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	}()
	scanner := bufio.NewScanner(out)
	step := func(name, code, address string) {
		t.Helper()
		err := json.NewEncoder(in).Encode(map[string]string{"step": name, "code": code, "url": address})
		if err != nil || !scanner.Scan() || scanner.Text() != "ok" {
			t.Fatalf("Chrome action %s failed: %v", name, errors.Join(err, scanner.Err()))
		}
	}
	bridge := core.engines.chrome
	share := func() browserRoute {
		t.Helper()
		code, err := core.InviteChrome(session)
		if err != nil {
			t.Fatal(err)
		}
		pending := begin(session)
		if !errors.Is(pending.check(), browser.ErrChromeAuthorization) || !core.BrowserStatus(session).Pending {
			t.Fatal("browser available before the user authorized it")
		}
		step("grant", code, "")
		status := core.BrowserStatus(session)
		if status.Pending || status.ChromeOrigin != server.URL || status.Selected != browser.Chrome {
			t.Fatal("incorrect page shared")
		}
		if core.Browser() != embedded || begin(sibling).driver != embedded || !errors.Is(pending.check(), browser.ErrChromeAuthorization) {
			t.Fatal("Chrome exposed to a paired device, sibling or earlier turn")
		}
		snapshot, err := core.Snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		wire, err := json.Marshal(snapshot)
		if err != nil || strings.Contains(string(wire), code) || strings.Contains(string(wire), server.URL) {
			t.Fatal("local pairing information reached session projections")
		}
		route := begin(session)
		if route.check() != nil || route.driver != bridge || route.target.Grant == 0 {
			t.Fatal("authorized browser unavailable to new turn")
		}
		return route
	}
	disconnected := func() {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for bridge.Generation(session) != 0 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if bridge.Generation(session) != 0 {
			t.Fatal("authorization remained active")
		}
	}
	route := share()
	target := route.target
	tools := core.browserTools(route, true, false)
	call := func(name string, args string) (model.ToolOutput, error) {
		t.Helper()
		for _, tool := range tools {
			if tool.Definition().Name == name {
				return tool.Execute(ctx, "", json.RawMessage(args))
			}
		}
		t.Fatalf("missing tool %s", name)
		return model.ToolOutput{}, nil
	}
	controls, err := call("browser_read", `{"mode":"dom"}`)
	dom := controls.Text
	if err != nil || strings.Contains(dom, "private-field") || !strings.Contains(dom, "#name") || !strings.Contains(dom, "#save") {
		t.Fatalf("unexpected page controls: %v", err)
	}
	if _, err := bridge.Input(ctx, target, browser.Input{Kind: "type", Selector: "#protected", Text: "blocked"}); err == nil {
		t.Fatal("protected field was editable")
	}
	if _, err := bridge.Open(ctx, target, other.URL); err == nil {
		t.Fatal("unexpected origin accepted")
	}
	if _, err := call("browser_interact", `{"action":"type","selector":"#name","text":"GCode"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := call("browser_interact", `{"action":"click","selector":"#save"}`); err != nil {
		t.Fatal(err)
	}
	if result, err := call("browser_read", `{"mode":"text"}`); err != nil || !strings.Contains(result.Text, "GCode verified") {
		t.Fatalf("page verification failed: %v", err)
	}
	step("check", "", "")
	waitText := func(want string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			text, err := bridge.Read(ctx, target, false)
			if err == nil && strings.Contains(text, want) {
				return
			}
			if bridge.Generation(session) == 0 || time.Now().After(deadline) {
				t.Fatalf("did not see expected page %q after navigation: %v", want, err)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	if _, err := bridge.Open(ctx, target, server.URL+"/details"); err != nil {
		t.Fatal(err)
	}
	waitText("Details loaded")
	for _, nav := range []struct {
		action browser.Navigation
		want   string
	}{
		{browser.Back, "Check this page"}, {browser.Forward, "Details loaded"}, {browser.Reload, "Details loaded"}, {browser.Back, "Check this page"},
	} {
		if _, err := bridge.Navigate(ctx, target, nav.action); err != nil {
			t.Fatalf("%s: %v", nav.action, err)
		}
		waitText(nav.want)
	}
	step("revoke", "", "")
	disconnected()
	current := share()
	if _, err := call("browser_read", `{"mode":"text"}`); !errors.Is(err, browser.ErrEngineChanged) {
		t.Fatalf("old task reused the new connection: %v", err)
	}
	if _, err := bridge.Read(ctx, target, false); !errors.Is(err, browser.ErrChromeAuthorization) {
		t.Fatalf("stale grant survived: %v", err)
	}
	if err := current.driver.Close(ctx, current.target); err != nil {
		t.Fatal(err)
	}
	step("open", "", "")
	share()
	step("navigate", "", other.URL)
	disconnected()
	step("navigate", "", server.URL+"/protected")
	code, err := core.InviteChrome(session)
	if err != nil {
		t.Fatal(err)
	}
	step("protected", code, "")
	disconnected()
	detach()
	status := core.BrowserStatus(session)
	if status.CanSelect || status.Pending || status.Selected != browser.Automatic {
		t.Fatal("desktop shutdown retained a Chrome invitation")
	}
}
