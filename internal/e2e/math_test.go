//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"

	"gcode/internal/contracts"
)

func TestDesktopLocalMathRendering(t *testing.T) {
	const (
		inline      = `$e^{i\pi}+1=0$`
		sum         = `\(\sum_{k=1}^n k=\frac{n(n+1)}{2}\)`
		integral    = `\int_0^1 x^2\,dx=\frac13`
		product     = `\begin{bmatrix}a&b\\c&d\end{bmatrix}\begin{bmatrix}x\\y\end{bmatrix}=\begin{bmatrix}ax+by\\cx+dy\end{bmatrix}`
		derivative  = `\frac{d}{dx}\sin x=\cos x`
		determinant = `\begin{vmatrix}a&b\\c&d\end{vmatrix}
=
ad-bc`
		piecewise = `f(x)=\begin{cases}x^2,&x\ge 0\\-x,&x<0\end{cases}`
		prefix    = "欧拉恒等式 **" + inline + "**，求和 " + sum + "。\n\n$$" + integral + "$$\n\n\\[\n"
		suffix    = "\n\\]\n\n$$\n" + derivative + "\n$$\n\n" + determinant + "\n\n$$\n" + piecewise + "\n$$"
	)
	continueStream := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		write := func(chunk string) {
			data, _ := json.Marshal(chunk)
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", data)
			w.(http.Flusher).Flush()
		}
		write(prefix + product[:17])
		select {
		case <-continueStream:
		case <-r.Context().Done():
			return
		case <-t.Context().Done():
			return
		}
		write(product[17:])
		write(suffix)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	binary, artifacts := testPaths(t)
	data := filepath.Join(artifacts, "data")
	core := openProfile(t, data)
	configureChat(t, core, server.URL)
	execute(t, core, contracts.CreateSession{Name: "数学公式示例"})
	id := snapshot(t, core).Sessions[0].ID
	modelID := "local/assistant"
	execute(t, core, contracts.UpdateSession{ID: id, ModelID: &modelID})
	closeProfile(t, core)

	open := func(appearance, width string) *nativeApp {
		t.Helper()
		app := startApp(t, binary, artifacts, appearance, data, "--local", "--appearance", appearance, "--language", "en", "--width", width, "--height", "850")
		app.act("back-to-conversations", "press", "")
		app.act("sidebar-session:"+id, "press", "")
		app.waitKey("titlebar-session-info")
		return app
	}
	check := func(app *nativeApp, sources ...string) {
		t.Helper()
		app.await("render math in transcript", func() error {
			tree, err := app.client.tree()
			if err != nil {
				return err
			}
			for _, source := range sources {
				if !slices.ContainsFunc(tree.Nodes, func(node accessNode) bool {
					return node.Role == "image" && node.Label == source && node.Bounds.Width > 0 && node.Bounds.Height > 0
				}) {
					return fmt.Errorf("missing formula image for %q", source)
				}
			}
			return nil
		})
	}
	app := open("light", "1280")
	submitInput(t, app, "输出几段不一样的数学公式我来看看", "Send message")
	check(app, inline, sum, integral)
	app.capture("math-streaming")
	continueStream <- struct{}{}
	check(app, inline, sum, integral, product, derivative, determinant, piecewise)
	app.await("persist original math Markdown", func() error {
		committed, err := readCommittedSnapshot(data)
		if err != nil {
			return err
		}
		messages := committed.Messages[id]
		if len(messages) == 0 || contracts.MessageText(messages[len(messages)-1]) != prefix+product+suffix {
			return fmt.Errorf("incomplete math reply in storage")
		}
		return nil
	})
	app.captureAfterIdle("math-rendered")
	app.stop()

	resumed := open("dark", "920")
	check(resumed, inline, sum, integral, product, derivative, determinant, piecewise)
	resumed.captureAfterIdle("math-restored")
}
