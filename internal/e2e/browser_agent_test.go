//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/browser"
	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestDesktopAgentBrowser(t *testing.T) {
	requireNativeDesktop(t)
	runDesktopAgentBrowser(t, browser.Embedded)
}

func TestDesktopIsolatedBrowser(t *testing.T) {
	path := os.Getenv("GCODE_TEST_PINCHTAB")
	if path == "" {
		t.Skip("set GCODE_TEST_PINCHTAB to the official executable")
	}
	t.Setenv("GCODE_PINCHTAB", path)
	t.Setenv("GCODE_CHROME", os.Getenv("GCODE_TEST_CHROME"))
	runDesktopAgentBrowser(t, browser.Isolated)
}

// Exercise the desktop selection, real turn loop and browser against a local page.
// Each request to the isolated Chat endpoint must contain the previous result.
func runDesktopAgentBrowser(t *testing.T, engine browser.Engine) {
	t.Helper()
	binary, artifacts := testPaths(t)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/details" {
			fmt.Fprint(w, `<!doctype html><title>Detail page</title><main>Second page loaded</main>`)
			return
		}
		fmt.Fprint(w, `<!doctype html><title>Workbench QA</title>
		<style>body{font:18px sans-serif;padding:36px;min-height:240vh}button,input{font:inherit;padding:12px}button{color:white;background:#2679a1;border:0}</style>
		<main><h1>Browser interaction</h1><input id="value" placeholder="Message"><button id="apply">Confirm</button><p id="answer">Pending</p></main>
		<script>document.querySelector("button").onclick=()=>{document.querySelector("p").textContent="Saved "+document.querySelector("input").value;console.log("Confirmation handled")}</script>`)
	}))
	defer site.Close()
	type step struct{ name, args, expected string }
	steps := []step{
		{"browser_navigate", fmt.Sprintf(`{"action":"open","url":%q}`, site.URL+"/"), "Workbench QA"},
		{"browser_navigate", fmt.Sprintf(`{"action":"open","url":%q}`, site.URL+"/details"), "Detail page"},
		{"browser_navigate", `{"action":"back"}`, "Workbench QA"},
		{"browser_read", `{"mode":"text"}`, "Browser interaction"},
		{"browser_navigate", `{"action":"forward"}`, "Detail page"},
		{"browser_read", `{"mode":"text"}`, "Second page loaded"},
		{"browser_navigate", `{"action":"back"}`, "Workbench QA"},
		{"browser_navigate", `{"action":"reload"}`, "Workbench QA"},
		{"browser_read", `{"mode":"dom"}`, "Confirm"},
		{"browser_eval", `{"code":"history.pushState({}, '', '#form'); return location.hash"}`, "#form"},
		{"browser_navigate", `{"action":"back"}`, "Workbench QA"},
		{"browser_eval", `{"code":"location.hash === '' ? 'At start' : 'Wrong location'"}`, "At start"},
		{"browser_navigate", `{"action":"forward"}`, "Workbench QA"},
		{"browser_eval", `{"code":"location.hash"}`, "#form"},
		{"browser_interact", `{"action":"type","selector":"#value","text":"原生页面"}`, "Workbench QA"},
		{"browser_interact", `{"action":"press","key":"Tab"}`, "Workbench QA"},
		{"browser_eval", `{"code":"document.activeElement.id"}`, "apply"},
		{"browser_interact", `{"action":"click","selector":"#apply"}`, "Workbench QA"},
		{"browser_read", `{"mode":"text"}`, "Saved 原生页面"},
		{"browser_read", `{"mode":"console"}`, "Confirmation handled"},
		{"browser_eval", `{"code":"document.getElementById('answer').innerText"}`, "Saved 原生页面"},
		{"browser_screenshot", "{}", "data:image/"},
		{"browser_interact", `{"action":"scroll","dy":0.5}`, "Scrolled"},
		{"browser_eval", `{"code":"scrollY>0?'Moved down':'Still at top'"}`, "Moved down"},
		{"browser_interact", `{"action":"scroll","dy":-1}`, "Scrolled"},
		{"browser_interact", `{"action":"scroll","dy":-1}`, "Scroll boundary reached"},
		{"browser_interact", `{"action":"click","selector":"#apply"}`, browser.ErrTakenOver.Error()},
		{"browser_navigate", `{"action":"close"}`, "OK"},
	}
	if engine == browser.Isolated {
		steps = []step{
			{"browser_navigate", fmt.Sprintf(`{"action":"open","url":%q}`, site.URL+"/"), "Workbench QA"},
			{"browser_read", `{"mode":"text"}`, "Browser interaction"},
			{"browser_read", `{"mode":"dom"}`, "Confirm"},
			{"browser_screenshot", "{}", "data:image/"},
			{"browser_navigate", `{"action":"close"}`, "OK"},
		}
	}
	pause, resume := make(chan struct{}), make(chan struct{})
	allowPause, allowResume := sync.OnceFunc(func() { close(pause) }), sync.OnceFunc(func() { close(resume) })
	var turn atomic.Int32
	done := make(chan error, 1)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 10<<20))
		n := int(turn.Add(1)) - 1
		finish := func(err error) {
			select {
			case done <- err:
			default:
			}
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"Browser check finished."},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if err != nil {
			finish(err)
			return
		}
		var request struct {
			Messages []struct {
				Role    string
				Content json.RawMessage
			}
			Tools []struct {
				Function struct {
					Name       string
					Parameters struct {
						Properties map[string]struct{ Enum []any }
					}
				}
			}
		}
		if err := json.Unmarshal(body, &request); err != nil {
			finish(err)
			return
		}
		if n == 0 {
			var tools = map[string]bool{}
			for _, tool := range request.Tools {
				tools[tool.Function.Name] = true
				if tool.Function.Name == "browser_read" {
					modes := tool.Function.Parameters.Properties["mode"].Enum
					if slices.Contains(modes, "console") != (engine == browser.Embedded) {
						finish(fmt.Errorf("unexpected browser_read modes: %v", modes))
						return
					}
				}
			}
			if engine == browser.Isolated && tools["browser_eval"] {
				finish(fmt.Errorf("embedded tools exposed in the isolated browser"))
				return
			}
			for _, item := range steps {
				if !tools[item.name] {
					finish(fmt.Errorf("missing %s", item.name))
					return
				}
			}
		} else if n <= len(steps) {
			prev := steps[n-1]
			last := ""
			for i := len(request.Messages) - 1; i >= 0 && request.Messages[i].Role != "assistant"; i-- {
				last += string(request.Messages[i].Content)
			}
			if !strings.Contains(last, prev.expected) {
				finish(fmt.Errorf("%s returned %s, expected %q", prev.name, last[:min(260, len(last))], prev.expected))
				return
			}
		}
		if n >= len(steps) {
			finish(nil)
			return
		}
		var gate chan struct{}
		if engine == browser.Embedded && n == len(steps)-2 {
			gate = pause
		} else if n == len(steps)-1 {
			gate = resume
		}
		if gate != nil {
			select {
			case <-gate:
			case <-r.Context().Done():
				return
			case <-time.After(25 * time.Second):
				finish(fmt.Errorf("manual control did not change"))
				return
			}
		}
		item := steps[n]
		fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"web-%d","function":{"name":%q,"arguments":%q}}]},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n", n, item.name, item.args)
	}))
	defer provider.Close()
	data := browserTestDirectory(t)
	store, err := storage.Open(storage.Options{Directory: data})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionCore(t, host.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	ctx := t.Context()
	config := model.Provider{ID: "webqa", Name: "Web QA", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "web", InputTypes: []string{"text", "image"}}}}
	if err := core.SaveProvider(ctx, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: config}}); err != nil {
		t.Fatal(err)
	}
	if err := core.CreateSession(ctx, contracts.CreateSession{Name: "Agent browser"}); err != nil {
		t.Fatal(err)
	}
	snap, err := core.Snapshot(ctx)
	if err != nil || len(snap.Sessions) == 0 {
		t.Fatalf("no browser session: %v", err)
	}
	id := snap.Sessions[0].ID
	modelID := "webqa/web"
	if err := core.UpdateSession(ctx, contracts.UpdateSession{ID: id, ModelID: &modelID}); err != nil {
		t.Fatal(err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	app := startApp(t, binary, artifacts, "browser-agent", data, "--local", "--appearance", "dark", "--width", "1280", "--height", "820")
	defer app.stop()
	defer allowPause()
	defer allowResume()
	app.act("back-to-conversations", "press", "")
	app.act("sidebar-session:"+id, "press", "")
	app.waitKey("titlebar-session-info")
	if engine == browser.Isolated {
		app.act("sidebar-settings", "press", "")
		app.act("settings-nav-General", "press", "")
		app.act("settings-agent-browser", "press", "")
		app.act("agent-browser-pinchtab", "press", "")
		app.waitChecked("agent-browser-pinchtab", true)
		app.act("dialog-close", "press", "")
		app.act("back-to-conversations", "press", "")
	}
	app.act("input", "focus", "")
	app.act("input", "setValue", "Validate the local development form on the test page.")
	app.act("send", "press", "")
	waitFor := func(n int) {
		t.Helper()
		select {
		case err := <-done:
			t.Fatalf("at request %d: %v", turn.Load(), err)
		default:
		}
		app.awaitWithin(40*time.Second, fmt.Sprintf("browser action %d", n), func() error {
			select {
			case err := <-done:
				t.Fatalf("at request %d: %v", turn.Load(), err)
			default:
			}
			if turn.Load() < int32(n) {
				return fmt.Errorf("only %d requests", turn.Load())
			}
			return nil
		})
	}
	finish := func() {
		t.Helper()
		allowResume()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("after %d requests", turn.Load())
		}
	}
	if engine == browser.Isolated {
		waitFor(len(steps))
		tree, err := app.client.tree()
		if err != nil {
			t.Fatal(err)
		}
		for _, node := range tree.Nodes {
			var key string
			if json.Unmarshal(node.Key, &key) == nil && (strings.HasPrefix(key, "browser-takeover:") ||
				strings.HasPrefix(key, "browser-preview:") || strings.HasPrefix(key, "browser-page:")) {
				t.Fatalf("isolated page appeared in the embedded browser: %q", key)
			}
		}
		app.capture("agent-isolated")
		finish()
		return
	}
	waitFor(len(steps) - 1)
	key := app.awaitKeyPrefix("browser-takeover:")
	app.capture("agent-webview")
	app.act("titlebar-right-pane", "press", "")
	show := strings.Replace(key, "takeover", "show-page", 1)
	app.waitKey(show)
	grip := strings.Replace(key, "takeover", "preview-grip", 1)
	bounds := app.waitKey(grip).Bounds
	x, y := bounds.X+bounds.Width/2, bounds.Y+bounds.Height/2
	pointer := func(kind string, x, y float64) {
		t.Helper()
		e := map[string]any{"type": kind, "x": x, "y": y}
		if err := app.client.call("input", map[string]any{"events": []map[string]any{e}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	pointer("pointerMove", x, y)
	pointer("pointerDown", x, y)
	pointer("pointerMove", x-150, y+107)
	pointer("pointerUp", x-150, y+107)
	app.await("browser preview moved", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		now, err := tree.findKey(grip)
		if err != nil {
			return err
		}
		if now.Bounds.X > bounds.X-140 || now.Bounds.Y < bounds.Y+100 {
			return fmt.Errorf("preview drag: from %+v to %+v", bounds, now.Bounds)
		}
		return nil
	})
	app.capture("agent-miniature")
	page := app.waitKey(strings.Replace(key, "takeover", "preview-page", 1)).Bounds
	for _, kind := range []string{"pointerMove", "pointerDown", "pointerUp"} {
		pointer(kind, page.X+page.Width/2, page.Y+page.Height/2)
	}
	app.waitKey(key)
	app.act(key, "press", "")
	release := strings.Replace(key, "takeover", "release", 1)
	app.waitKey(release)
	app.act("titlebar-right-pane", "press", "")
	app.waitChecked("titlebar-right-pane", false)
	app.await("manual control toolbar hidden", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		if _, err := tree.findKey(release); err == nil {
			return fmt.Errorf("control toolbar still visible")
		}
		return nil
	})
	app.capture("manual-takeover")
	tree, err := app.client.tree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tree.findKey(show); err == nil {
		t.Fatal("the Agent preview exposed the page during manual control")
	}
	app.act("titlebar-right-pane", "press", "")
	app.waitKey(release)
	allowPause()
	waitFor(len(steps))
	app.act(release, "press", "")
	app.waitKey(key)
	finish()
	app.await("the Agent's browser closed", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		if _, err := tree.findKey(key); err == nil {
			return fmt.Errorf("automation tab still visible")
		}
		return nil
	})
}
