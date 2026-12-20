package appusage

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"gcode/internal/accounting"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestLedgerFollowsRequestOwnerAcrossForkAndDeletion(t *testing.T) {
	now := time.Now()
	attempts := accounting.Attempts{
		"a": {
			{TurnID: "first", CreatedAt: now, ProviderID: "p", ModelID: "m", Usage: model.Usage{Known: true, Input: 20, Output: 5}, Cost: model.Cost{Amount: .25}, ToolCount: 2},
			{TurnID: "first", CreatedAt: now, ProviderID: "p", ModelID: "m", Usage: model.Usage{Known: true, Input: 50, Output: 10}, Cost: model.Cost{Amount: .50}},
			{CreatedAt: now, ProviderID: "p", ModelID: "title", Usage: model.Usage{Known: true, Input: 5}, Cost: model.Cost{Amount: .125}},
		},
		"fork": {
			{TurnID: "next", CreatedAt: now, ProviderID: "q", ModelID: "m", Usage: model.Usage{Known: true, Input: 10}, Cost: model.Cost{Amount: .125}},
		},
	}
	state := contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "a"}, {ID: "fork"}},
		Runs:     []contracts.Run{{ID: "first", SessionID: "a", Status: "completed", DurationMS: 1250, Error: "sensitive-error"}, {ID: "next", SessionID: "fork", Status: "running", DurationMS: 3000}},
		Messages: map[string][]contracts.Message{
			"fork": {{TurnID: "first", Role: "assistant", Usage: contracts.Usage{InputTokens: 20, OutputTokens: 5}, Blocks: []contracts.Block{{Text: "sensitive-content"}}}},
		},
	}
	var l Ledger
	loaded := func(string) bool { return true }
	if !l.Refresh(&state, attempts, loaded, []string{"a", "fork"}) || l.Refresh(&state, attempts, loaded, []string{"fork", "a"}) {
		t.Fatal("ledger missed an edit or invalidated unchanged records")
	}
	r := l.Report(now)
	if r.Summary.Total != 100 || r.Summary.Cost.Amount != 1 || r.Summary.LongestSessionMS != 1250 || r.Days[Date(now)].Turns != 2 || r.Days[Date(now)].Tools != 2 {
		t.Fatal(r)
	}
	data, err := json.Marshal(l)
	if err != nil || bytes.Contains(data, []byte("sensitive")) || bytes.Contains(data, []byte("first")) {
		t.Fatalf("ledger stored payload: %v %s", err, data)
	}
	delete(attempts, "a")
	if l.Refresh(&state, attempts, func(id string) bool { return id == "fork" }, []string{"a", "fork"}) {
		t.Fatal("unloaded history changed")
	}
	state.Sessions = state.Sessions[1:]
	if !l.Refresh(&state, attempts, loaded, nil) || len(l) != 1 || l.Report(now).Summary.Total != 10 {
		t.Fatal("deleted session retained its usage")
	}
}
