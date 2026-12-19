package engine

import (
	"context"
	"testing"
	"time"

	"gcode/internal/contracts"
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
		{ID: "bad-cron", Name: "Bad cron", Prompt: "Reply with Done", Cron: "oops", Timezone: "Asia/Shanghai", Enabled: true},
		{ID: "bad-zone", Name: "Bad zone", Prompt: "Reply with Done", Cron: "0 9 * * *", Timezone: "No/Zone", Enabled: true},
		// A future NextAt must not hide the definition from validation either.
		{ID: "bad-cron-armed", Name: "Bad cron armed", Prompt: "Reply with Done", Cron: "0 9 31 2 *", Timezone: "UTC", Enabled: true, NextAt: now.Add(24 * time.Hour)},
		{ID: "good", Name: "Good", Prompt: "Reply with Done", Cron: "0 9 * * *", Timezone: "Asia/Shanghai", Enabled: true, NextAt: now.Add(-24 * time.Hour)},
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
	if len(state.Automations) != 4 {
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
