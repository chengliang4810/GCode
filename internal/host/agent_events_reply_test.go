package host

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestRepeatedToolIDAcrossModelRounds(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Role   string
				CallID string `json:"tool_call_id"`
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		n := calls.Add(1)
		if n <= 2 {
			goalResponse(w, model.Chat, "", &model.Call{ID: "same", Name: "write",
				Arguments: fmt.Sprintf(`{"path":"note-%d.txt","content":"round-%d"}`, n, n)}, true)
			return
		}
		var results []string
		for _, row := range req.Messages {
			if row.Role == "tool" {
				results = append(results, row.CallID)
			}
		}
		if !slices.Equal(results, []string{"same", "same"}) {
			t.Errorf("model tool result IDs: %v", results)
		}
		goalResponse(w, model.Chat, "done", nil, true)
	}))
	defer server.Close()
	ctx, home, project := t.Context(), t.TempDir(), t.TempDir()
	core := openStorageTestCore(t, home)
	defer func() { _ = core.Close() }()
	saveModelCheckConfig(t, core, modelCheckConfig(model.Chat, server.URL))
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: project}}); err != nil {
		t.Fatal(err)
	}
	state := waitForProjectFiles(t, core)
	if err := core.SendMessage(ctx, contracts.SendMessage{ProjectID: state.Projects[0].ID, ModelID: "checks/unselected", Text: "Write both notes"}); err != nil {
		t.Fatal(err)
	}
	session := waitIdle(t, core).Sessions[0]
	if calls.Load() != 3 {
		t.Fatalf("model requests = %d", calls.Load())
	}
	for i := 1; i <= 2; i++ {
		data, err := os.ReadFile(filepath.Join(project, fmt.Sprintf("note-%d.txt", i)))
		if err != nil || string(data) != fmt.Sprintf("round-%d", i) {
			t.Fatalf("missing effect %d: %q, %v", i, data, err)
		}
	}
	readIDs := func() []string {
		s, err := core.Snapshot(ctx, session.ID)
		messages := s.Messages[session.ID]
		if err != nil || len(messages) != 2 {
			t.Fatalf("display messages = %d, %v", len(messages), err)
		}
		blocks := messages[1].Blocks
		if summary := contracts.SummarizeActivity(blocks); summary.ToolCalls != 2 || summary.EditedFiles != 2 {
			t.Fatalf("both files written, activity shows %d calls and %d files", summary.ToolCalls, summary.EditedFiles)
		}
		var ids []string
		for _, b := range blocks {
			if tool := b.Tool; tool != nil {
				if b.ID == "" || b.ID != tool.ID || tool.Status != "completed" || tool.Diff == nil || tool.Diff.ID != b.ID ||
					tool.Diff.NewContent != fmt.Sprintf("round-%d", len(ids)+1) {
					t.Fatalf("tool event lost its own change: %+v", tool)
				}
				ids = append(ids, b.ID)
			}
		}
		if len(ids) != 2 || ids[0] == ids[1] {
			t.Fatalf("tool block IDs = %v", ids)
		}
		return ids
	}
	before := readIDs()
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, home)
	if !slices.Equal(readIDs(), before) {
		t.Fatal("tool block IDs changed across restart")
	}
	disk, err := core.journal.Read(session, core.journal.Records[session.ID])
	if err != nil || len(disk.History) != 6 {
		t.Fatalf("model history length = %d, %v", len(disk.History), err)
	}
	for _, i := range []int{1, 3} {
		if len(disk.History[i].Calls) != 1 || disk.History[i].Calls[0].ID != "same" || disk.History[i+1].CallID != "same" {
			t.Fatal("model history lost original call IDs")
		}
	}
}

func TestMessageStartedAfterSteeringCreatesReplyAfterUserMessage(t *testing.T) {
	core := newChangeCore(t, t.TempDir())
	core.state.Messages["session"] = append(core.state.Messages["session"], contracts.Message{
		ID: "steer", SessionID: "session", TurnID: "run", Role: "user",
		Blocks: []contracts.Block{{ID: "steer-text", Kind: "text", Text: "插话"}},
	})
	if err := core.applyAgentEvent("session", "run", agent.MessageStarted{}); err != nil {
		t.Fatal(err)
	}
	messages := core.state.Messages["session"]
	if len(messages) != 3 || messages[1].ID != "steer" || messages[2].Role != "assistant" {
		t.Fatalf("steering reply was placed out of order: %+v", messages)
	}
	if messages[2].ID == messages[0].ID {
		t.Fatal("steering reply reused the historical assistant node")
	}
}
