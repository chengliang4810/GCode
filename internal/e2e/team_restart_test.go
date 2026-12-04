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
				{Name: "后端审查", Role: "核对登录和会话校验逻辑", ProfileID: "Explore", Model: "missing-review-route"},
				{Name: "测试审查", Role: "复核关键用例及回归范围", ProfileID: "Explore"},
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
			app.act("settings-nav-Subagents", "press", "")
			app.waitKey("team-details:global-review")
			app.await("settings show global teams only", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				if _, err := tree.findKey("team-template-card:login-review"); err == nil {
					return fmt.Errorf("project template leaked into settings")
				}
				return nil
			})
			app.capture("global-team-settings")
			app.act("back-to-conversations", "press", "")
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
				for _, want := range []string{"登录回归组", "补全回归用例", "依赖: 核对登录校验", "missing-review-route", "Team fixture/model", "请求的路由不存在"} {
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
		width, columns   int
	}{
		{name: "light-wide", appearance: "light", width: 1320, columns: 4},
		{name: "dark-narrow", appearance: "dark", width: 900, columns: 2},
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
				{Name: "架构审查", Role: "检查数据流和边界", ProfileID: "Explore"},
				{Name: "测试审查", Role: "验证回归覆盖", ProfileID: "Explore"},
				{Name: "安全审查", Role: "检查凭据和权限", ProfileID: "Explore"},
			}
			globalBuildMembers := []contracts.TeamMemberDefinition{
				{Name: "实现规划", Role: "拆分实现方案", ProfileID: "Explore"},
				{Name: "验证执行", Role: "运行验证并记录结果", ProfileID: "Explore"},
			}
			execute(contracts.Command{Kind: "team.template.save", Team: &contracts.TeamCommand{Scope: "global", Template: &contracts.TeamTemplate{
				ID: "global-review", Name: "通用代码评审组", Description: "从架构、测试和安全三个角度评审代码变更。", Members: globalReviewMembers,
				Instructions: "## 评审步骤\n\n先检查本次变更范围。",
			}}})
			execute(contracts.Command{Kind: "team.template.save", Team: &contracts.TeamCommand{Scope: "global", Template: &contracts.TeamTemplate{
				ID: "global-build", Name: "实现验证组", Description: "拆分实现工作并独立验证交付结果。", Members: globalBuildMembers,
			}}})
			execute(contracts.Command{Kind: "team.template.save", ProjectID: projectID, Team: &contracts.TeamCommand{Scope: "project", Template: &contracts.TeamTemplate{
				ID: "login-review", Name: "项目专用评审组", Description: "只用于模板验证项目的团队。", Members: []contracts.TeamMemberDefinition{{Name: "项目成员", Role: "项目专用角色", ProfileID: "Explore"}},
			}}})
			if err := core.Close(); err != nil {
				t.Fatal(err)
			}

			app := startApp(t, binary, artifacts, tc.name, data, "--local", "--appearance", tc.appearance,
				"--language", "zh-CN", "--width", strconv.Itoa(tc.width), "--height", "960")
			app.act("settings-nav-Subagents", "press", "")
			app.waitKey("team-template-card:global-review")
			app.waitKey("team-template-card:global-build")
			if err := app.client.call("input", map[string]any{"events": []map[string]any{{
				"type": "wheel", "x": tc.width - 100, "y": 795, "dy": 420, "precise": true,
			}}}, nil); err != nil {
				t.Fatal(err)
			}
			app.await("global team cards expose members and keep project templates private", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				if _, err := tree.findKey("team-template-card:login-review"); err == nil {
					return fmt.Errorf("project template leaked into settings")
				}
				for _, card := range []struct {
					id      string
					members []contracts.TeamMemberDefinition
				}{
					{id: "global-review", members: globalReviewMembers},
					{id: "global-build", members: globalBuildMembers},
				} {
					node, err := tree.findKey("team-template-card:" + card.id)
					if err != nil {
						return err
					}
					if node.Role != "group" {
						return fmt.Errorf("card %q role = %q, want group", card.id, node.Role)
					}
					if node.Bounds.X < 0 || node.Bounds.X+node.Bounds.Width > float64(tc.width)+1 {
						return fmt.Errorf("card %q overflows window: X=%.0f width=%.0f", card.id, node.Bounds.X, node.Bounds.Width)
					}
					lead, err := tree.findKey("team-template-lead:" + card.id)
					if err != nil {
						return err
					}
					if lead.Parent != node.ID || lead.Label != "对话智能体" || !tree.hasChildLabel(lead.ID, "主理人") {
						return fmt.Errorf("card %q is missing its conversation agent as coordinator", card.id)
					}
					for index, member := range card.members {
						memberNode, err := tree.findKey(fmt.Sprintf("team-template-member:%s:%d", card.id, index))
						if err != nil {
							return err
						}
						if memberNode.Role != "group" || memberNode.Parent != node.ID || memberNode.Label != member.Name {
							return fmt.Errorf("member %q/%d has incorrect card, name, or accessibility role", card.id, index)
						}
						if memberNode.Bounds.X < node.Bounds.X || memberNode.Bounds.X+memberNode.Bounds.Width > node.Bounds.X+node.Bounds.Width+1 {
							return fmt.Errorf("member %q/%d does not fit inside its card", card.id, index)
						}
						sameRow := memberNode.Bounds.Y <= lead.Bounds.Y+1
						if sameRow != (index+1 < tc.columns) {
							return fmt.Errorf("card %q did not wrap after %d people at %dpx", card.id, tc.columns, tc.width)
						}
						if sameRow && memberNode.Bounds.X <= lead.Bounds.X {
							return fmt.Errorf("card %q member %d appears before the coordinator", card.id, index)
						}
						if !tree.hasChildLabel(memberNode.ID, member.Role) {
							return fmt.Errorf("member %q/%d is missing role %q", card.id, index, member.Role)
						}
					}
				}
				return nil
			})
			app.capture("team-template-cards")
			app.act("team-details:global-review", "press", "")
			member := app.waitKey("team-details-member:0")
			app.await("team details show parsed fields and work instructions", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				if !tree.hasChildLabel(member.ID, "子智能体: Explore") {
					return fmt.Errorf("member details are missing the referenced subagent")
				}
				for _, node := range tree.Nodes {
					if node.Role == "heading" && node.Label == "评审步骤" {
						return nil
					}
				}
				return fmt.Errorf("team details are missing the rendered instructions heading")
			})
			app.capture("team-details")
		})
	}
}

func (tree accessTree) hasChildLabel(parent, want string) bool {
	for _, node := range tree.Nodes {
		if node.Parent == parent && node.Label == want {
			return true
		}
	}
	return false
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
