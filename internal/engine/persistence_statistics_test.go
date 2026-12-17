package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func markTurnActive(core *Engine, sessionID string) {
	core.runs[sessionID] = &activeRun{cancel: func() {}}
}

func addProgressMessage(core *Engine, sessionID, text string) {
	core.loadedSessions[sessionID] = true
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
	statsPath := filepath.Join(root, statisticsFile)
	before, err := os.ReadFile(statsPath)
	if err != nil {
		t.Fatalf("initial statistics file missing: %v", err)
	}
	indexData, err := os.ReadFile(filepath.Join(root, "engine.json"))
	if err != nil {
		t.Fatal(err)
	}
	var index struct {
		Snapshot map[string]json.RawMessage `json:"snapshot"`
	}
	if err := json.Unmarshal(indexData, &index); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"metrics", "applicationUsage"} {
		if _, exists := index.Snapshot[field]; exists {
			t.Fatalf("engine.json still embeds statistics field %q", field)
		}
	}

	core.mu.Lock()
	markTurnActive(core, session.ID)
	addProgressMessage(core, session.ID, "partial")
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
		t.Fatal("progress save rewrote engine-statistics.json")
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
		t.Fatal("commit inside an active turn rewrote engine-statistics.json")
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
	var stats persistedStatistics
	if err := json.Unmarshal(settled, &stats); err != nil {
		t.Fatal(err)
	}
	if _, exists := stats.Metrics[session.ID]; !exists {
		t.Fatalf("settlement statistics omitted conversation %s", session.ID)
	}
	if stats.ApplicationUsage == nil || len(stats.ApplicationUsage.Records[session.ID]) == 0 {
		t.Fatalf("settlement usage ledger omitted conversation %s", session.ID)
	}
}

func TestLegacyEmbeddedStatisticsUpgradeToDedicatedFile(t *testing.T) {
	home := t.TempDir()
	core := openStorageTestCore(t, home)
	core.mu.Lock()
	session := newTestSession(t, core, "", "legacy statistics")
	core.loadedSessions[session.ID] = true
	core.state.Messages[session.ID] = []contracts.Message{{
		ID: "reply", SessionID: session.ID, TurnID: "turn", Role: "assistant", CreatedAt: time.Now(),
		Usage:  contracts.Usage{InputTokens: 12, OutputTokens: 3},
		Blocks: []contracts.Block{{ID: "text", Kind: "text", Text: "hello"}},
	}}
	core.state.ModelRequests = append(core.state.ModelRequests, contracts.ModelRequest{
		ID: "request", SessionID: session.ID, TurnID: "turn", ProviderID: "p", ProviderName: "Provider", ModelID: "m",
		Usage: model.Usage{Known: true, Input: 12, Output: 3},
	})
	if err := core.persistLocked(session.ID); err != nil {
		core.mu.Unlock()
		t.Fatal(err)
	}
	core.mu.Unlock()
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}

	root := filepath.Join(home, ".gcode")
	statsPath := filepath.Join(root, statisticsFile)
	statsData, err := os.ReadFile(statsPath)
	if err != nil {
		t.Fatal(err)
	}
	var stats map[string]json.RawMessage
	if err := json.Unmarshal(statsData, &stats); err != nil {
		t.Fatal(err)
	}
	indexPath := filepath.Join(root, "engine.json")
	indexData, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	var index map[string]json.RawMessage
	if err := json.Unmarshal(indexData, &index); err != nil {
		t.Fatal(err)
	}
	var snapshot map[string]json.RawMessage
	if err := json.Unmarshal(index["snapshot"], &snapshot); err != nil {
		t.Fatal(err)
	}
	snapshot["metrics"] = stats["metrics"]
	snapshot["applicationUsage"] = stats["applicationUsage"]
	encodedSnapshot, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	index["snapshot"] = encodedSnapshot
	encodedIndex, err := json.Marshal(index)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(indexPath, encodedIndex, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(statsPath); err != nil {
		t.Fatal(err)
	}

	reopened := openStorageTestCore(t, home)
	defer reopened.Close()
	if got := reopened.state.Metrics[session.ID].Total.Totals.Input; got != 12 {
		t.Fatalf("legacy metrics not restored: %d", got)
	}
	if reopened.state.ApplicationUsage == nil || reopened.state.ApplicationUsage.Report.Summary.Total != 15 {
		t.Fatalf("legacy application usage not restored: %+v", reopened.state.ApplicationUsage)
	}
	if _, err := os.Stat(statsPath); err != nil {
		t.Fatalf("startup did not write the dedicated statistics file: %v", err)
	}
}
