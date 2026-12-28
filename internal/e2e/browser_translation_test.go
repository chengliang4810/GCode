//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestDesktopBrowserTranslation(t *testing.T) {
	requireNativeDesktop(t)
	binary, artifacts := testPaths(t)
	data := browserTestDirectory(t)
	t.Setenv("WEBVIEW2_USER_DATA_FOLDER", "")
	t.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "")
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><title>Ready</title><meta charset="utf-8">
		<main>Private page text</main><p id="phrase">示例<a href="#article">链接</a></p>
		<script>
		const p = document.getElementById('phrase'), link = p.querySelector('a')
		function pick() {
			const range = document.createRange()
			range.selectNodeContents(p)
			const s = window.getSelection()
			s.removeAllRanges()
			s.addRange(range)
		}
		pick()
		new MutationObserver(() => {
			if (p.querySelector('a') !== link || p.querySelector('em')) document.title = 'Markup changed'
			else if (p.textContent === '<em>Sample link</em>') document.title = 'Translated'
			else if (p.textContent === '示例链接' && link.textContent === '链接') {
				document.title = 'Restored'
				pick()
			}
		}).observe(p, { childList:true, subtree:true, characterData:true })
		</script>`)
	}))
	defer site.Close()

	var requests atomic.Int32
	cancelled := make(chan struct{})
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		var req struct {
			Messages []struct{ Role, Content string }
			Tools    []json.RawMessage
		}
		if err != nil || json.Unmarshal(raw, &req) != nil || len(req.Messages) != 2 ||
			req.Messages[1].Role != "user" || req.Messages[1].Content != "示例链接" ||
			len(req.Tools) != 0 || strings.Contains(string(raw), "Private page text") || strings.Contains(string(raw), site.URL) {
			t.Errorf("translation sent more than the selected text: %s", raw)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if requests.Add(1) == 1 {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"<em>Sample link</em>"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
			return
		}
		select {
		case <-r.Context().Done():
			close(cancelled)
		case <-time.After(12 * time.Second):
			t.Error("cancelling the selection did not stop the model request")
		}
	}))
	defer provider.Close()
	core := openProfile(t, data)
	config := model.Provider{ID: "translate", Name: "Translate", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "text"}}}
	execute(t, core, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: config}})
	execute(t, core, contracts.CreateSession{Name: "Read page"})
	session := snapshot(t, core).Sessions[0].ID
	modelID := "translate/text"
	execute(t, core, contracts.UpdateSession{ID: session, ModelID: &modelID})
	closeProfile(t, core)
	app := startApp(t, binary, artifacts, "translate", data, "--local", "--width", "1280", "--height", "820")
	defer app.stop()
	app.act("back-to-conversations", "press", "")
	app.act("sidebar-session:"+session, "press", "")
	app.waitKey("titlebar-session-info")
	app.act("titlebar-right-pane", "press", "")
	app.act("browser", "press", "")
	id := strings.TrimPrefix(app.awaitKeyPrefix("browser-address:"), "browser-address:")
	app.act("browser-address:"+id, "setValue", site.URL+"/")
	app.act("browser-go:"+id, "press", "")
	title := func(want string) {
		t.Helper()
		app.awaitWithin(15*time.Second, want, func() error {
			tab := app.waitKey("browser:" + id)
			if tab.Label != want {
				return fmt.Errorf("page title is %q, want %q", tab.Label, want)
			}
			return nil
		})
	}
	title("Ready")
	translate := func() {
		t.Helper()
		app.waitKey("browser-reload:" + id)
		app.act("browser-more:"+id, "press", "")
		app.act("browser-translate-selection:"+id, "press", "")
	}
	translate()
	title("Translated")
	app.waitKey("browser-original:" + id)
	app.capture("translated")
	app.act("browser-original:"+id, "press", "")
	title("Restored")
	translate()
	app.await("second translation request", func() error {
		if requests.Load() != 2 {
			return fmt.Errorf("requests=%d", requests.Load())
		}
		return nil
	})
	app.act("browser-translation-cancel:"+id, "press", "")
	select {
	case <-cancelled:
	case <-time.After(6 * time.Second):
		t.Fatal("model request still running")
	}
	title("Restored")
}
