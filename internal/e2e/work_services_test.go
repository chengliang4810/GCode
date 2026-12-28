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
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func TestDesktopLocalProjectWork(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			data := filepath.Join(artifacts, "data")
			workspace := filepath.Join(artifacts, "SampleProject")
			if err := os.MkdirAll(workspace, 0700); err != nil {
				t.Fatal(err)
			}
			engineer := regexp.MustCompile(`memberId="([^"]+)"`)
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Messages []struct {
						Role    string
						Content any
					}
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Error(err)
					return
				}
				text := fmt.Sprint(request.Messages[len(request.Messages)-1].Content)
				reply := "已核对发布说明和改动文件，等待验收。"
				switch {
				case strings.Contains(text, "本次负责侦察"):
					reply = "工具和界面可以分别验证。"
				case strings.Contains(text, "本次负责制定计划"):
					matches := engineer.FindAllStringSubmatch(text, -1)
					var assignments []contracts.LegionAssignment
					for i, m := range matches {
						assignments = append(assignments, contracts.LegionAssignment{MemberID: m[1], Task: []string{"检查工具输出", "核对界面文案"}[i], Paths: []string{[]string{"tools", "ui"}[i]}})
					}
					raw, err := json.Marshal(map[string]any{"plan": "分开核对工具输出和界面文案，再汇总结果。", "assignments": assignments})
					if err != nil {
						t.Error(err)
						return
					}
					reply = string(raw)
				case strings.Contains(text, "本次负责实施"):
					reply = "已核对分配的文件。"
				case strings.Contains(text, "本次负责审查"):
					reply = `{"approved":true,"review":"两项检查均已完成。"}`
				case strings.Contains(text, "本次负责总结"):
					reply = "已完成工具和界面核对，交由用户验收。"
				}
				frame, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": reply}, "finish_reason": "stop"}}})
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", frame)
			}))
			defer api.Close()
			core := openProfile(t, data)
			configureChat(t, core, api.URL)
			settings := executionSettings(t, core)
			settings.Appearance.ReduceMotion = true
			execute(t, core, contracts.UpdateSettings{Settings: &settings})
			execute(t, core, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: workspace, Name: "Sample Project"}})
			closeProfile(t, core)
			app := startApp(t, binary, artifacts, "work", data, "--local", "--language", "zh-CN", "--appearance", appearance, "--width", "1220", "--height", "840")
			press := func(key string) { t.Helper(); app.act(key, "press", "") }
			fill := func(key, text string) { t.Helper(); app.act(key, "focus", ""); app.act(key, "setValue", text) }
			press("settings-nav-Memory")
			press("memory-add")
			fill("memory-content", "我喜欢简短的更新说明")
			press("memory-save")
			app.awaitKeyPrefix("memory-row-")
			app.captureAfterIdle("memory")
			press("back-to-conversations")
			press("sidebar-boards")
			press("board-new")
			fill("board-name", "发布准备")
			press("board-save")
			press("board-card-new")
			fill("board-card-title", "核对发布说明")
			fill("board-card-body", "确认更新说明包含本次改动。")
			press("board-save")
			press(app.awaitKeyPrefix("board-start-"))
			accept := app.awaitKeyPrefix("board-accept-")
			app.captureAfterIdle("board-review")
			press(accept)
			app.await("board accepted", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				if _, err = tree.findKey(accept); err == nil {
					return fmt.Errorf("card still waiting")
				}
				return nil
			})
			press("sidebar-legion")
			press("legion-new")
			fill("legion-name", "发布小队")
			app.captureAfterIdle("squad-editor")
			press("legion-submit")
			press("legion-deploy")
			fill("legion-task", "组织一次发布前检查")
			press("legion-submit")
			app.waitKey("legion-confirm")
			app.captureAfterIdle("legion-plan")
			press("legion-confirm")
			app.waitKey("legion-accept")
			app.captureAfterIdle("legion-summary")
			press("legion-accept")
			app.await("legion accepted", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				if _, err = tree.findKey("legion-accept"); err == nil {
					return fmt.Errorf("operation still waiting")
				}
				return nil
			})
			app.stop()
			restored := openProfile(t, data)
			state := snapshot(t, restored)
			if len(state.Memory.Entries) != 1 || len(state.Boards) != 1 || len(state.Boards[0].Cards) != 1 || state.Boards[0].Cards[0].Column != contracts.BoardDone ||
				len(state.Legion.Operations) != 1 || state.Legion.Operations[0].Stage != contracts.LegionAccepted || len(state.Legion.Operations[0].Jobs) != 6 || len(state.Sessions) != 7 {
				t.Fatalf("work failed to survive reopening: memories=%d boards=%+v legion=%+v sessions=%d", len(state.Memory.Entries), state.Boards, state.Legion, len(state.Sessions))
			}
		})
	}
}
