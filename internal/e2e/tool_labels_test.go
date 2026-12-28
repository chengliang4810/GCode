//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/model"
	"gcode/internal/storage"
)

// Execute real local tools, persist their projections, then reopen that history
// in a private native window. The web search is blocked by a local PreToolUse hook.
func TestDesktopLocalSemanticToolLabels(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			data, workspace := filepath.Join(artifacts, "data"), filepath.Join(artifacts, "workspace")
			skillPath := filepath.Join(workspace, ".agents", "skills", "review", "SKILL.md")
			if err := os.MkdirAll(filepath.Dir(skillPath), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(skillPath, []byte("---\nname: review\ndescription: Local review fixture\n---\nReview the local controls."), 0600); err != nil {
				t.Fatal(err)
			}
			var requests, searches atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/page":
					fmt.Fprint(w, "<h1>Local documentation</h1><p>Page fixture output.</p>")
					return
				case "/offline":
					searches.Add(1)
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprint(w, `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"Offline test"}}`)
					return
				case "/mcp":
					if r.Method == http.MethodDelete {
						w.WriteHeader(http.StatusNoContent)
						return
					}
					var request struct {
						ID     any    `json:"id"`
						Method string `json:"method"`
					}
					_ = json.NewDecoder(r.Body).Decode(&request)
					var result any
					switch request.Method {
					case "server/discover":
						w.Header().Set("Content-Type", "application/json")
						_ = json.NewEncoder(w).Encode(map[string]any{
							"jsonrpc": "2.0", "id": request.ID,
							"error": map[string]any{"code": -32601, "message": "Method not found"},
						})
						return
					case "initialize":
						result = map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{}}
					case "notifications/initialized":
						w.WriteHeader(http.StatusAccepted)
						return
					case "tools/list":
						result = map[string]any{"tools": []any{map[string]any{
							"name": "read_text", "title": "读取文本", "inputSchema": map[string]any{"type": "object"},
						}}}
					case "tools/call":
						result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "MCP fixture output."}}}
					default:
						t.Errorf("unexpected MCP method %s", request.Method)
					}
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result})
					return
				}
				var body struct {
					Messages []struct {
						Role    string `json:"role"`
						Content any    `json:"content"`
					} `json:"messages"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				taskID := ""
				for _, message := range body.Messages {
					if text, ok := message.Content.(string); ok && strings.HasPrefix(text, "Running in background: ") {
						taskID, _, _ = strings.Cut(strings.TrimSpace(strings.TrimPrefix(text, "Running in background: ")), ".")
					}
				}
				base := "http://" + r.Host
				calls := []model.Call{
					{ID: "background", Name: "shell", Arguments: `{"command":"sleep 30","description":"后台校验","run_in_background":true}`},
					{ID: "status", Name: "task_status", Arguments: fmt.Sprintf(`{"task_id":%q}`, taskID)},
					{ID: "output", Name: "bash_output", Arguments: fmt.Sprintf(`{"task_id":%q,"block":false}`, taskID)},
					{ID: "stop", Name: "kill_shell", Arguments: fmt.Sprintf(`{"task_id":%q}`, taskID)},
					{ID: "goal", Name: "get_goal", Arguments: `{}`},

					{ID: "page", Name: "web_fetch", Arguments: fmt.Sprintf(`{"url":%q}`, base+"/page")},
					{ID: "skill", Name: "skill", Arguments: `{"skill":"review"}`},
					{ID: "read", Name: "read", Arguments: fmt.Sprintf(`{"path":%q}`, skillPath)},
					{ID: "find-file", Name: "glob", Arguments: `{"path":".agents/skills/review","pattern":"*.md"}`},
					{ID: "find-text", Name: "grep", Arguments: `{"path":".agents/skills/review","pattern":"local controls","output_mode":"content"}`},
					{ID: "search", Name: "web_search", Arguments: `{"query":"local documentation"}`},
					{ID: "mcp", Name: "mcp__files__read_text", Arguments: `{}`},
					{ID: "agent", Name: "subagent", Arguments: `{"agent":"missing-agent","task":"调查界面"}`},
				}
				index := int(requests.Add(1)) - 1
				delta := map[string]any{"content": "工具展示校验完成"}
				finish := "stop"
				if index < len(calls) {
					call := calls[index]
					delta = map[string]any{"tool_calls": []any{map[string]any{
						"index": 0, "id": call.ID, "function": map[string]any{"name": call.Name, "arguments": call.Arguments},
					}}}
					finish = "tool_calls"
				}
				w.Header().Set("Content-Type", "text/event-stream")
				wire, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": delta, "finish_reason": finish}}})
				fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", wire)
			}))
			defer server.Close()
			store, err := storage.Open(storage.Options{Directory: data})
			if err != nil {
				t.Fatal(err)
			}
			core, err := openExecutionCore(t, host.Options{Storage: store})
			if err != nil {
				t.Fatal(err)
			}
			defer core.Close()
			snapshot, err := core.Snapshot(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			settings := snapshot.Settings
			settings.General.CompactMode = false
			settings.Appearance.ReduceMotion = true
			settings.Hooks = []contracts.HookRule{{ID: "offline", Type: "http", Enabled: true, Event: contracts.HookPreToolUse, Matcher: "web_search", URL: server.URL + "/offline", OnFailure: "block"}}
			provider := model.Provider{ID: "labels", Name: "Local fixture", Protocol: model.Chat, BaseURL: server.URL, Models: []model.Model{{ID: "test"}}}
			for _, command := range []contracts.Operation{
				contracts.UpdateSettings{Settings: &settings},
				contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}},
				contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: workspace, Name: "Tool labels"}},
				contracts.EditResource{Action: contracts.SaveMCP, Resource: &contracts.ResourceInput{MCP: &contracts.MCPServerInput{
					ID: "files", Name: "files", Exposure: "direct", Transport: "http", URL: server.URL + "/mcp", Enabled: true,
				}}},
			} {
				if err := command.Apply(t.Context(), core); err != nil {
					t.Fatal(err)
				}
			}
			snapshot, _ = core.Snapshot(t.Context())
			if err := core.SendMessage(t.Context(), contracts.SendMessage{
				RequestID: "tool-label-seed", ProjectID: snapshot.Projects[0].ID, ModelID: "labels/test", Text: "核对工具名称",
			}); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(60 * time.Second)
			for {
				snapshot, err = core.Snapshot(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if len(snapshot.Sessions) == 1 && snapshot.Sessions[0].Status == contracts.Idle && snapshot.Sessions[0].LastOutcome == "completed" {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("real semantic tool fixture did not finish")
				}
				time.Sleep(20 * time.Millisecond)
			}
			sid := snapshot.Sessions[0].ID
			snapshot, _ = core.Snapshot(t.Context(), sid)
			groupID := ""
			tools := map[string]*contracts.ToolCall{}
			for _, message := range snapshot.Messages[sid] {
				for _, block := range message.Blocks {
					if block.Tool != nil {
						tools[block.Tool.Name] = block.Tool
						if groupID == "" {
							groupID = message.ID + ":activity:" + block.ID
						}
					}
				}
			}
			if requests.Load() != 14 || len(tools) != 13 || tools["mcp__files__read_text"] == nil || tools["mcp__files__read_text"].Summary != "files: 读取文本" {
				t.Fatalf("real tool projections were not retained: requests=%d tools=%v", requests.Load(), tools)
			}
			for name, want := range map[string]string{"skill": "Review the local controls.", "glob": "SKILL.md", "grep": "SKILL.md:5:Review the local controls."} {
				if tool := tools[name]; tool == nil || !strings.Contains(tool.Output, want) {
					t.Fatalf("%s result missing: %+v", name, tool)
				}
			}
			for name, tool := range tools {
				if name == "web_search" {
					if searches.Load() != 1 || !tool.IsError || tool.Kind != contracts.ToolWebSearch {
						t.Fatalf("expected blocked web search: %+v", tool)
					}
					continue
				}
				if name != "subagent" && (tool.IsError || tool.Status != "completed") {
					t.Fatalf("real tool %s did not complete: %+v", name, tool)
				}
			}
			if agent := tools["subagent"]; agent == nil || !agent.IsError || agent.Kind != contracts.ToolAgent || agent.Summary != "missing-agent" || agent.Command != "调查界面" {
				t.Fatal("invalid subagent did not retain the semantic failure record")
			}
			if err := core.Close(); err != nil {
				t.Fatal(err)
			}
			app := startApp(t, binary, artifacts, "labels", data, "--local", "--appearance", appearance,
				"--language", "zh-CN", "--width", "900", "--height", "880")
			app.act("back-to-conversations", "press", "")
			app.act("sidebar-session:"+sid, "press", "")
			app.act("activity-toggle:"+groupID, "press", "")
			app.await("semantic tool names and summaries reach native history", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				// 读取目标在无目标时只报动作词：编号和空摘要都不进这一行。
				for _, text := range []string{"查看任务状态: 后台校验", "读取任务输出: 后台校验", "停止任务: 后台校验", "读取目标",
					"读取网页:", "SKILL.md", "查找文件: *.md", "搜索文件: local controls", "搜索网页: local documentation", "调用工具: files: 读取文本", "启动智能体: missing-agent"} {
					if !activityTreeContains(tree, text) {
						return fmt.Errorf("missing native semantic label %q", text)
					}
				}
				return nil
			})
			app.capture("semantic-tool-labels")
			for _, name := range []string{"task_status", "kill_shell", "get_goal", "glob", "grep", "web_search", "mcp__files__read_text", "subagent"} {
				tool := tools[name]
				toggle := "activity-item-toggle:" + groupID + ":" + tool.ID
				app.act(toggle, "press", "")
				app.waitKey("activity-detail-viewport:" + groupID + ":" + tool.ID)
				if name == "task_status" {
					app.await("status detail shows the command state without raw JSON", func() error {
						tree, err := app.client.tree()
						if err != nil {
							return err
						}
						if !activityTreeContains(tree, "任务状态：运行中") || !activityTreeContains(tree, "当前工具：shell") || activityTreeContains(tree, "last_activity_seconds_ago") {
							return fmt.Errorf("incorrect status detail for %s", tool.Summary)
						}
						return nil
					})
				}
				if name == "subagent" {
					app.await("subagent details show the requested task", func() error {
						tree, err := app.client.tree()
						if err != nil {
							return err
						}
						if !activityTreeContains(tree, tool.Command) {
							return fmt.Errorf("missing subagent task %q", tool.Command)
						}
						return nil
					})
				}
				app.capture("detail-" + name)
				app.act(toggle, "press", "")
			}
		})
	}
}
