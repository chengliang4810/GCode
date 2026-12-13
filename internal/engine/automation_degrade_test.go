package engine

import (
	"context"
	"net/http"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

// TestAutomationBadDefinitionDoesNotBlockOpen is the startup contract: an
// unusable definition is kept, disabled and reported, and the rest still runs.
func TestAutomationBadDefinitionDoesNotBlockOpen(t *testing.T) {
	home := t.TempDir()
	store, err := storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionFixture(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	core.mu.Lock()
	core.state.Automations = []contracts.Automation{
		{ID: "bad-cron", Name: "Bad cron", Prompt: "Reply with Done", ModelID: "goal/model", Mode: "cron", Cron: "oops", Timezone: "Asia/Shanghai", Enabled: true},
		{ID: "bad-zone", Name: "Bad zone", Prompt: "Reply with Done", ModelID: "goal/model", Mode: "cron", Cron: "0 9 * * *", Timezone: "No/Zone", Enabled: true},
		{ID: "bad-interval", Name: "Bad interval", Prompt: "Reply with Done", ModelID: "goal/model", Mode: "interval", IntervalSeconds: 5, Enabled: true},
		// A future NextAt must not hide the definition from validation either.
		{ID: "bad-cron-armed", Name: "Bad cron armed", Prompt: "Reply with Done", ModelID: "goal/model", Mode: "cron", Cron: "0 9 31 2 *", Timezone: "UTC", Enabled: true, NextAt: now.Add(24 * time.Hour)},
		{ID: "good", Name: "Good", Prompt: "Reply with Done", ModelID: "goal/model", Mode: "cron", Cron: "0 9 * * *", Timezone: "Asia/Shanghai", Enabled: true, NextAt: now.Add(-24 * time.Hour)},
	}
	core.mu.Unlock()
	if err = core.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := openExecutionFixture(t, Options{Storage: store})
	if err != nil {
		t.Fatalf("one bad definition stopped the host: %v", err)
	}
	defer reopened.Close()
	state, err := reopened.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Automations) != 5 {
		t.Fatalf("definitions were dropped: %+v", state.Automations)
	}
	for _, a := range state.Automations {
		if a.ID == "good" {
			if !a.Enabled || !a.NextAt.After(now) {
				t.Fatalf("good definition was not scheduled: %+v", a)
			}
			if a.NextAt.In(time.UTC).Hour() != 1 {
				t.Fatalf("good definition scheduled at %v, want 09:00 Asia/Shanghai", a.NextAt)
			}
			continue
		}
		if a.Enabled || !a.NextAt.IsZero() {
			t.Fatalf("%s was not disabled: %+v", a.ID, a)
		}
	}
}

// TestAutomationRuntimeScheduleErrorDegrades covers the scheduler loop: a
// definition that becomes unusable while the host runs is parked, not fatal.
func TestAutomationRuntimeScheduleErrorDegrades(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = subagentRequest(t, r)
		goalResponse(w, model.Chat, "Done", nil, true)
	})
	t.Run("settlement", func(t *testing.T) {
		core, _ := goalTestCore(t, model.Chat, handler)
		job := createTestAutomation(t, core, "interval")
		now := time.Now()
		started := now.Add(-time.Minute)
		core.mu.Lock()
		core.state.Automations[0].IntervalSeconds = 5
		core.state.AutomationRuns = []contracts.AutomationRun{{ID: "automation-run-bad", AutomationID: job.ID, SessionID: "session", Status: "running", StartedAt: started}}
		core.state.Runs = []contracts.Run{{ID: "run-bad", SessionID: "session", RequestID: "automation-run-bad", Status: "completed", StartedAt: started, FinishedAt: &now}}
		core.settleRunAutomationLocked(&core.state.Runs[0])
		core.mu.Unlock()
		state, _ := core.Snapshot(t.Context())
		if state.AutomationRuns[0].Status != "completed" {
			t.Fatalf("settlement stopped at %+v", state.AutomationRuns[0])
		}
		if state.Automations[0].Enabled || !state.Automations[0].NextAt.IsZero() {
			t.Fatalf("unusable interval stayed scheduled: %+v", state.Automations[0])
		}
	})
	t.Run("fire", func(t *testing.T) {
		core, _ := goalTestCore(t, model.Chat, handler)
		_ = createTestAutomation(t, core, "cron")
		core.mu.Lock()
		core.state.Automations[0].Cron = "oops"
		core.state.Automations[0].NextAt = time.Now().Add(-time.Minute)
		core.mu.Unlock()
		core.fireDueAutomations(time.Now())
		waitIdle(t, core)
		state, _ := core.Snapshot(t.Context())
		if state.Automations[0].Enabled || !state.Automations[0].NextAt.IsZero() {
			t.Fatalf("unusable cron stayed scheduled: %+v", state.Automations[0])
		}
		// The accepted attempt is still recorded rather than lost.
		if len(state.AutomationRuns) != 1 {
			t.Fatalf("attempt history lost: %+v", state.AutomationRuns)
		}
	})
}
