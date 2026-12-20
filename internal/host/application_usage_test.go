package host

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"gcode/internal/appusage"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestApplicationUsageRollsBackWithoutReopeningOtherSessions(t *testing.T) {
	home := t.TempDir()
	a, b := seedViewedConversations(t, home)
	core := openStorageTestCore(t, home)
	defer core.Close()
	if _, err := core.Snapshot(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	defer core.mu.Unlock()
	journal := &core.journal
	if err := journal.EnsureLoaded(a); err != nil {
		t.Fatal(err)
	}
	if journal.Transcripts.Loaded(b) {
		t.Fatal("unrelated conversation was loaded")
	}
	now := time.Now()
	total := func() int64 { return journal.Usage.Report(now).Report.Summary.Total }
	if got := total(); got != 10 {
		t.Fatalf("initial total=%d", got)
	}
	before := journal.Checkpoint()
	core.state.ModelRequests = append(core.state.ModelRequests, contracts.ModelRequest{SessionID: a, CreatedAt: now, Usage: model.Usage{Input: 35}})
	journal.MarkDirty(a)
	core.refreshStatisticsLocked()
	if got := total(); got != 45 {
		t.Fatalf("incremental total=%d", got)
	}
	journal.Rollback(before)
	if got := total(); got != 10 || journal.Transcripts.Loaded(b) {
		t.Fatalf("rolled-back total=%d", got)
	}
	if journal.Usage.Refresh(&core.state, journal.Transcripts.Loaded, []string{a, b}) {
		t.Fatal("unchanged and unloaded data replaced the restored ledger")
	}
}

func TestApplicationUsageReadsOwnedSummaryOnly(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	core.mu.Lock()
	session := newTestSession(t, core, "", "usage")
	at := time.Now().UTC()
	core.state.ModelRequests = append(core.state.ModelRequests, contracts.ModelRequest{SessionID: session.ID, CreatedAt: at, ProviderID: "provider", ModelID: "model", TurnID: "private-run", Usage: model.Usage{Known: true, Input: 42}, Cost: model.Cost{Amount: .42}})
	core.mu.Unlock()
	storeTestMessage(t, core, session.ID, "sensitive-input")
	read := func() contracts.ApplicationUsage {
		usage, err := core.ReadApplicationUsage(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return usage
	}
	report := read()
	key := appusage.Date(at.Local())
	if report.Report.Summary.Total != 42 || report.Report.Summary.Cost.Amount != .42 {
		t.Fatal(report)
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"private-run", "sensitive-input", session.ID, "records", "requests"} {
		if bytes.Contains(data, []byte(value)) {
			t.Fatalf("usage exposed %q", value)
		}
	}
	delete(report.Report.Days[key].Models, "provider/model")
	if got := read().Report.Days[key].Models["provider/model"]; got.Tokens != 42 || got.Cost.Amount != .42 {
		t.Fatal("reader mutated saved report")
	}
}
