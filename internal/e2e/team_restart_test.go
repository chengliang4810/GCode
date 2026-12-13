//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestDesktopLocalTeamManualResume(t *testing.T) {
	binary, artifacts := testPaths(t)
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			var calls atomic.Int32
			held := make(chan struct{})
			release := sync.OnceFunc(func() { close(held) })
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body := readRequestBody(r)
				calls.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				select {
				case <-r.Context().Done():
					return
				case <-held:
				}
				replyToTeamReview(w, body)
			}))
			defer server.Close()
			defer release()
			data := filepath.Join(artifacts, theme, "team-data")
			store, err := storage.Open(storage.Options{Directory: data})
			if err != nil {
				t.Fatal(err)
			}
			core, err := openExecutionFixture(t, engine.Options{Storage: store})
			if err != nil {
				t.Fatal(err)
			}
			defer core.Close()
			execute := func(command contracts.Command) {
				t.Helper()
				if err := core.Execute(t.Context(), command); err != nil {
					t.Fatal(err)
				}
			}
			projectDir := filepath.Join(artifacts, theme, "workspace")
			if err := os.MkdirAll(projectDir, 0700); err != nil {
				t.Fatal(err)
			}
			execute(contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: model.Provider{
				ID: "team-fixture", Name: "Team fixture", Protocol: model.Chat, BaseURL: server.URL,
				Models: []model.Model{{ID: "model"}},
			}}})
			execute(contracts.Command{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: projectDir, Name: "账户中心"}})
			state, err := core.Snapshot(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			projectID := state.Projects[0].ID
			execute(contracts.Command{Kind: "session.create", ProjectID: projectID, Name: "登录回归评审"})
			state, err = core.Snapshot(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			session := "sidebar-session:" + state.Sessions[0].ID
			members := []contracts.TeamMemberDefinition{
				{Name: "后端审查", Role: "核对登录和会话校验逻辑", Prompt: "Complete your assigned review.", Model: "missing-provider/review"},
				{Name: "测试审查", Role: "复核关键用例及回归范围", Prompt: "Complete your assigned review."},
			}
			execute(contracts.Command{Kind: "team.template.save", Team: &contracts.TeamCommand{Scope: "global", Template: &contracts.TeamTemplate{
				ID: "global-review", Name: "通用代码评审组", Description: "从实现和测试两个角度评审代码变更。", Members: members,
			}}})
			execute(contracts.Command{Kind: "team.template.save", ProjectID: projectID, Team: &contracts.TeamCommand{Scope: "project", Template: &contracts.TeamTemplate{
				ID: "login-review", Name: "登录回归组", Description: "核对账户中心的登录状态和回归覆盖。", Members: members,
			}}})
			if err := core.Close(); err != nil {
				t.Fatal(err)
			}
			width := 900
			if theme == "dark" {
				width = 1320
			}
			args := []string{"--local", "--appearance", theme, "--language", "zh-CN", "--width", strconv.Itoa(width), "--height", "960"}
			app := startApp(t, binary, artifacts, theme+"-before", data, args...)
			app.act("back-to-conversations", "press", "")
			app.act("sidebar-teams", "press", "")
			app.waitKey("team-edit:global-review")
			app.await("team catalog shows global teams only", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				if _, err := tree.findKey("team-template-card:login-review"); err == nil {
					return fmt.Errorf("project template leaked into the global catalog")
				}
				return nil
			})
			app.capture("global-team-catalog")
			app.act("sidebar-new-conversation", "press", "")
			app.act(session, "press", "")
			if err := app.client.call("idle", map[string]int{"timeout": 2000}, nil); err != nil {
				t.Fatal(err)
			}
			app.act("input", "focus", "")
			app.act("input", "setValue", "/team-cr")
			app.waitKey("prompt-choice:command:team-creator")
			app.capture("team-creator-command")
			app.act("input", "setValue", "@")
			app.act("input", "focus", "")
			app.waitKey("prompt-choice:team:global-review")
			app.waitKey("prompt-choice:team:login-review")
			app.capture("team-picker")
			app.act("prompt-choice:team:login-review", "press", "")
			app.await("team selection inserts the team reference", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				node, err := tree.findKey("input")
				if err != nil {
					return err
				}
				if node.Value != "\ufffc " {
					return fmt.Errorf("team selection did not insert a reference: %q", node.Value)
				}
				return nil
			})
			app.act("input", "focus", "")
			if err := app.client.call("act", map[string]any{"key": "input", "action": "insertText", "text": "检查登录校验和会话过期场景，列出缺少的回归测试。"}, nil); err != nil {
				t.Fatal(err)
			}
			app.act("send", "press", "")
			app.await("the team lead starts executing", func() error {
				if calls.Load() == 0 {
					return fmt.Errorf("team lead has not started")
				}
				return nil
			})
			release()
			app.awaitKeyPrefix("team-card-details:")
			app.stop()
			before := calls.Load()

			restarted := startApp(t, binary, artifacts, theme+"-after", data, args...)
			restarted.act("back-to-conversations", "press", "")
			restarted.act(session, "press", "")
			resume := restarted.awaitKeyPrefix("team-card-resume:")
			if calls.Load() != before {
				t.Fatalf("host restarted the team before the user clicked Continue: %d -> %d calls", before, calls.Load())
			}
			restarted.capture("team-paused-after-restart")
			restarted.act(resume, "press", "")
			restarted.await("the single Continue button restarts the team", func() error {
				if calls.Load() <= before {
					return fmt.Errorf("team did not resume")
				}
				return nil
			})
			restarted.awaitKeyPrefix("team-card-summary:")
			restarted.capture("team-completed-card")
			restarted.act("input", "setValue", "Unsent draft")
			restarted.act(restarted.awaitKeyPrefix("team-card-details:"), "press", "")
			workspace := restarted.awaitKeyPrefix("team-workspace:")
			restarted.awaitKeyPrefix("team-messages-section:")
			restarted.act("team-tab-tasks", "press", "")
			restarted.await("the team pane fits the window and renders task details", func() error {
				tree, err := restarted.client.tree()
				if err != nil {
					return err
				}
				node, err := tree.findKey(workspace)
				if err != nil {
					return err
				}
				if width == 900 && (node.Bounds.Width < 895 || node.Bounds.X > 1) ||
					width > 900 && (node.Bounds.Width < 350 || node.Bounds.X < 500) ||
					node.Bounds.X+node.Bounds.Width > float64(width)+5 {
					return fmt.Errorf("team pane does not fit the %dpx window: X=%.0f, width=%.0f", width, node.Bounds.X, node.Bounds.Width)
				}
				for _, want := range []string{"登录回归组", "补全回归用例", "依赖: 核对登录校验", "missing-provider/review", "Team fixture/model", "指定的模型不可用"} {
					found := false
					for _, node := range tree.Nodes {
						if strings.Contains(node.Label, want) {
							found = true
							break
						}
					}
					if !found {
						return fmt.Errorf("team detail is missing %q", want)
					}
				}
				return nil
			})
			restarted.capture("team-tasks")
			restarted.act("team-tab-members", "press", "")
			restarted.awaitKeyPrefix("team-members-view:")
			restarted.act("team-tab-chat", "press", "")
			restarted.awaitKeyPrefix("team-messages-section:")
			restarted.capture("team-chat")
			restarted.act(restarted.awaitKeyPrefix("workspace-close:team:"), "press", "")
			restarted.await("the draft survives the team workspace", func() error {
				tree, err := restarted.client.tree()
				if err != nil {
					return err
				}
				node, err := tree.findKey("input")
				if err != nil {
					return err
				}
				if node.Value != "Unsent draft" {
					return fmt.Errorf("draft = %q", node.Value)
				}
				return nil
			})
		})
	}
}

func TestDesktopLocalTeamTemplateCards(t *testing.T) {
	binary, artifacts := testPaths(t)
	cases := []struct {
		name, appearance string
		width            int
	}{
		{name: "light-wide", appearance: "light", width: 1320},
		{name: "dark-narrow", appearance: "dark", width: 900},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := filepath.Join(artifacts, tc.name, "team-data")
			store, err := storage.Open(storage.Options{Directory: data})
			if err != nil {
				t.Fatal(err)
			}
			core, err := openExecutionFixture(t, engine.Options{Storage: store})
			if err != nil {
				t.Fatal(err)
			}
			defer core.Close()
			projectDir := filepath.Join(artifacts, tc.name, "workspace")
			if err := os.MkdirAll(projectDir, 0700); err != nil {
				t.Fatal(err)
			}
			execute := func(command contracts.Command) {
				t.Helper()
				if err := core.Execute(t.Context(), command); err != nil {
					t.Fatal(err)
				}
			}
			execute(contracts.Command{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: projectDir, Name: "模板验证项目"}})
			state, err := core.Snapshot(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if len(state.Projects) != 1 {
				t.Fatalf("created projects = %d, want one", len(state.Projects))
			}
			projectID := state.Projects[0].ID
			globalReviewMembers := []contracts.TeamMemberDefinition{
				{Name: "架构审查", Role: "检查数据流和边界", Prompt: "Complete your assigned review."},
				{Name: "测试审查", Role: "验证回归覆盖", Prompt: "Complete your assigned review."},
				{Name: "安全审查", Role: "检查凭据和权限", Prompt: "Complete your assigned review."},
			}
			globalBuildMembers := []contracts.TeamMemberDefinition{
				{Name: "实现规划", Role: "拆分实现方案", Prompt: "Complete your assigned review."},
				{Name: "验证执行", Role: "运行验证并记录结果", Prompt: "Complete your assigned review."},
			}
			execute(contracts.Command{Kind: "team.template.save", Team: &contracts.TeamCommand{Scope: "global", Template: &contracts.TeamTemplate{
				ID: "global-review", Name: "通用代码评审组", Description: "从架构、测试和安全三个角度评审代码变更。", Members: globalReviewMembers,
				Instructions: "## 评审步骤\n\n先检查本次变更范围。",
			}}})
			execute(contracts.Command{Kind: "team.template.save", Team: &contracts.TeamCommand{Scope: "global", Template: &contracts.TeamTemplate{
				ID: "global-build", Name: "实现验证组", Description: "拆分实现工作并独立验证交付结果。", Members: globalBuildMembers,
			}}})
			execute(contracts.Command{Kind: "team.template.save", ProjectID: projectID, Team: &contracts.TeamCommand{Scope: "project", Template: &contracts.TeamTemplate{
				ID: "login-review", Name: "项目专用评审组", Description: "只用于模板验证项目的团队。", Members: []contracts.TeamMemberDefinition{{Name: "项目成员", Role: "项目专用角色", Prompt: "Complete your assigned review."}},
			}}})
			if err := core.Close(); err != nil {
				t.Fatal(err)
			}

			app := startApp(t, binary, artifacts, tc.name, data, "--local", "--appearance", tc.appearance,
				"--language", "zh-CN", "--width", strconv.Itoa(tc.width), "--height", "960")
			app.act("settings-nav-Subagents", "press", "")
			app.await("subagent settings no longer list teams", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				settings, err := tree.findKey("settings-title")
				if err != nil {
					return err
				}
				if settings.Label != "子智能体" {
					return fmt.Errorf("unexpected settings title: %q", settings.Label)
				}
				if _, err := tree.findKey("team-template-card:global-review"); err == nil {
					return fmt.Errorf("team card appeared in subagent settings")
				}
				return nil
			})
			app.act("back-to-conversations", "press", "")
			create := app.waitKey("sidebar-new-conversation")
			nav := app.waitKey("sidebar-teams")
			automations := app.waitKey("sidebar-automations")
			if create.Bounds.Y >= nav.Bounds.Y || nav.Bounds.Y >= automations.Bounds.Y {
				t.Fatal("team navigation is outside the requested position")
			}
			app.act("sidebar-teams", "press", "")
			app.waitKey("team-template-card:global-review")
			app.waitKey("team-template-member:global-build:0")
			app.capture("team-catalog")
			app.act("team-edit:global-review", "press", "")
			app.act("team-member-name:0", "setValue", "实现审查")
			app.act("team-member-role:0", "setValue", "校验边界")
			app.act("team-member-avatar:0", "setValue", "🔎")
			app.act("team-member-prompt:0", "setValue", "逐条记录边界条件")
			app.capture("team-editor")
			app.act("team-save", "press", "")
			app.await("member changes are saved to team JSON", func() error {
				raw, err := os.ReadFile(filepath.Join(data, "teams", "global-review.json"))
				if err != nil {
					return err
				}
				var saved contracts.TeamTemplate
				if err := json.Unmarshal(raw, &saved); err != nil {
					return err
				}
				if len(saved.Members) != 3 {
					return fmt.Errorf("unexpected roster: %+v", saved.Members)
				}
				member := saved.Members[0]
				if member.Name != "实现审查" || member.Role != "校验边界" || member.Avatar != "🔎" || member.Prompt != "逐条记录边界条件" {
					return fmt.Errorf("member edit did not reach JSON: %+v", member)
				}
				return nil
			})
			app.act("team-scope-project", "press", "")
			app.waitKey("team-template-card:login-review")
			app.act("team-template-compose", "press", "")
			app.act("team-name", "setValue", "现场复核组")
			app.act("team-add-member", "press", "")
			app.act("team-member-name:0", "setValue", "复核员")
			app.act("team-member-prompt:0", "setValue", "复核变更并汇报发现")
			app.act("team-save", "press", "")
			key := app.awaitKeyPrefix("team-template-card:team-")
			id := strings.TrimPrefix(key, "team-template-card:")
			path := filepath.Join(projectDir, ".agents", "teams", id+".json")
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("new project team was not saved: %v", err)
			}
			app.act("team-delete:"+id, "press", "")
			app.act("team-delete-confirm", "press", "")
			app.await("deleted team is removed from the project", func() error {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					return fmt.Errorf("expected team file to be removed, stat returned %v", err)
				}
				return nil
			})
		})
	}
}

var (
	reviewFixtureTeamID    = regexp.MustCompile(`has ID (team-[a-z2-7]+)\.`)
	reviewFixtureBackendID = regexp.MustCompile(`后端审查 \(([^)]+)\)`)
	reviewFixtureTestsID   = regexp.MustCompile(`测试审查 \(([^)]+)\)`)
)

func replyToTeamReview(w http.ResponseWriter, body string) {
	const (
		firstTitle   = "核对登录校验"
		secondTitle  = "补全回归用例"
		firstResult  = "当前实现会拒绝过期会话，错误码为 401。"
		secondResult = "建议增加过期会话和重复提交两条回归测试。"
		summary      = "登录校验符合预期。建议补上过期会话和重复提交两条回归测试。"
	)
	team := reviewFixtureTeamID.FindStringSubmatch(body)
	if len(team) == 0 {
		writeTeamReviewFrame(w, map[string]any{"content": "已准备评审。"}, "stop")
		return
	}
	call := func(id, name string, params map[string]any) {
		params["team_id"] = team[1]
		arguments, _ := json.Marshal(params)
		writeTeamReviewFrame(w, map[string]any{"tool_calls": []any{map[string]any{
			"index": 0, "id": id, "type": "function",
			"function": map[string]string{"name": name, "arguments": string(arguments)},
		}}}, "tool_calls")
	}
	contains := func(text string) bool { return strings.Contains(body, text) }
	if contains("You are a team member") {
		taskID, result := "login", firstResult
		if contains("Assigned task: " + secondTitle) {
			taskID, result = "cases", secondResult
		}
		switch {
		case contains("complete-" + taskID):
			writeTeamReviewFrame(w, map[string]any{"content": result}, "stop")
		case contains("report-" + taskID):
			call("complete-"+taskID, "TeamTask", map[string]any{"action": "complete", "task_id": taskID, "result": result})
		default:
			call("report-"+taskID, "SendMessage", map[string]any{"to": "lead", "text": result})
		}
		return
	}
	switch {
	case !contains("plan-login"):
		owner := reviewFixtureBackendID.FindStringSubmatch(body)
		if len(owner) != 0 {
			call("plan-login", "TeamTask", map[string]any{"action": "add", "task_id": "login", "title": firstTitle, "description": "检查登录链路对过期会话的处理。", "owner_id": owner[1]})
			return
		}
	case !contains("plan-cases"):
		owner := reviewFixtureTestsID.FindStringSubmatch(body)
		if len(owner) != 0 {
			call("plan-cases", "TeamTask", map[string]any{"action": "add", "task_id": "cases", "title": secondTitle, "description": "根据登录校验结果检查测试覆盖。", "owner_id": owner[1], "depends_on": []string{"login"}})
			return
		}
	case !contains("finish-review") && contains("Task "+secondTitle+" completed:"):
		call("finish-review", "TeamFinish", map[string]any{"summary": summary})
		return
	}
	writeTeamReviewFrame(w, nil, "stop")
}

func writeTeamReviewFrame(w http.ResponseWriter, delta map[string]any, reason string) {
	frame, _ := json.Marshal(map[string]any{
		"choices": []any{map[string]any{"delta": delta, "finish_reason": reason}},
		"usage":   map[string]int{"prompt_tokens": 240, "completion_tokens": 62, "total_tokens": 302},
	})
	fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", frame)
}
