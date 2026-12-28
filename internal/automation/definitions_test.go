package automation

import (
	"context"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func TestAutomationCreationReplayDoesNotResetScheduleOrOverwriteEdits(t *testing.T) {
	now := time.Date(2026, 12, 19, 17, 5, 0, 0, time.UTC)
	var state contracts.Snapshot
	draft := contracts.Automation{ID: contracts.NewID("automation"), Name: " Review ", Prompt: "Check changes", Cron: "0  9 * * *", Enabled: true}
	create := contracts.EditAutomation{Action: contracts.SaveAutomation, Create: true, Automation: &draft}
	if changed, err := Edit(&state, create, now); err != nil || !changed {
		t.Fatalf("create = %t, %v", changed, err)
	}
	job := &state.Automations[0]
	job.LastSessionID, job.Error = "last", "last run failed"
	before := *job
	if changed, err := Edit(&state, create, now.Add(48*time.Hour)); err != nil || changed || len(state.Automations) != 1 || state.Automations[0] != before {
		t.Fatalf("replay changed schedule: %t, %v, %+v", changed, err, state.Automations)
	}
	edit := create.Clone()
	edit.Create, edit.Automation.Name = false, "New name"
	if changed, err := Edit(&state, edit, now); err != nil || !changed {
		t.Fatalf("edit = %t, %v", changed, err)
	}
	if changed, err := Edit(&state, create, now); err == nil || changed || state.Automations[0].Name != "New name" {
		t.Fatalf("stale creation overwrote an edit: %t, %v, %+v", changed, err, state.Automations)
	}
	edit.Automation.ID = contracts.NewID("automation")
	if changed, err := Edit(&state, edit, now); err == nil || changed || len(state.Automations) != 1 {
		t.Fatal("editing a missing task created it")
	}
}

func TestRecoverReschedulesRecurringWithoutRepeatingOneOff(t *testing.T) {
	now := time.Date(2026, 12, 19, 17, 5, 0, 0, time.UTC)
	jobs := []contracts.Automation{
		{ID: "passed", Enabled: true, Once: true, Cron: "0 9 19 12 *", Timezone: "UTC", NextAt: now.Add(-time.Hour)},
		{ID: "pending", Enabled: true, Once: true, Cron: "0 18 19 12 *", Timezone: "UTC", NextAt: now.Add(55 * time.Minute)},
		{ID: "daily", Enabled: true, Cron: "0 9 * * *", Timezone: "UTC", NextAt: now.Add(-time.Hour)},
		{ID: "paused", Cron: "0 9 * * *", Timezone: "UTC", NextAt: now},
	}
	Recover(jobs, now)
	for _, i := range []int{0, 3} {
		if jobs[i].Enabled || !jobs[i].NextAt.IsZero() {
			t.Fatalf("unexpected reschedule: %+v", jobs[i])
		}
	}
	if !jobs[1].Enabled || !jobs[1].NextAt.Equal(now.Add(55*time.Minute)) || !jobs[2].Enabled || !jobs[2].NextAt.Equal(now.Add(15*time.Hour+55*time.Minute)) {
		t.Fatalf("jobs on restart = %+v", jobs)
	}
	if err := Advance(&jobs[1], jobs[1].NextAt); err != nil || jobs[1].Enabled || !jobs[1].NextAt.IsZero() {
		t.Fatalf("job after its only occurrence: %+v %v", jobs[1], err)
	}
}

func TestEarliestSkipsActiveAndRespectsHostLimit(t *testing.T) {
	now := time.Now()
	jobs := []contracts.Automation{
		{ID: "paused", NextAt: now},
		{ID: "busy", NextAt: now, Enabled: true},
		{ID: "later", NextAt: now.Add(2 * time.Hour), Enabled: true},
		{ID: "missing", Enabled: true},
		{ID: "ready", NextAt: now.Add(time.Hour), Enabled: true},
	}
	active := map[string]bool{"busy": true}
	if got := Earliest(jobs, active); got.ID != "ready" {
		t.Fatalf("next = %+v", got)
	}
	active["ready"] = true
	if got := Earliest(jobs, active); got.ID != "later" {
		t.Fatalf("next = %+v", got)
	}
	active["third"] = true
	if got := Earliest(jobs, active); got.ID != "" {
		t.Fatalf("unexpected fourth job = %+v", got)
	}
}

func TestSchedulerWakesOnNewAndRescheduledJob(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	s := New()
	seen := make(chan int, 4)
	done := make(chan struct{})
	var calls int
	next := func() contracts.Automation {
		calls++
		seen <- calls
		switch calls {
		case 1:
			return contracts.Automation{}
		case 2:
			return contracts.Automation{ID: "future", NextAt: time.Now().Add(time.Hour), Enabled: true}
		default:
			return contracts.Automation{ID: "now", NextAt: time.Now(), Enabled: true}
		}
	}
	go func() {
		defer close(done)
		s.Run(ctx, next, func(_ context.Context, job contracts.Automation, now time.Time) error {
			if job.ID != "now" || job.NextAt.After(now) {
				t.Errorf("fired %+v at %v", job, now)
			}
			cancel()
			return nil
		})
	}()
	for i := 1; i <= 3; i++ {
		select {
		case n := <-seen:
			if n != i {
				t.Fatalf("check %d got %d", i, n)
			}
			if i < 3 {
				s.Wake()
			}
		case <-time.After(6 * time.Second):
			t.Fatalf("scheduler stalled at step %d: %v", i, ctx.Err())
		}
	}
	<-done
	if ctx.Err() != context.Canceled {
		t.Fatal(ctx.Err())
	}
}
