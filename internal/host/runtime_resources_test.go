package host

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
	core.mu.Lock()
	session := newTestSession(t, core, "", "background owner")
	session.CWD = t.TempDir()
	core.state.Sessions[core.state.SessionIndex(session.ID)] = session
	core.mu.Unlock()
	tools, err := openSessionTools(core, session)
	if err != nil {
		t.Fatal(err)
	}
	var bash interface {
		Execute(context.Context, string, json.RawMessage) (model.ToolOutput, error)
	}
	for _, tool := range tools {
		if tool.Definition().Name == "shell" {
			bash = tool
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
	deadline := time.Now().Add(5 * time.Second)
	for {
		status := callSessionTestTool(t, next, "task_status", map[string]any{"task_id": taskID})
		if strings.Contains(status.Text, `"status":"completed"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("background session task did not complete: %s", status.Text)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func openSessionTools(core *Host, session contracts.Session) ([]agent.Tool, error) {
	env, err := core.storage.ProcessEnvironment(session.StorageRootID, session.ID)
	if err != nil {
		return nil, err
	}
	return core.sessionRuntimeTools(session, resources.Runtime{Environment: env})
}
