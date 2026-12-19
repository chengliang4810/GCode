//go:build e2e

package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestDesktopLocalPlanReview(t *testing.T) {
	binary, artifacts := testPaths(t)
	data, workspace := filepath.Join(artifacts, "data"), t.TempDir()
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		reply := "已按计划完成。"
		if calls.Add(1) == 1 {
			reply = "<proposed_plan>\n# 项目检查\n\n1. 读取配置文件\n2. 检查构建结果\n</proposed_plan>"
		}
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", reply)
	}))
	defer provider.Close()
	store, err := storage.Open(storage.Options{Directory: data})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionCore(t, engine.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := core.Execute(ctx, contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: model.Provider{ID: "planner", Name: "Planner", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "local"}}}}}); err != nil {
		_ = core.Close()
		t.Fatal(err)
	}
	if err := core.Execute(ctx, contracts.Command{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Name: "示例项目", Path: workspace}}); err != nil {
		_ = core.Close()
		t.Fatal(err)
	}
	snapshot, err := core.Snapshot(ctx)
	if err != nil || len(snapshot.Projects) != 1 {
		t.Fatalf("project: %v", err)
	}
	snapshot.Settings.Appearance.ReduceMotion = true
	if err := core.Execute(ctx, contracts.Command{Kind: "settings.update", Settings: &snapshot.Settings}); err != nil {
		_ = core.Close()
		t.Fatal(err)
	}
	if err := core.Execute(ctx, contracts.Command{Kind: "session.create", ProjectID: snapshot.Projects[0].ID, Name: "计划审阅"}); err != nil {
		_ = core.Close()
		t.Fatal(err)
	}
	snapshot, err = core.Snapshot(ctx)
	if err != nil || len(snapshot.Sessions) != 1 {
		t.Fatalf("session: %v", err)
	}
	id := snapshot.Sessions[0].ID
	if err = core.Close(); err != nil {
		t.Fatal(err)
	}
	app := startAppReady(t, binary, artifacts, "plan", data, "back-to-conversations", "--local", "--appearance", "light", "--language", "zh-CN", "--width", "900", "--height", "600")
	app.act("back-to-conversations", "press", "")
	app.act("sidebar-session:"+id, "press", "")
	app.act("composer-plan-mode", "press", "")
	app.await("plan mode enabled", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		button, err := tree.findKey("composer-plan-mode")
		if err != nil || !button.checked() {
			return fmt.Errorf("plan toggle: %v, %v", button.States, err)
		}
		return nil
	})
	app.act("input", "setValue", "检查项目配置与构建流程。")
	app.act("send", "press", "")
	app.act("composer-plan-review", "press", "")
	app.waitKey("plan-confirm")
	app.capture("review")
	app.act("plan-edit", "press", "")
	const edited = "# 项目检查\n\n1. 核对配置文件\n2. 运行完整测试"
	app.act("plan-editor", "setValue", edited)
	app.waitKey("plan-save")
	app.capture("edit")
	app.act("plan-save", "press", "")
	app.waitKey("plan-confirm")
	app.act("plan-export", "press", "")
	app.act("plan-export-path", "setValue", "review.md")
	app.act("plan-export-save", "press", "")
	app.await("reviewed Markdown written to workspace", func() error {
		bytes, err := os.ReadFile(filepath.Join(workspace, "review.md"))
		if err != nil {
			return err
		}
		if string(bytes) != edited {
			return fmt.Errorf("exported %q", bytes)
		}
		return nil
	})
	if calls.Load() != 1 {
		t.Fatalf("ran before confirmation: %d", calls.Load())
	}
	app.act("plan-confirm", "press", "")
	app.await("approved task completed", func() error {
		state, err := readCommittedSnapshot(data)
		if err != nil {
			return err
		}
		if len(state.Sessions) != 1 || state.Sessions[0].PlanMode || state.Sessions[0].Status != contracts.Idle || state.Sessions[0].LastOutcome != "completed" {
			return fmt.Errorf("approved task still pending")
		}
		for _, message := range state.Messages[id] {
			for _, block := range message.Blocks {
				if message.Role == "user" && strings.Contains(block.Text, edited) {
					return nil
				}
			}
		}
		return fmt.Errorf("approved plan missing from user input")
	})
	if calls.Load() != 2 {
		t.Fatalf("expected one approved run, got %d calls", calls.Load())
	}
	app.capture("confirmed")
	app.stop()
	store, err = storage.Open(storage.Options{Directory: data})
	if err != nil {
		t.Fatal(err)
	}
	core, err = engine.Open(engine.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	state, err := core.Snapshot(ctx, id)
	if err != nil || len(state.Runs) != 2 || state.Runs[1].Status != contracts.RunStatusCompleted || state.Runs[0].ID == state.Runs[1].ID {
		t.Fatalf("reopened runs: %+v, %v", state.Runs, err)
	}
	doc, err := core.ReadPlan(ctx, id)
	if err != nil || doc.Markdown != edited {
		t.Fatalf("reopened plan: %+v %v", doc, err)
	}
}
