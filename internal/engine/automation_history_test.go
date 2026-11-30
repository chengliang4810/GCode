package engine

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func automationRunFixtures(automationID string, count int, status string) []contracts.AutomationRun {
	runs := make([]contracts.AutomationRun, 0, count)
	for i := 0; i < count; i++ {
		runs = append(runs, contracts.AutomationRun{ID: fmt.Sprintf("%s-run-%03d", automationID, i), AutomationID: automationID, Status: status})
	}
	return runs
}

// automationReopenFixture opens an engine on a fixed storage home with one
// provider and one project, so a test can stop and reopen the same data.
func automationReopenFixture(t *testing.T, home string) (*Engine, string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = subagentRequest(t, r)
		goalResponse(w, model.Chat, "Done", nil, true)
	}))
	t.Cleanup(server.Close)
	store, err := storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionFixture(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	if err = core.Execute(context.Background(), contracts.Command{
		Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: model.Provider{
			ID: "goal", Name: "Goal fixture", Protocol: model.Chat, BaseURL: server.URL,
			Models: []model.Model{{ID: "model"}},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if err = core.Execute(context.Background(), contracts.Command{
		Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir()},
	}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return core, state.Projects[0].ID
}

// TestAutomationRunHistoryTrim pins both caps and the rule that a running record
// is never discarded.
func TestAutomationRunHistoryTrim(t *testing.T) {
	t.Run("per definition keeps the newest", func(t *testing.T) {
		runs := automationRunFixtures("job", 250, "completed")
		trimmed := trimAutomationRuns(runs)
		if len(trimmed) != maxAutomationRunsPerDefinition {
			t.Fatalf("kept %d runs, want %d", len(trimmed), maxAutomationRunsPerDefinition)
		}
		if trimmed[0].ID != runs[50].ID || trimmed[len(trimmed)-1].ID != runs[249].ID {
			t.Fatalf("order not preserved: first %s last %s", trimmed[0].ID, trimmed[len(trimmed)-1].ID)
		}
	})
	t.Run("per definition applies independently", func(t *testing.T) {
		runs := append(automationRunFixtures("busy", 250, "completed"), automationRunFixtures("quiet", 10, "completed")...)
		trimmed := trimAutomationRuns(runs)
		counts := map[string]int{}
		for _, r := range trimmed {
			counts[r.AutomationID]++
		}
		if counts["busy"] != maxAutomationRunsPerDefinition || counts["quiet"] != 10 {
			t.Fatalf("unexpected per-definition counts: %+v", counts)
		}
		if len(trimmed) != maxAutomationRunsPerDefinition+10 {
			t.Fatalf("kept %d runs", len(trimmed))
		}
	})
	t.Run("host total keeps the newest", func(t *testing.T) {
		var runs []contracts.AutomationRun
		for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
			runs = append(runs, automationRunFixtures(name, maxAutomationRunsPerDefinition, "completed")...)
		}
		trimmed := trimAutomationRuns(runs)
		if len(trimmed) != maxAutomationRunsTotal {
			t.Fatalf("kept %d runs, want %d", len(trimmed), maxAutomationRunsTotal)
		}
		if trimmed[0].ID != runs[len(runs)-maxAutomationRunsTotal].ID || trimmed[len(trimmed)-1].ID != runs[len(runs)-1].ID {
			t.Fatalf("order not preserved around the total cap: first %s last %s", trimmed[0].ID, trimmed[len(trimmed)-1].ID)
		}
	})
	t.Run("running records survive", func(t *testing.T) {
		// Running records are the five oldest entries of an over-long history.
		var runs []contracts.AutomationRun
		for i := 0; i < 5; i++ {
			runs = append(runs, contracts.AutomationRun{ID: fmt.Sprintf("live-%d", i), AutomationID: "live", Status: "running"})
		}
		for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"} {
			runs = append(runs, automationRunFixtures(name, maxAutomationRunsPerDefinition, "completed")...)
		}
		trimmed := trimAutomationRuns(runs)
		if len(trimmed) != maxAutomationRunsTotal {
			t.Fatalf("kept %d runs, want %d", len(trimmed), maxAutomationRunsTotal)
		}
		live := 0
		for _, r := range trimmed {
			if r.Status == "running" {
				live++
			}
		}
		if live != 5 {
			t.Fatalf("dropped running records: %d remain", live)
		}
		if trimmed[len(trimmed)-1].ID != runs[len(runs)-1].ID {
			t.Fatalf("newest run was dropped")
		}
	})
}

// TestAutomationRunHistoryCapsApply checks the caps on both paths that grow the
// history: appending a run and loading it back.
func TestAutomationRunHistoryCapsApply(t *testing.T) {
	home := t.TempDir()
	core, projectID := automationReopenFixture(t, home)
	core.mu.Lock()
	core.state.Automations = []contracts.Automation{{ID: "capped", Name: "Capped", Prompt: "Reply with Done", ModelID: "goal/model", ProjectID: projectID, Mode: "interval", IntervalSeconds: 60, Enabled: true}}
	core.state.AutomationRuns = automationRunFixtures("capped", maxAutomationRunsPerDefinition, "completed")
	core.mu.Unlock()
	if err := core.Execute(t.Context(), contracts.Command{Kind: "automation.run", ID: "capped"}); err != nil {
		t.Fatal(err)
	}
	waitIdle(t, core)
	core.automationTick(time.Now())
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(state.AutomationRuns) != maxAutomationRunsPerDefinition {
		t.Fatalf("append kept %d runs, want %d", len(state.AutomationRuns), maxAutomationRunsPerDefinition)
	}
	// The oldest finished record went, the new attempt stayed last.
	if state.AutomationRuns[0].ID != "capped-run-001" {
		t.Fatalf("append dropped the wrong end: first %s", state.AutomationRuns[0].ID)
	}
	latest := state.AutomationRuns[len(state.AutomationRuns)-1]
	if latest.Status == "running" || latest.ID == "capped-run-199" || latest.ID == "capped-run-000" {
		t.Fatalf("append did not record the new attempt: %+v", latest)
	}
	// A restart with an over-long history trims it on load.
	core.mu.Lock()
	core.state.AutomationRuns = automationRunFixtures("capped", maxAutomationRunsPerDefinition+20, "completed")
	core.mu.Unlock()
	if err = core.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, _ := automationReopenFixture(t, home)
	defer reopened.Close()
	state, err = reopened.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(state.AutomationRuns) != maxAutomationRunsPerDefinition {
		t.Fatalf("recovery kept %d runs, want %d", len(state.AutomationRuns), maxAutomationRunsPerDefinition)
	}
	if state.AutomationRuns[0].ID != "capped-run-020" || state.AutomationRuns[len(state.AutomationRuns)-1].ID != "capped-run-219" {
		t.Fatalf("recovery kept the wrong window: %s..%s", state.AutomationRuns[0].ID, state.AutomationRuns[len(state.AutomationRuns)-1].ID)
	}
}
