package engine

import (
	"net/http"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

// automationOccurrences walks a schedule the way the scheduler does: each step
// asks for the next occurrence after the previous one, so the walk sees exactly
// the slots the host would fire.
func automationOccurrences(t *testing.T, a contracts.Automation, from, until time.Time) []time.Time {
	t.Helper()
	fires := []time.Time{}
	cursor := from
	for step := 0; ; step++ {
		if step > 4000 {
			t.Fatalf("%s from %v to %v: walk did not terminate", a.Cron, from, until)
		}
		next, err := nextAutomation(a, cursor)
		if err != nil {
			t.Fatalf("%s: %v", a.Cron, err)
		}
		if next.IsZero() || !next.After(cursor) {
			t.Fatalf("%s: occurrence %v does not advance past %v", a.Cron, next, cursor)
		}
		if !next.Before(until) {
			return fires
		}
		fires = append(fires, next)
		cursor = next
	}
}

// TestAutomationWallClockDST pins the wall-clock rules: a wall clock skipped by a
// spring-forward jump still runs that day, and a wall clock repeated by a
// fall-back jump runs once. Every expectation is an absolute instant, so a
// regression to absolute-time matching shows up as a wrong fire count or time.
func TestAutomationWallClockDST(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	// 2026-03-08 02:00 EST jumps to 03:00 EDT; 2026-11-01 02:00 EDT falls back to
	// 01:00 EST.
	springJump := time.Date(2026, 3, 8, 7, 0, 0, 0, time.UTC)
	autumnJump := time.Date(2026, 11, 1, 6, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name     string
		cron     string
		timezone string
		from     time.Time
		until    time.Time
		want     []time.Time
	}{
		{
			name: "spring missing wall minute runs once that day",
			cron: "30 2 * * *", timezone: "America/New_York",
			from:  time.Date(2026, 3, 8, 0, 0, 0, 0, ny),
			until: time.Date(2026, 3, 9, 0, 0, 0, 0, ny),
			want:  []time.Time{springJump},
		},
		{
			name: "spring missing wall minute from the hour before the jump",
			cron: "30 2 * * *", timezone: "America/New_York",
			from:  time.Date(2026, 3, 8, 1, 59, 0, 0, ny),
			until: time.Date(2026, 3, 9, 0, 0, 0, 0, ny),
			want:  []time.Time{springJump},
		},
		{
			name: "spring missing wall minute across a month boundary",
			cron: "30 2 * * *", timezone: "America/New_York",
			from:  time.Date(2026, 3, 31, 23, 0, 0, 0, ny),
			until: time.Date(2026, 4, 2, 0, 0, 0, 0, ny),
			want:  []time.Time{time.Date(2026, 4, 1, 2, 30, 0, 0, ny)},
		},
		{
			name: "fall repeated wall minute runs once",
			cron: "30 1 * * *", timezone: "America/New_York",
			from:  time.Date(2026, 11, 1, 0, 0, 0, 0, ny),
			until: time.Date(2026, 11, 2, 0, 0, 0, 0, ny),
			want:  []time.Time{time.Date(2026, 11, 1, 1, 30, 0, 0, ny)},
		},
		{
			name: "fall repeated wall minute is not served again after a restart",
			cron: "30 1 * * *", timezone: "America/New_York",
			// Restarted inside the repeated hour: the slot already ran in its first
			// occurrence, before the jump.
			from:  time.Date(2026, 11, 1, 6, 45, 0, 0, time.UTC),
			until: time.Date(2026, 11, 2, 12, 0, 0, 0, ny),
			want:  []time.Time{time.Date(2026, 11, 2, 1, 30, 0, 0, ny)},
		},
		{
			name: "minute schedule after restart during the repeated hour",
			cron: "* * * * *", timezone: "America/New_York",
			from:  autumnJump.Add(10 * time.Minute),
			until: autumnJump.Add(61 * time.Minute),
			want:  []time.Time{autumnJump.Add(time.Hour)},
		},
		{
			name: "minute schedule after restart during a half hour rollback",
			cron: "* * * * *", timezone: "Australia/Lord_Howe",
			from:  time.Date(2026, 4, 4, 15, 5, 0, 0, time.UTC),
			until: time.Date(2026, 4, 4, 15, 31, 0, 0, time.UTC),
			want:  []time.Time{time.Date(2026, 4, 4, 15, 30, 0, 0, time.UTC)},
		},
		{
			name: "fall repeated hour does not duplicate quarter slots",
			cron: "*/15 * * * *", timezone: "America/New_York",
			from:  autumnJump.Add(-70 * time.Minute),
			until: autumnJump.Add(90 * time.Minute),
			want: []time.Time{
				autumnJump.Add(-60 * time.Minute), autumnJump.Add(-45 * time.Minute),
				autumnJump.Add(-30 * time.Minute), autumnJump.Add(-15 * time.Minute),
				autumnJump.Add(60 * time.Minute), autumnJump.Add(75 * time.Minute),
			},
		},
		{
			name: "fall repeated wall minute uses its first reading in every zone",
			cron: "30 2 * * *", timezone: "Europe/Berlin",
			// 2026-10-25 03:00 CEST falls back to 02:00 CET: 02:30 happens twice,
			// and the earlier (CEST) reading is the one that runs.
			from:  time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC),
			until: time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC),
			want:  []time.Time{time.Date(2026, 10, 25, 0, 30, 0, 0, time.UTC)},
		},
		{
			name: "zone without daylight saving time is unchanged",
			cron: "0 9 * * *", timezone: "Asia/Shanghai",
			from:  time.Date(2026, 3, 8, 0, 0, 0, 0, time.UTC),
			until: time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC),
			want: []time.Time{
				time.Date(2026, 3, 8, 9, 0, 0, 0, shanghai),
				time.Date(2026, 3, 9, 9, 0, 0, 0, shanghai),
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			job := contracts.Automation{Mode: "cron", Cron: tc.cron, Timezone: tc.timezone, Enabled: true}
			got := automationOccurrences(t, job, tc.from, tc.until)
			if len(got) != len(tc.want) {
				t.Fatalf("%s: fires %v, want %v", tc.cron, got, tc.want)
			}
			served := map[string]bool{}
			for i := range got {
				if !got[i].Equal(tc.want[i]) {
					t.Fatalf("%s: fire %d is %v, want %v", tc.cron, i, got[i], tc.want[i])
				}
				// One run per wall clock minute is the fall-back invariant.
				wall := got[i].In(tc.want[i].Location()).Format("2006-01-02 15:04")
				if served[wall] {
					t.Fatalf("%s: wall clock %s was served twice", tc.cron, wall)
				}
				served[wall] = true
			}
		})
	}
	t.Run("spring fire happens at the jump, not before it", func(t *testing.T) {
		job := contracts.Automation{Mode: "cron", Cron: "30 2 * * *", Timezone: "America/New_York", Enabled: true}
		next, err := nextAutomation(job, time.Date(2026, 3, 8, 0, 0, 0, 0, ny))
		if err != nil {
			t.Fatal(err)
		}
		if next.Before(springJump) {
			t.Fatalf("missing wall minute resolved to %v, before the jump at %v", next, springJump)
		}
		if day := next.In(ny).Format("2006-01-02"); day != "2026-03-08" {
			t.Fatalf("spring fire moved to %s", day)
		}
	})
	t.Run("fall fire happens before the repeated hour", func(t *testing.T) {
		job := contracts.Automation{Mode: "cron", Cron: "30 1 * * *", Timezone: "America/New_York", Enabled: true}
		next, err := nextAutomation(job, time.Date(2026, 11, 1, 0, 0, 0, 0, ny))
		if err != nil {
			t.Fatal(err)
		}
		if next.After(autumnJump) {
			t.Fatalf("repeated wall minute resolved to %v, after the jump at %v", next, autumnJump)
		}
	})
}

func TestAutomationCronUsesDefinitionTimezone(t *testing.T) {
	for _, prefix := range []string{"TZ=UTC", "CRON_TZ=UTC"} {
		t.Run(prefix, func(t *testing.T) {
			job := contracts.Automation{Mode: "cron", Cron: prefix + " 0 9 * * *", Timezone: "Asia/Shanghai", Enabled: true}
			if _, err := nextAutomation(job, time.Now()); err == nil {
				t.Fatal("accepted a second timezone in a five-field expression")
			}
		})
	}
}

// TestAutomationFallBackSlotRunsOnce covers the trigger-path guard: a due slot
// whose wall clock minute already has a run is skipped, while a different slot
// still runs.
func TestAutomationFallBackSlotRunsOnce(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = subagentRequest(t, r)
		goalResponse(w, model.Chat, "Done", nil, true)
	}))
	job := createTestAutomation(t, core, "cron")
	// 2026-11-01 01:30 is repeated by the fall-back transition; this is its first
	// occurrence, well in the past of the running test.
	slot := time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC)
	core.mu.Lock()
	core.state.Automations[0].Cron, core.state.Automations[0].Timezone = "30 1 * * *", "America/New_York"
	core.state.Automations[0].NextAt = slot
	core.state.AutomationRuns = []contracts.AutomationRun{{ID: "automation-run-first", AutomationID: job.ID, Status: "completed", StartedAt: slot}}
	core.mu.Unlock()
	// The scheduler reaches the fire path through its own command transaction;
	// "automation.fire" is not a public command.
	core.fireDueAutomations(time.Now())
	state, _ := core.Snapshot(t.Context())
	if len(state.AutomationRuns) != 1 {
		t.Fatalf("repeated wall clock ran again: %+v", state.AutomationRuns)
	}
	if want := time.Date(2026, 11, 2, 6, 30, 0, 0, time.UTC); !state.Automations[0].NextAt.Equal(want) {
		t.Fatalf("skipped slot left next at %v, want %v", state.Automations[0].NextAt, want)
	}
	// A run from a different wall clock minute must not block the slot.
	core.mu.Lock()
	core.state.AutomationRuns[0].StartedAt = time.Date(2026, 11, 1, 4, 30, 0, 0, time.UTC)
	core.mu.Unlock()
	core.fireDueAutomations(time.Now())
	waitIdle(t, core)
	core.automationTick(time.Now())
	state, _ = core.Snapshot(t.Context())
	if len(state.AutomationRuns) != 2 {
		t.Fatalf("unrelated run suppressed the slot: %+v", state.AutomationRuns)
	}
}
