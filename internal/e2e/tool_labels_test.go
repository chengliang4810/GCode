//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/model"
	"gcode/internal/transcript"
)

const (
	outputTask = "核对工具分组"
	stopTask   = "检查后台通知"
	taskResult = "工具分组核对完成"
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
			ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
			defer cancel()
			var requests, searches, commands, reviews, workers atomic.Int32
			shellStarted, releaseShell := make(chan struct{}), make(chan struct{})
			workerStarted, tasksDone := make(chan struct{}), make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				wait := func(ready <-chan struct{}) bool {
					select {
					case <-ready:
						return true
					case <-r.Context().Done():
					case <-ctx.Done():
					}
					return false
				}
				switch r.URL.Path {
				case "/check":
					if commands.Add(1) == 1 {
						close(shellStarted)
					}
					if wait(releaseShell) {
						fmt.Fprintln(w, "background-check-ok")
					}
					return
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
						Role       string `json:"role"`
						Content    string `json:"content"`
						ToolCallID string `json:"tool_call_id"`
					} `json:"messages"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode chat request: %v", err)
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				send := func(delta map[string]any, finish string) {
					w.Header().Set("Content-Type", "text/event-stream")
					wire, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": delta, "finish_reason": finish}}})
					fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", wire)
				}
				results := make(map[string]string)
				var notifications []string
				for _, message := range body.Messages {
					switch message.Role {
					case "tool":
						results[message.ToolCallID] = message.Content
					case "user":
						switch message.Content {
						case outputTask:
							reviews.Add(1)
							send(map[string]any{"content": taskResult}, "stop")
							return
						case stopTask:
							if workers.Add(1) == 1 {
								close(workerStarted)
							}
							select {
							case <-r.Context().Done():
							case <-ctx.Done():
							}
							return
						default:
							notifications = append(notifications, message.Content)
						}
					}
				}
				taskID, _, _ := strings.Cut(strings.TrimPrefix(results["background"], "Running in background: "), ".")
				childID := func(callID string) string {
					id, _, _ := strings.Cut(strings.TrimPrefix(results[callID], "Background subagent started. child_session_id: "), "\n")
					return id
				}
				base := "http://" + r.Host
				calls := []model.Call{
					{ID: "background", Name: "shell", Arguments: fmt.Sprintf(`{"command":"curl -fsS %s/check","description":"后台校验","run_in_background":true}`, base)},
					{ID: "status", Name: "task_status", Arguments: fmt.Sprintf(`{"task_id":%q}`, taskID)},
					{ID: "review", Name: "subagent", Arguments: fmt.Sprintf(`{"agent":"Explore","task":%q,"run_in_background":true}`, outputTask)},
					{ID: "output", Name: "task_output", Arguments: fmt.Sprintf(`{"task_id":%q,"block":true}`, childID("review"))},
					{ID: "worker", Name: "subagent", Arguments: fmt.Sprintf(`{"agent":"Explore","task":%q,"run_in_background":true}`, stopTask)},
					{ID: "stop", Name: "task_stop", Arguments: fmt.Sprintf(`{"task_id":%q}`, childID("worker"))},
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
				if index >= len(calls) {
					history := strings.Join(notifications, "\n")
					if strings.Count(history, "background-check-ok") != 1 || !strings.Contains(history, "Background command "+taskID+" completed") ||
						!strings.Contains(history, "child_session_id: "+childID("worker")+"\nstatus: interrupted") {
						t.Errorf("missing or duplicate background results: %q", history)
					}
					send(map[string]any{"content": "工具展示校验完成"}, "stop")
					return
				}
				call := calls[index]
				switch call.ID {
				case "status":
					if !wait(shellStarted) {
						return
					}
				case "review":
					close(releaseShell)
				case "stop":
					if !wait(workerStarted) {
						return
					}
				case "goal":
					if !wait(tasksDone) {
						return
					}
				}
				send(map[string]any{"tool_calls": []any{map[string]any{
					"index": 0, "id": call.ID, "function": map[string]any{"name": call.Name, "arguments": call.Arguments},
				}}}, "tool_calls")
			}))
			t.Cleanup(server.Close)
			core := openProfile(t, data)
			settings := executionSettings(t, core)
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
				execute(t, core, command)
			}
			if err := core.SendMessage(ctx, contracts.SendMessage{
				RequestID: "tool-label-seed", ProjectID: snapshot(t, core).Projects[0].ID, ModelID: "labels/test", Text: "核对工具名称",
			}); err != nil {
				t.Fatal(err)
			}
			sid, shell := awaitSemanticTools(ctx, t, core, tasksDone)
			closeProfile(t, core)
			state, err := readCommittedSnapshot(data)
			if err != nil {
				t.Fatal(err)
			}
			if requests.Load() != 16 || reviews.Load() != 1 || workers.Load() != 1 || commands.Load() != 1 || searches.Load() != 1 {
				t.Fatalf("requests: parent=%d review=%d worker=%d command=%d search=%d", requests.Load(), reviews.Load(), workers.Load(), commands.Load(), searches.Load())
			}
			items, groups := semanticToolHistory(t, state, sid, shell)
			t.Logf("parent requests=%d child requests=%d commands=%d blocked searches=%d tools=%d groups=%d sessions=%d queued=%d",
				requests.Load(), reviews.Load()+workers.Load(), commands.Load(), searches.Load(), len(items), len(groups), len(state.Sessions), len(state.Queue))
			app := startApp(t, binary, artifacts, "labels", data, "--local", "--appearance", appearance,
				"--language", "zh-CN", "--width", "900", "--height", "880")
			app.act("back-to-conversations", "press", "")
			app.act("sidebar-session:"+sid, "press", "")
			for _, group := range groups {
				key := "activity-toggle:" + group.ID
				if !slices.Contains(app.waitKey(key).States, "expanded") {
					app.act(key, "press", "")
				}
				for _, block := range group.Activity {
					if block.Tool != nil {
						checkSemanticDetail(app, key, items[block.Tool.Name])
					}
				}
			}
			app.await("semantic tool names and summaries reach native history", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				for name, want := range map[string]string{
					"shell": "后台校验", "task_status": "查看任务状态: 后台校验",
					"task_output": "读取任务输出: " + outputTask, "task_stop": "停止任务: " + stopTask,
					"get_goal": "读取目标", "web_fetch": "读取网页: " + server.URL + "/page",
					"skill": "工具: skill", "glob": "查找文件: *.md", "grep": "搜索文件: local controls", "web_search": "搜索网页: local documentation",
					"mcp__files__read_text": "调用工具: files: 读取文本", "subagent": "启动智能体: missing-agent",
				} {
					node, err := tree.findKey("activity-item-toggle:" + items[name].id)
					if err != nil {
						return err
					}
					if node.Label != want {
						return fmt.Errorf("%s label = %q, want %q", name, node.Label, want)
					}
				}
				file, err := tree.findKey("activity-file:" + items["read"].id)
				if err != nil {
					return err
				}
				if file.Label != "打开文件："+skillPath {
					return fmt.Errorf("read label = %q, want SKILL.md in the review skill", file.Label)
				}
				for name, status := range map[string]string{"task_output": "已完成", "task_stop": "已停止"} {
					node, err := tree.findKey("transcript-agent:" + items[name].tool.TaskID)
					if err != nil {
						return err
					}
					if want := "打开智能体：Explore (" + status + ")"; node.Label != want {
						return fmt.Errorf("%s agent label = %q, want %q", name, node.Label, want)
					}
				}
				return nil
			})
			app.capture("semantic-tool-labels")
		})
	}
}

func checkSemanticDetail(app *nativeApp, groupKey string, item semanticToolItem) {
	app.t.Helper()
	name := item.tool.Name
	var details []string
	switch name {
	case "task_status":
		details = []string{"任务状态：运行中", "当前工具：shell"}
	case "task_output":
		details = []string{"任务状态：已完成", taskResult}
	case "task_stop":
		details = []string{"任务状态：已请求停止"}
	case "subagent":
		details = []string{item.tool.Command}
	case "get_goal", "glob", "grep", "web_search", "mcp__files__read_text":
	default:
		return
	}
	toggle := "activity-item-toggle:" + item.id
	app.act(toggle, "press", "")
	app.await(name+" readable detail", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		view, err := tree.findKey("activity-detail-viewport:" + item.id)
		if err != nil {
			return err
		}
		for _, text := range details {
			if !activityTreeContains(tree, text) {
				return fmt.Errorf("missing %s detail %q", name, text)
			}
		}
		if item.tool.TaskID != "" {
			header, err := tree.findKey(groupKey)
			if err != nil {
				return err
			}
			if view.Bounds.Y < header.Bounds.Y+header.Bounds.Height {
				return fmt.Errorf("%s detail starts at %.1f behind group header ending at %.1f", name, view.Bounds.Y, header.Bounds.Y+header.Bounds.Height)
			}
			if activityTreeContains(tree, item.tool.TaskID) || activityTreeContains(tree, "last_activity_seconds_ago") {
				return fmt.Errorf("%s exposes raw task data", name)
			}
		}
		return nil
	})
	app.capture("detail-" + name)
	app.act(toggle, "press", "")
}

func awaitSemanticTools(ctx context.Context, t *testing.T, core *host.Host, tasksDone chan<- struct{}) (string, contracts.BackgroundTask) {
	t.Helper()
	sessions := snapshot(t, core).Sessions
	parent := slices.IndexFunc(sessions, func(s contracts.Session) bool { return s.ParentSessionID == "" })
	if parent < 0 {
		t.Fatal("missing parent conversation")
	}
	sid := sessions[parent].ID
	events, err := core.Subscribe(ctx, sid)
	if err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case event, ok := <-events:
			if !ok {
				t.Fatalf("semantic tool subscription closed: %v", ctx.Err())
			}
			switch event.Kind {
			case contracts.EventSnapshot, contracts.EventTaskChanged, contracts.EventSubagentFinished, contracts.EventRunFinished, contracts.EventRunFailed:
			default:
				continue
			}
		}
		state := snapshot(t, core, sid)
		session := state.Sessions[state.SessionIndex(sid)]
		// 两个子代理均已结束且命令已退出后，再让主会话处理余下工具和后台通知。
		if tasksDone != nil && len(state.Sessions) == 3 && session.RunningSubagents == 0 &&
			len(state.BackgroundTasks) == 1 && state.BackgroundTasks[0].Status != "running" {
			close(tasksDone)
			tasksDone = nil
		}
		if session.Status == contracts.Working {
			continue
		}
		if tasksDone != nil || session.Status != contracts.Idle || session.LastOutcome != "completed" || len(state.Queue) != 0 {
			t.Fatalf("parent %s/%s: sessions=%d running children=%d tasks=%+v queued=%d",
				session.Status, session.LastOutcome, len(state.Sessions), session.RunningSubagents, state.BackgroundTasks, len(state.Queue))
		}
		if len(state.BackgroundTasks) != 1 || state.BackgroundTasks[0].Status != "completed" || state.BackgroundTasks[0].ExitCode != 0 {
			t.Fatalf("background command did not complete: %+v", state.BackgroundTasks)
		}
		return sid, state.BackgroundTasks[0]
	}
}

type semanticToolItem struct {
	id   string
	tool *contracts.ToolCall
}

func semanticToolHistory(t *testing.T, state contracts.Snapshot, sid string, shell contracts.BackgroundTask) (map[string]semanticToolItem, []transcript.LayoutRow) {
	t.Helper()
	items := make(map[string]semanticToolItem)
	var groups []transcript.LayoutRow
	agents := make(map[string]*contracts.Subagent)
	users := 0
	for _, message := range transcript.Entries(state.Messages[sid]) {
		if message.Role == "user" {
			users++
		}
		for _, row := range transcript.LayoutRows(message, state.Settings.General.CompactMode) {
			if row.Block != nil && row.Block.Subagent != nil {
				agent := row.Block.Subagent
				agents[agent.SessionID] = agent
			}
			if len(row.Activity) > 0 {
				groups = append(groups, row)
			}
			for _, block := range row.Activity {
				if tool := block.Tool; tool != nil {
					if _, duplicate := items[tool.Name]; duplicate {
						t.Fatalf("unexpected duplicate tool %s", tool.Name)
					}
					items[tool.Name] = semanticToolItem{id: row.ID + ":" + block.ID, tool: tool}
				}
			}
		}
	}
	if len(state.Sessions) != 3 || len(state.Queue) != 0 || users != 1 || len(agents) != 2 || len(items) != 13 {
		t.Fatalf("persisted sessions=%d queued=%d users=%d agents=%d tools=%d", len(state.Sessions), len(state.Queue), users, len(agents), len(items))
	}
	for name, item := range items {
		tool := item.tool
		switch name {
		case "web_search":
			if !tool.IsError || tool.Kind != contracts.ToolWebSearch {
				t.Fatalf("expected blocked web search: %+v", tool)
			}
		case "subagent":
			if !tool.IsError || tool.Kind != contracts.ToolAgent || tool.Summary != "missing-agent" || tool.Command != "调查界面" {
				t.Fatalf("invalid subagent lost the semantic failure record: %+v", tool)
			}
		default:
			if tool.IsError || tool.Status != "completed" {
				t.Fatalf("real tool %s did not complete: %+v", name, tool)
			}
		}
	}
	if mcp := items["mcp__files__read_text"].tool; mcp == nil || mcp.Summary != "files: 读取文本" {
		t.Fatalf("missing MCP summary: %+v", mcp)
	}
	for name, want := range map[string]string{"skill": "Review the local controls.", "glob": "SKILL.md", "grep": "SKILL.md:5:Review the local controls."} {
		if tool := items[name].tool; tool == nil || !strings.Contains(tool.Output, want) {
			t.Fatalf("%s result missing: %+v", name, tool)
		}
	}
	status := items["task_status"].tool
	if status == nil || status.Kind != contracts.ToolTaskStatus || status.TaskID != shell.ID || status.TaskActivity == nil ||
		status.TaskActivity.Type != "local_shell" || status.TaskActivity.CurrentTool != "shell" || status.TaskActivity.Status != "running" {
		t.Fatalf("expected running shell status: %+v", status)
	}
	for _, check := range []struct {
		name, task, status, outcome string
		kind                        contracts.ToolKind
	}{
		{"task_output", outputTask, "completed", "completed", contracts.ToolTaskOutput},
		{"task_stop", stopTask, "stopping", "interrupted", contracts.ToolTaskStop},
	} {
		tool := items[check.name].tool
		if tool == nil || tool.Kind != check.kind || tool.TaskStatus != check.status || tool.Summary != check.task {
			t.Fatalf("incorrect %s projection: %+v", check.name, tool)
		}
		child := state.SessionIndex(tool.TaskID)
		agent := agents[tool.TaskID]
		if child < 0 || state.Sessions[child].ParentSessionID != sid || state.Sessions[child].LastOutcome != check.outcome ||
			agent == nil || !agent.Background || agent.Task != check.task || agent.Status != check.outcome {
			t.Fatalf("%s did not target its own %s child: %+v", check.name, check.outcome, agent)
		}
		if check.name == "task_output" && (tool.Output != taskResult || agent.Summary != taskResult) {
			t.Fatalf("missing subagent result: tool=%q agent=%q", tool.Output, agent.Summary)
		}
	}
	return items, groups
}
