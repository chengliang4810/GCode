package appusage

import (
	"bytes"
	"encoding/json"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"testing"
	"time"
)

func TestLedgerFollowsRequestOwnerAcrossForkAndDeletion(t *testing.T) {
	now := time.Now()
	state := contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "a"}, {ID: "fork"}},
		ModelRequests: []contracts.ModelRequest{
			{SessionID: "a", TurnID: "first", CreatedAt: now, ProviderID: "p", ModelID: "m", Usage: model.Usage{Known: true, Input: 20, Output: 5}, Cost: model.Cost{Amount: .25}, ToolCount: 2},
			{SessionID: "a", TurnID: "first", CreatedAt: now, ProviderID: "p", ModelID: "m", Usage: model.Usage{Known: true, Input: 50, Output: 10}, Cost: model.Cost{Amount: .50}},
			{SessionID: "a", CreatedAt: now, ProviderID: "p", ModelID: "title", Usage: model.Usage{Known: true, Input: 5}, Cost: model.Cost{Amount: .125}},
			{SessionID: "fork", TurnID: "next", CreatedAt: now, ProviderID: "q", ModelID: "m", Usage: model.Usage{Known: true, Input: 10}, Cost: model.Cost{Amount: .125}},
		},
		Runs: []contracts.Run{{ID: "first", SessionID: "a", Status: "completed", DurationMS: 1250, Error: "sensitive-error"}, {ID: "next", SessionID: "fork", Status: "running", DurationMS: 3000}},
		Messages: map[string][]contracts.Message{
			"fork": {{TurnID: "first", Role: "assistant", Usage: contracts.Usage{InputTokens: 20, OutputTokens: 5}, Blocks: []contracts.Block{{Text: "sensitive-content"}}}},
		},
	}
	var l Ledger
	loaded := func(string) bool { return true }
	if !l.Refresh(&state, loaded, []string{"a", "fork"}) || l.Refresh(&state, loaded, []string{"fork", "a"}) {
		t.Fatal("ledger missed an edit or invalidated unchanged records")
	}
	r := l.Report(now).Report
	if r.Summary.Total != 100 || r.Summary.Cost.Amount != 1 || r.Summary.LongestSessionMS != 1250 || r.Days[Date(now)].Turns != 2 || r.Days[Date(now)].Tools != 2 {
		t.Fatal(r)
	}
	data, err := json.Marshal(l)
	if err != nil || bytes.Contains(data, []byte("sensitive")) || bytes.Contains(data, []byte("first")) {
		t.Fatalf("ledger stored payload: %v %s", err, data)
	}
	state.ModelRequests = state.ModelRequests[3:]
	if l.Refresh(&state, func(id string) bool { return id == "fork" }, []string{"a", "fork"}) {
		t.Fatal("unloaded history changed")
	}
	state.Sessions = state.Sessions[1:]
	if !l.Refresh(&state, loaded, nil) || len(l) != 1 || l.Report(now).Report.Summary.Total != 10 {
		t.Fatal("deleted session retained its usage")
	}
}
