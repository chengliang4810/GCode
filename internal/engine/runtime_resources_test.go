package engine

import (
	"context"
	"encoding/json"
	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/resources"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/model"
)

func writeResourceFile(t *testing.T, root, name, text string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestSessionBackgroundTaskSurvivesModelTurn(t *testing.T) {
	core, _ := resourceCore(t)
	session := newTestSession(t, core, "", "background owner")
	core.mu.Lock()
	session.CWD = t.TempDir()
	core.state.Sessions[core.state.SessionIndex(session.ID)] = session
	core.mu.Unlock()
	tools, err := openSessionTools(core, session)
	if err != nil {
		t.Fatal(err)
	}
	var bash, output interface {
		Execute(context.Context, string, json.RawMessage) (model.ToolOutput, error)
	}
	for _, tool := range tools {
		if tool.Definition().Name == "shell" {
			bash = tool
		}
		if tool.Definition().Name == "task_output" {
			output = tool
		}
	}
	result, err := bash.Execute(context.Background(), session.CWD, json.RawMessage(`{"description":"Run test command","command":"echo SESSION_TASK","run_in_background":true}`))
	if err != nil {
		t.Fatal(err)
	}
	task, _ := result.Data.(map[string]any)
	taskID, _ := task["backgroundTaskId"].(string)
	if taskID == "" {
		t.Fatalf("missing background task ID: %s", result.Text)
	}
	next, _ := openSessionTools(core, session)
	if len(next) != len(tools) {
		t.Fatal("session changed its task owner")
	}
	raw, _ := json.Marshal(map[string]any{"task_id": taskID, "block": true, "timeout": 5})
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	value, err := output.Execute(ctx, session.CWD, raw)
	if err != nil || !strings.Contains(value.Text, "SESSION_TASK") {
		t.Fatalf("background session task lost: %q %v", value.Text, err)
	}
}

func openSessionTools(core *Engine, session contracts.Session) ([]agent.Tool, error) {
	env, err := core.storage.ProcessEnvironment(session.StorageRootID, session.ID)
	if err != nil {
		return nil, err
	}
	return core.sessionRuntimeTools(session, resources.Runtime{Environment: env})
}
