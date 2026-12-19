package engine

import (
	"encoding/json"
	"fmt"
	sessions "gcode/internal/session"
	sessionstore "gcode/internal/session/store"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestReadSessionRequiresReferenceAndPagesOlderMessages(t *testing.T) {
	ref := contracts.PromptReference{Kind: "session", ID: "target", Label: "Linked"}
	messages := make([]contracts.Message, 14)
	for i := range messages {
		messages[i] = contracts.Message{ID: fmt.Sprint(i), Role: "assistant", Blocks: []contracts.Block{
			{Kind: "text", Text: fmt.Sprintf("message %02d", i)},
			{Kind: "tool", Text: "private tool output"},
		}}
	}
	core := &Engine{
		state: contracts.Snapshot{
			Sessions: []contracts.Session{{ID: "source"}, {ID: "target"}, {ID: "unlinked"}},
			Messages: map[string][]contracts.Message{
				"source": {{Role: "user", Blocks: []contracts.Block{{Kind: "text", Text: ref.Markdown()}}}},
				"target": messages,
			},
		},
		journal: sessionstore.Repository{Transcripts: sessions.Transcripts{"target": {}}},
	}
	tool := sessions.LinkedReader{SourceID: "source", Read: core.readLinkedSession}
	if _, err := tool.Execute(t.Context(), "", json.RawMessage(`{"sessionId":"unlinked"}`)); err == nil {
		t.Fatal("tool accepted an unlinked session")
	}
	output, err := tool.Execute(t.Context(), "", json.RawMessage(`{"sessionId":"target"}`))
	if err != nil {
		t.Fatal(err)
	}
	page := output.Data.(sessions.Page)
	if len(page.Messages) != 12 || page.Messages[0].Text != "message 02" ||
		page.Messages[11].Text != "message 13" || page.NextCursor == "" || strings.Contains(output.Text, "private tool output") {
		t.Fatalf("unexpected latest page: %+v", page)
	}
	olderArgs := fmt.Sprintf(`{"sessionId":"target","cursor":%q}`, page.NextCursor)
	olderCall := sessions.NewToolCall(model.Call{Name: "read_session", Arguments: olderArgs}, time.Time{})
	if olderCall.SessionReadPage != 2 {
		t.Fatalf("older page activity number = %d, want 2", olderCall.SessionReadPage)
	}
	output, err = tool.Execute(t.Context(), "", json.RawMessage(olderArgs))
	if err != nil {
		t.Fatal(err)
	}
	page = output.Data.(sessions.Page)
	if len(page.Messages) != 2 || page.Messages[0].Text != "message 00" || page.Messages[1].Text != "message 01" || page.NextCursor != "" {
		t.Fatalf("unexpected older page: %+v", page)
	}
}

func TestReadSessionModelGetsMetadataBeforeItRequestsHistory(t *testing.T) {
	const secret = "LINKED_SESSION_BODY_4d23"
	var target contracts.Session
	core, workspace := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := json.Marshal(subagentRequest(t, r))
		if strings.Contains(string(body), secret) {
			goalResponse(w, model.Chat, "Read complete.", nil, true)
			return
		}
		directory, _ := json.Marshal("host working directory=" + strconv.Quote(target.CWD))
		if !strings.Contains(string(body), target.ID) || !strings.Contains(string(body), target.Title) ||
			!strings.Contains(string(body), string(directory[1:len(directory)-1])) ||
			!strings.Contains(string(body), "read_session") {
			t.Error("initial request lacks session metadata or ReadSession")
		}
		goalResponse(w, model.Chat, "", &model.Call{
			ID: "read-linked", Name: "read_session", Arguments: fmt.Sprintf(`{"sessionId":%q}`, target.ID),
		}, true)
	}))
	core.mu.Lock()
	projectID := core.state.Projects[0].ID
	target = newTestSession(t, core, projectID, "Linked decisions")
	source := newTestSession(t, core, projectID, "Current task")
	core.mu.Unlock()
	if target.CWD != workspace {
		t.Fatalf("fixture session directory = %q, want %q", target.CWD, workspace)
	}
	storeTestMessage(t, core, target.ID, secret)
	ref := contracts.PromptReference{Kind: "session", ID: target.ID, Label: target.Title}
	if err := core.SendMessage(t.Context(), contracts.SendMessage{
		SessionID: source.ID, ModelID: "goal/model", Text: "Read the linked decision: " + ref.Markdown(),
	}); err != nil {
		t.Fatal(err)
	}
	snapshot := waitSubagentState(t, core, func(s contracts.Snapshot) bool { return runsFinished(s) }, source.ID)
	foundTool, foundReply := false, false
	for _, message := range snapshot.Messages[source.ID] {
		for _, block := range message.Blocks {
			if block.Tool != nil && block.Tool.Name == "read_session" {
				foundTool = true
				if block.Tool.SessionReadPage != 1 {
					t.Errorf("initial activity page = %d, want 1", block.Tool.SessionReadPage)
				}
			}
			if block.Kind == "text" && strings.Contains(block.Text, "Read complete.") {
				foundReply = true
			}
		}
	}
	if !foundTool || !foundReply {
		t.Fatalf("expected the agent to call ReadSession and finish, got tool=%t reply=%t", foundTool, foundReply)
	}
}

func TestReadSessionQuotesUnloadedHistoryWithoutResumingIt(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	core.mu.Lock()
	target := newTestSession(t, core, "", "Decisions")
	source := newTestSession(t, core, "", "Current")
	core.retainSessionDataLocked([]string{source.ID})
	core.mu.Unlock()
	storeTestMessage(t, core, target.ID, "Kept only on disk")
	ref := contracts.PromptReference{Kind: "session", ID: target.ID, Label: target.Title}
	storeTestMessage(t, core, source.ID, ref.Markdown())
	core.mu.Lock()
	core.evictIdleSessionsLocked()
	stored := core.journal.Records[target.ID]
	onDisk := stored != "" && !core.journal.Transcripts.Loaded(target.ID)
	core.mu.Unlock()
	if !onDisk {
		t.Fatal("expected a stored and unloaded target")
	}
	page, err := core.readLinkedSession(t.Context(), source.ID, target.ID, "")
	if err != nil || len(page.Messages) != 1 || page.Messages[0].Text != "Kept only on disk" {
		t.Fatalf("read linked history: %+v, %v", page, err)
	}
	core.mu.Lock()
	defer core.mu.Unlock()
	if core.journal.Transcripts.Loaded(target.ID) || core.state.Messages[target.ID] != nil || core.journal.Records[target.ID] != stored {
		t.Fatal("linked read opened or modified the target")
	}
}
