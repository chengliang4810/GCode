package host

import (
	"bytes"
	"encoding/json"
	sessions "gcode/internal/session"
	sessionstore "gcode/internal/session/store"
	"gcode/internal/storage"
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func addProgressMessage(core *Host, sessionID, text string) {
	core.journal.Transcripts[sessionID] = &sessions.Transcript{}
	core.state.Messages[sessionID] = append(core.state.Messages[sessionID], contracts.Message{
		ID: "message-" + text, SessionID: sessionID, Role: "assistant",
		Blocks: []contracts.Block{{ID: "block-" + text, Kind: "text", Text: text}},
	})
}

func TestProgressPersistenceLeavesStatisticsFileUntouched(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	core.mu.Lock()
	session := newTestSession(t, core, "", "progress")
	if err := core.persistLocked(session.ID); err != nil {
		core.mu.Unlock()
		t.Fatal(err)
	}
	core.mu.Unlock()

	root := core.storage.ConfigDirectory()
	statsPath := filepath.Join(root, storage.StatisticsFile)
	before, err := os.ReadFile(statsPath)
	if err != nil {
		t.Fatalf("initial statistics file missing: %v", err)
	}
	indexData, err := os.ReadFile(filepath.Join(root, "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var index struct {
		Snapshot map[string]json.RawMessage `json:"snapshot"`
	}
	if err := json.Unmarshal(indexData, &index); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"metrics", "applicationUsage", "settings", "providers", "user"} {
		if _, exists := index.Snapshot[field]; exists {
			t.Fatalf("index.json still embeds a separate configuration or statistics field %q", field)
		}
	}

	core.mu.Lock()
	core.runs[session.ID] = testExecution(t)
	addProgressMessage(core, session.ID, "partial")
	core.state.ModelRequests = append(core.state.ModelRequests, contracts.ModelRequest{SessionID: session.ID, TurnID: "active-turn", Usage: model.Usage{Known: true, Input: 17, Output: 4}})
	if err := core.persistProgressLocked(session.ID); err != nil {
		delete(core.runs, session.ID)
		core.mu.Unlock()
		t.Fatal(err)
	}
	core.mu.Unlock()
	progress, err := os.ReadFile(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(progress) != string(before) {
		t.Fatal("progress save rewrote statistics.json")
	}

	// A commit inside an active turn keeps deferring the statistics file.
	core.mu.Lock()
	if err := core.persistLocked(session.ID); err != nil {
		delete(core.runs, session.ID)
		core.mu.Unlock()
		t.Fatal(err)
	}
	core.mu.Unlock()
	active, err := os.ReadFile(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(active) != string(before) {
		t.Fatal("commit inside an active turn rewrote statistics.json")
	}

	// Settlement (no active run) writes the pending statistics projection.
	core.mu.Lock()
	delete(core.runs, session.ID)
	if err := core.persistLocked(session.ID); err != nil {
		core.mu.Unlock()
		t.Fatal(err)
	}
	core.mu.Unlock()
	settled, err := os.ReadFile(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(settled) == string(before) {
		t.Fatal("settlement did not write the pending statistics projection")
	}
	var stats sessionstore.Statistics
	if err := json.Unmarshal(settled, &stats); err != nil {
		t.Fatal(err)
	}
	if _, exists := stats.Metrics[session.ID]; !exists {
		t.Fatalf("settlement statistics omitted conversation %s", session.ID)
	}
	if stats.ApplicationUsage == nil || len(stats.ApplicationUsage[session.ID].Requests) != 1 || stats.ApplicationUsage[session.ID].Requests[0].Usage.Input != 17 {
		t.Fatalf("settlement usage ledger omitted conversation %s", session.ID)
	}
}

func TestSessionIndexDoesNotIncludeProviderCredentials(t *testing.T) {
	core := openStoredCore(t, t.TempDir())
	defer core.Close()
	config := model.Provider{ID: "local", Name: "Local", Protocol: model.Chat, Models: []model.Model{{ID: "test"}}, BaseURL: "http://127.0.0.1:1", APIKey: "private-profile-value"}
	saveModelCheckConfig(t, core, config)
	if err := core.CreateSession(t.Context(), contracts.CreateSession{Name: "Isolated profile"}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(core.storage.ConfigDirectory(), "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var index map[string]json.RawMessage
	if err := json.Unmarshal(raw, &index); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(config.APIKey)) || bytes.Contains(raw, []byte(config.BaseURL)) {
		t.Fatal("provider configuration leaked into the session index")
	}
	for _, key := range []string{"providers", "settings"} {
		if _, ok := index[key]; ok {
			t.Fatalf("index still contains %s", key)
		}
	}
}
