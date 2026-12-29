//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
)

func publishWeeklyChart(t *testing.T, data string, compact bool) (string, contracts.Attachment, *atomic.Int32) {
	t.Helper()
	const title = "每周使用量"
	const source = `<!doctype html><html lang="zh"><body>
<style>
main{padding:16px;border-radius:var(--radius);background:var(--card);height:208px}
h2{margin:0 0 8px;font-size:20px} button{border:1px solid var(--muted);background:transparent;border-radius:8px;padding:4px 12px;color:inherit}
header{display:flex;align-items:center;justify-content:space-between}
section{display:flex;align-items:end;gap:12px;height:130px}
b{flex:1;text-align:center;font-weight:500}
i{display:block;background:var(--chart-1);border-radius:4px 4px 0 0;margin:4px auto}
</style>
<main><header><h2>本周 · 访问次数</h2><button>查看上周</button></header><section></section></main>
<script>
const week=[36,55,28,67,42,58,76], last=[24,60,49,28,46,81,33];
let previous=false;
function render(){
 document.querySelector("section").innerHTML=(previous?last:week).map((v,i)=>'<b>'+v+'<i style="height:'+v+'px"></i>周'+'一二三四五六日'[i]+'</b>').join("");
 document.querySelector("h2").textContent=(previous?"上周":"本周")+" · 访问次数";
 document.querySelector("button").textContent=previous?"查看本周":"查看上周";
}
document.querySelector("button").onclick=()=>{previous=!previous;render()};
render()
</script></body></html>`
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if calls.Add(1) == 1 {
			if !strings.Contains(string(body), "html_render") {
				t.Error("html_render was not advertised")
			}
			args, _ := json.Marshal(map[string]any{"title": title, "html": source, "height": 180})
			wire, _ := json.Marshal(string(args))
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"visual-1","function":{"name":"html_render","arguments":%s}}]},"finish_reason":"tool_calls"}]}`+"\n\n", wire)
		} else {
			if !strings.Contains(string(body), "Published inline") {
				t.Error("no publish receipt")
			}
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"周日访问次数最多。"},"finish_reason":"stop"}]}`+"\n\n")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	core := openProfile(t, data)
	configureChat(t, core, server.URL)
	settings := executionSettings(t, core)
	settings.General.CompactMode = compact
	execute(t, core, contracts.UpdateSettings{Settings: &settings})
	execute(t, core, contracts.CreateSession{Name: "每周访问趋势"})
	id := snapshot(t, core).Sessions[0].ID
	sendTurn(t, core, id, "local/assistant", "用可切换的柱状图展示本周和上周访问次数")
	var ref contracts.Attachment
	for _, message := range snapshot(t, core, id).Messages[id] {
		for _, b := range message.Blocks {
			if b.Tool != nil && b.Tool.Name == "html_render" {
				if b.Attachment == nil || b.Tool.Args != "" || b.Tool.IsError {
					t.Fatalf("bad visual: %+v", b.Tool)
				}
				ref = *b.Attachment
			}
		}
	}
	file, err := core.ReadResource(t.Context(), ref.AssetRef)
	if err != nil || string(file) != source {
		t.Fatalf("read visual: %v", err)
	}
	closeProfile(t, core)
	return id, ref, &calls
}

func TestDesktopHTMLRender(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			data := filepath.Join(artifacts, "data")
			id, ref, calls := publishWeeklyChart(t, data, appearance == "dark")
			width := "1320"
			if appearance == "dark" {
				width = "900"
			}
			app := startApp(t, binary, artifacts, "restored", data, "--local", "--appearance", appearance, "--width", width, "--height", "820")
			app.act("back-to-conversations", "press", "")
			app.act("sidebar-session:"+id, "press", "")
			key := "html-render:" + ref.ID
			app.waitKey(key + ":reload")
			if os.Getenv("GCODE_E2E_HEADLESS") != "1" {
				app.await("published page reports its CSS height", func() error {
					tree, err := app.client.tree()
					if err != nil {
						return err
					}
					node, err := tree.findKey(key + ":page")
					if err != nil {
						return err
					}
					if node.Bounds.Height < 239 || node.Bounds.Height > 241 {
						return fmt.Errorf("visual height %.1f", node.Bounds.Height)
					}
					return nil
				})
				app.captureAfterIdle("inline")
				app.act(key+":expand", "press", "")
				app.waitKey(key + ":close")
				app.captureAfterIdle("expanded")
				app.act(key+":close", "press", "")
				app.waitKey(key + ":page")
				app.act(key+":reload", "press", "")
				app.waitKey(key + ":page")
			}
			app.waitKey(key + ":expand")
			app.captureAfterIdle("reopened")
			app.stop()
			if calls.Load() != 2 {
				t.Fatalf("model calls after reopening page: %d", calls.Load())
			}
			reopened := openProfile(t, data)
			execute(t, reopened, contracts.DeleteSession{ID: id})
			closeProfile(t, reopened)
			if _, err := os.Stat(filepath.Join(data, "uploads", ref.ID)); !os.IsNotExist(err) {
				t.Fatal("HTML survived deletion of its only session")
			}
		})
	}
}
