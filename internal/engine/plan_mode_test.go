package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	sessionstore "gcode/internal/session/store"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestPlanModeQuestionRevisionApprovalAndCleanup(t *testing.T) {
	const proposal = "# 迁移\n\n1. 按选择进行调整\n"
	const approved = "# 已审阅\n\n1. 先验证导入配置\n"
	const questions = `{"questions":[{"question":"范围","header":"范围","options":[{"label":"全部","description":"处理所有目录"},{"label":"当前","description":"只处理当前目录"}]},{"question":"结果","header":"结果","options":[{"label":"编译","description":"编译产物"},{"label":"测试","description":"运行测试"}],"multiSelect":true},{"question":"位置","header":"位置"}]}`
	var requests atomic.Int32
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Tools    []struct{ Function struct{ Name string } }
			Messages []struct {
				Role    string
				Content json.RawMessage
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request.Messages) == 0 {
			t.Errorf("invalid chat request: %v", err)
			http.Error(w, "invalid", 400)
			return
		}
		call := requests.Add(1)
		active := map[string]bool{}
		for _, tool := range request.Tools {
			active[tool.Function.Name] = true
		}
		if active["edit"] != (call > 2) || active["write"] != (call > 2) || active["update_plan"] != (call > 2) || !active["shell"] || !active["request_user_input"] || !active["read"] {
			t.Errorf("wrong plan tool access round %d: %v", call, active)
		}
		var system strings.Builder
		for _, message := range request.Messages {
			if message.Role == "system" || message.Role == "developer" {
				system.Write(message.Content)
			}
		}
		if strings.Contains(system.String(), "Plan mode.") != (call <= 2) {
			t.Errorf("incorrect planning instructions on round %d", call)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		delta := map[string]any{}
		finish := "stop"
		switch call {
		case 1:
			delta["tool_calls"] = []any{map[string]any{"index": 0, "id": "clarify", "function": map[string]any{"name": "request_user_input", "arguments": questions}}}
			finish = "tool_calls"
		case 2:
			var response string
			last := request.Messages[len(request.Messages)-1]
			if last.Role != "tool" || json.Unmarshal(last.Content, &response) != nil || !strings.Contains(response, `"结果":["编译","测试"]`) || !strings.Contains(response, `"位置":"自定义"`) {
				t.Errorf("lost questionnaire answers: %s", last.Content)
			}
			delta["content"] = "已核对。\n<proposed_plan>\n" + proposal + "</proposed_plan>\n请审阅。"
		case 3:
			last := request.Messages[len(request.Messages)-1]
			var content string
			if last.Role != "user" || json.Unmarshal(last.Content, &content) != nil || !strings.HasSuffix(content, approved) {
				t.Errorf("did not run reviewed plan: %s", last.Content)
			}
			delta["content"] = "已完成。"
		default:
			t.Errorf("unexpected request %d", call)
			delta["content"] = "结束。"
		}
		sendSSE(w, map[string]any{"choices": []any{map[string]any{"delta": delta, "finish_reason": finish}}})
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer svc.Close()
	home, project := t.TempDir(), t.TempDir()
	open := func() *Engine {
		store, err := storage.Open(storage.Options{Home: home})
		if err != nil {
			t.Fatal(err)
		}
		core, err := Open(Options{Storage: store})
		if err != nil {
			t.Fatal(err)
		}
		return core
	}
	core := open()
	defer func() {
		if core != nil {
			_ = core.Close()
		}
	}()
	ctx := t.Context()
	initial, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	initial.Settings.General.ThreadNamingModel = "first-message"
	if err := core.UpdateSettings(ctx, contracts.UpdateSettings{Settings: &initial.Settings}); err != nil {
		t.Fatal(err)
	}
	provider := model.Provider{ID: "plan", Name: "Planner", Protocol: model.Chat, BaseURL: svc.URL, Models: []model.Model{{ID: "local"}}}
	if err := core.SaveProvider(ctx, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}}); err != nil {
		t.Fatal(err)
	}
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Name: "Plan", Path: project}}); err != nil {
		t.Fatal(err)
	}
	index, err := core.Snapshot(ctx)
	if err != nil || len(index.Projects) != 1 {
		t.Fatalf("project: %v", err)
	}
	if err := core.SendMessage(ctx, contracts.SendMessage{Send: &contracts.SendRequest{RequestID: "proposal", ProjectID: index.Projects[0].ID, ModelID: "plan/local", Text: "请规划迁移", PlanMode: true}}); err != nil {
		t.Fatal(err)
	}
	index, err = core.Snapshot(ctx)
	if err != nil || len(index.Sessions) != 1 || !index.Sessions[0].PlanMode {
		t.Fatalf("new planning session: %v", err)
	}
	id := index.Sessions[0].ID
	question := waitPlanQuestion(t, core, id)
	if err := core.SetPlanMode(ctx, id, false); err == nil {
		t.Fatal("changed mode while a question was pending")
	}
	answers := []contracts.QuestionAnswer{{Options: []string{"当前"}}, {Options: []string{"编译", "测试"}}, {Text: "自定义"}}
	if err := core.AnswerQuestion(ctx, contracts.AnswerQuestion{SessionID: id, ID: question.ID, QuestionAnswers: answers[:1]}); err == nil {
		t.Fatal("accepted a partial questionnaire")
	}
	if err := core.AnswerQuestion(ctx, contracts.AnswerQuestion{SessionID: id, ID: question.ID, QuestionAnswers: answers}); err != nil {
		t.Fatal(err)
	}
	state := waitIdle(t, core, id)
	if state.Sessions[0].PlanID == "" || !state.Sessions[0].PlanMode || requests.Load() != 2 || len(state.Runs) != 1 {
		t.Fatalf("expected one planning run waiting for review, got %+v", state.Runs)
	}
	last := state.Messages[id][len(state.Messages[id])-1]
	if len(last.Blocks) == 0 || last.Blocks[0].Text != "已核对。\n"+proposal+"请审阅。" {
		t.Fatalf("display changed: %+v", last.Blocks)
	}
	first, err := core.ReadPlan(ctx, id)
	if err != nil || first.Markdown != proposal || first.ID != state.Sessions[0].PlanID {
		t.Fatalf("stored plan %+v: %v", first, err)
	}
	if entries, err := os.ReadDir(project); err != nil || len(entries) != 0 {
		t.Fatalf("unexpected project changes %v: %v", entries, err)
	}
	edit := contracts.PlanEdit{SessionID: id, PlanID: first.ID, Markdown: approved}
	second, err := core.SavePlan(ctx, edit)
	if err != nil || second.ID == first.ID {
		t.Fatalf("save: %+v %v", second, err)
	}
	if _, err := core.SavePlan(ctx, edit); !errors.Is(err, contracts.ErrPlanChanged) {
		t.Fatalf("stale edit: %v", err)
	}
	if err := core.ConfirmPlan(ctx, id, first.ID); !errors.Is(err, contracts.ErrPlanChanged) {
		t.Fatalf("stale approval: %v", err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = open()
	if got, err := core.ReadPlan(ctx, id); err != nil || got != second {
		t.Fatalf("reopened: %+v %v", got, err)
	}
	export, err := core.ExportPlan(ctx, contracts.PlanExport{SessionID: id, PlanID: second.ID, RelativePath: "approved.md"})
	if err != nil || filepath.Clean(export) != filepath.Join(project, "approved.md") {
		t.Fatalf("export %q: %v", export, err)
	}
	config := filepath.Join(project, ".gcode", "settings.json")
	if err := os.Mkdir(filepath.Dir(config), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := core.ConfirmPlan(ctx, id, second.ID); err == nil {
		t.Fatal("accepted approval with a broken project configuration")
	}
	failed, err := core.Snapshot(ctx, id)
	if err != nil || !failed.Sessions[0].PlanMode || failed.Sessions[0].PlanID != second.ID || len(failed.Messages[id]) != len(state.Messages[id]) || len(failed.Runs) != 1 || requests.Load() != 2 {
		t.Fatal("failed approval changed the conversation", err)
	}
	if err := os.Remove(config); err != nil {
		t.Fatal(err)
	}
	if err := core.ConfirmPlan(ctx, id, second.ID); err != nil {
		t.Fatal(err)
	}
	state = waitIdle(t, core, id)
	if requests.Load() != 3 || len(state.Runs) != 2 || state.Sessions[0].PlanMode {
		t.Fatalf("approved run: %+v", state.Runs)
	}
	if err := core.ConfirmPlan(ctx, id, second.ID); !errors.Is(err, contracts.ErrPlanChanged) {
		t.Fatalf("duplicate approval: %v", err)
	}
	for _, enabled := range []bool{true, false} {
		if err := core.SendMessage(ctx, contracts.SendMessage{Send: &contracts.SendRequest{SessionID: id, Text: "/plan"}}); err != nil {
			t.Fatal(err)
		}
		toggled, err := core.Snapshot(ctx, id)
		if err != nil || toggled.Sessions[0].PlanMode != enabled || toggled.Sessions[0].PlanID != "" || len(toggled.Runs) != 2 || requests.Load() != 3 {
			t.Fatalf("mode toggle sent an unexpected request: %+v, %v", toggled.Sessions, err)
		}
	}
	if err := core.DeleteSession(ctx, contracts.DeleteSession{ID: id}); err != nil {
		t.Fatal(err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = nil
	for _, path := range []string{first.Path, second.Path} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("orphan plan %s: %v", path, err)
		}
	}
	if data, err := os.ReadFile(export); err != nil || string(data) != approved {
		t.Fatalf("lost exported file %q: %v", data, err)
	}
}

func waitPlanQuestion(t *testing.T, core *Engine, id string) *contracts.Question {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	events, err := core.Subscribe(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case _, ok := <-events:
			if !ok {
				t.Fatal("subscription closed")
			}
			state, err := core.Snapshot(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			for _, message := range state.Messages[id] {
				for _, block := range message.Blocks {
					if block.Question != nil && !block.Question.Resolved {
						return block.Question
					}
				}
			}
			if state.Sessions[0].Status != contracts.Working && state.Sessions[0].Status != contracts.AwaitingInput {
				t.Fatalf("question missing on settled run: %+v", state.Runs)
			}
		}
	}
}

func TestRejectedPlanRequestPreservesSessionOnDisk(t *testing.T) {
	core := openRetentionHost(t, t.TempDir())
	ctx := t.Context()
	if err := core.CreateSession(ctx, contracts.CreateSession{Name: "planning"}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id := state.Sessions[0].ID
	send := func(text string) error {
		return core.SendMessage(ctx, contracts.SendMessage{Send: &contracts.SendRequest{RequestID: contracts.NewID("request"), SessionID: id, Text: text, ModelID: "unavailable/model"}})
	}
	assertMode := func(expected bool) {
		t.Helper()
		var disk sessionstore.Index
		if err := core.storage.Load("engine.json", &disk); err != nil {
			t.Fatal(err)
		}
		live, err := core.Snapshot(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if len(live.Sessions) != 1 || len(disk.Snapshot.Sessions) != 1 {
			t.Fatal("missing session")
		}
		if live.Sessions[0].PlanMode != expected || disk.Snapshot.Sessions[0].PlanMode != expected || len(live.Messages[id]) != 0 || len(live.Runs) != 0 {
			t.Fatalf("mode=%t: disk=%t, live=%t, messages=%d, runs=%d", expected, disk.Snapshot.Sessions[0].PlanMode, live.Sessions[0].PlanMode, len(live.Messages[id]), len(live.Runs))
		}
	}
	if err := send("/plan 检查目录"); err == nil {
		t.Fatal("accepted unavailable model")
	}
	assertMode(false)
	if err := send("/plan"); err != nil {
		t.Fatal(err)
	}
	assertMode(true)
	if err := send("/plan"); err != nil {
		t.Fatal(err)
	}
	assertMode(false)
}
