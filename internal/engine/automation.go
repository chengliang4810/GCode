package engine

import (
	"context"
	"errors"
	"fmt"
	"gcode/internal/applog"
	"gcode/internal/contracts"
	registry "gcode/internal/providers"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/robfig/cron/v3"
)

func nextAutomation(a contracts.Automation, now time.Time) (time.Time, error) {
	if !a.Enabled || a.Mode == "manual" {
		return time.Time{}, nil
	}
	if a.Mode == "interval" {
		if a.IntervalSeconds < 60 || a.IntervalSeconds > 366*24*3600 {
			return time.Time{}, errors.New("interval must be between 60 seconds and 366 days")
		}
		return now.Add(time.Duration(a.IntervalSeconds) * time.Second), nil
	}
	if a.Mode != "cron" {
		return time.Time{}, errors.New("unknown schedule mode")
	}
	return nextCronAutomation(a, now)
}

// degradeAutomationLocked parks a definition whose schedule cannot be resolved.
// The job stays visible and editable, but NextAt is cleared and it is disabled:
// one unusable cron, timezone or interval must never stop the host or the
// scheduler loop.
func (e *Engine) degradeAutomationLocked(a *contracts.Automation, err error) {
	applog.Printf(applog.Automation, a.ID, "automation %s (%s) disabled: %v", a.ID, a.Name, err)
	a.Enabled, a.NextAt = false, time.Time{}
}

// automationSlotTakenLocked reports whether the due cron slot already has a run.
// A fall back repeats a wall clock an hour later: the instants differ but the
// scheduled minute is the same, and it must not run twice. Interval schedules
// derive NextAt from completion instead, so they are exempt.
func (e *Engine) automationSlotTakenLocked(a contracts.Automation, due time.Time) bool {
	if a.Mode != "cron" {
		return false
	}
	loc, err := time.LoadLocation(a.Timezone)
	if err != nil {
		return false
	}
	slot := due.In(loc).Format("2006-01-02 15:04")
	for i := len(e.state.AutomationRuns) - 1; i >= 0; i-- {
		r := e.state.AutomationRuns[i]
		if r.AutomationID == a.ID {
			return r.Status != "running" && r.StartedAt.In(loc).Format("2006-01-02 15:04") == slot
		}
	}
	return false
}

func (e *Engine) automationIndex(id string) int {
	return slices.IndexFunc(e.state.Automations, func(a contracts.Automation) bool { return a.ID == id })
}

func (e *Engine) automationBusy(id string) bool {
	for _, index := range e.activeAutomationIndexes() {
		if e.state.AutomationRuns[index].AutomationID == id {
			return true
		}
	}
	return false
}

// Accepted attempts append; settlement only transitions a running attempt to a
// terminal state. Replacements/deletions/transaction rollback invalidate source
// identity. Historical attempts never need a per-second clone or rescan.
func (e *Engine) activeAutomationIndexes() []int {
	p := &e.performance
	var source *contracts.AutomationRun
	if len(e.state.AutomationRuns) > 0 {
		source = &e.state.AutomationRuns[0]
	}
	start := p.automationCount
	if source != p.automationSource || len(e.state.AutomationRuns) < start {
		start = 0
		p.automationActive = nil
	}
	for i := start; i < len(e.state.AutomationRuns); i++ {
		if e.state.AutomationRuns[i].Status == "running" {
			p.automationActive = append(p.automationActive, i)
		}
	}
	p.automationSource, p.automationCount = source, len(e.state.AutomationRuns)
	p.automationActive = slices.DeleteFunc(p.automationActive, func(index int) bool { return e.state.AutomationRuns[index].Status != "running" })
	return p.automationActive
}

// The automation paths publish one event each, but the sections those events
// change depend on the branch: saving, pausing or deleting a definition only
// rewrites the definitions and their run history, firing one also creates a
// session, a queued message and a run, and settlement only rewrites a history
// record plus an interval re-arm. Each site therefore names its own kind; the
// kind is what carries the domain set to subscribers (see patch.go).

func (e *Engine) editAutomationLocked(command contracts.EditAutomation) error {
	i := e.automationIndex(command.ID)
	switch command.Action {
	case contracts.SaveAutomation:
		a := *command.Automation
		a.Name, a.Prompt = strings.TrimSpace(a.Name), strings.TrimSpace(a.Prompt)
		if a.Name == "" || a.Prompt == "" {
			return errors.New("name and prompt are required")
		}
		if _, _, err := registry.Resolve(e.providers, a.ModelID); err != nil {
			return err
		}
		if a.TargetSessionID != "" {
			target := e.state.SessionIndex(a.TargetSessionID)
			if target < 0 || e.state.Sessions[target].Archived || e.state.Sessions[target].ManagedExecution() {
				return errors.New("target session is unavailable")
			}
			a.ProjectID, a.Continuous = e.state.Sessions[target].ProjectID, true
		}
		if a.ProjectID != "" && !slices.ContainsFunc(e.state.Projects, func(p contracts.Project) bool { return p.ID == a.ProjectID }) {
			return errors.New("project not found")
		}
		if a.Timezone == "" {
			a.Timezone = "Asia/Shanghai"
		}
		// Validate disabled definitions too, before they can be resumed.
		valid := a
		valid.Enabled = true
		if _, err := nextAutomation(valid, time.Now()); err != nil {
			return err
		}
		i = e.automationIndex(a.ID)
		if i >= 0 && e.automationBusy(a.ID) {
			return errors.New("stop the automation before editing it")
		}
		if i < 0 {
			if a.ID != "" {
				return errors.New("automation not found")
			}
			a.ID, a.CreatedAt = contracts.NewID("automation"), time.Now()
			a.SessionID = ""
		} else {
			previous := e.state.Automations[i]
			a.CreatedAt, a.SessionID = previous.CreatedAt, previous.SessionID
			if previous.TargetSessionID != a.TargetSessionID || previous.ProjectID != a.ProjectID {
				a.SessionID = ""
			}
		}
		if a.TargetSessionID != "" {
			a.SessionID = a.TargetSessionID
		}
		a.NextAt, _ = nextAutomation(a, time.Now())
		if i < 0 {
			e.state.Automations = append(e.state.Automations, a)
		} else {
			e.state.Automations[i] = a
		}
	case contracts.ToggleAutomation:
		if i < 0 {
			return errors.New("automation not found")
		}
		a := &e.state.Automations[i]
		a.Enabled = command.Enabled
		next, err := nextAutomation(*a, time.Now())
		if err != nil {
			return err
		}
		a.NextAt = next
	case contracts.DeleteAutomation:
		if i < 0 {
			return errors.New("automation not found")
		}
		if e.automationBusy(command.ID) {
			return errors.New("pause the automation and wait for it to stop before deleting it")
		}
		e.state.Automations = slices.Delete(e.state.Automations, i, i+1)
		e.state.AutomationRuns = slices.DeleteFunc(e.state.AutomationRuns, func(r contracts.AutomationRun) bool { return r.AutomationID == command.ID })
	default:
		return errors.New("unknown automation command")
	}
	if err := e.persistLocked(); err != nil {
		return err
	}
	// Cancellation is a side effect, performed only after the pause is durable.
	if command.Action == contracts.ToggleAutomation && !command.Enabled {
		for _, r := range e.state.AutomationRuns {
			if r.AutomationID == command.ID && r.Status == "running" {
				if run := e.runs[r.SessionID]; run != nil && slices.ContainsFunc(e.state.Runs, func(record contracts.Run) bool {
					return record.ID == run.id && record.RequestID == r.ID
				}) {
					run.Stop()
				}
			}
		}
	}
	// A saved, paused or deleted definition only rewrites the definition list and
	// its run history; the fire path returns above with its own wider kind.
	e.publishLocked(contracts.Event{Kind: contracts.EventAutomationDefinitionsChanged})
	return nil
}

func (e *Engine) fireAutomationLocked(i int, now time.Time) error {
	a := e.state.Automations[i]
	if e.automationBusy(a.ID) {
		return errors.New("automation is already running")
	}
	active := len(e.activeAutomationIndexes())
	if active >= 3 {
		return errors.New("automation concurrency limit reached")
	}
	var preparationErr error
	if a.Continuous && a.SessionID != "" {
		si := e.state.SessionIndex(a.SessionID)
		if si < 0 || e.state.Sessions[si].Archived {
			preparationErr = errors.New("automation session is unavailable")
		} else if e.runs[a.SessionID] != nil {
			return errors.New("automation session is busy")
		} else if !e.journal.Transcripts.Loaded(a.SessionID) {
			// Slash commands inspect the goal before ordinary message admission.
			preparationErr = e.journal.EnsureLoaded(a.SessionID)
		}
	}
	r := contracts.AutomationRun{ID: contracts.NewID("automation-run"), AutomationID: a.ID, Status: "running", StartedAt: now}
	if !a.Continuous || a.SessionID == "" {
		session, err := e.newSessionLocked(a.ProjectID, a.Name, "")
		preparationErr = err
		if err == nil {
			a.SessionID = session.ID
		}
	}
	r.SessionID = a.SessionID
	if a.Once {
		a.Enabled = false
	}
	next, nextErr := nextAutomation(a, now)
	if nextErr != nil {
		// The definition was due but can no longer be scheduled: still record the
		// accepted attempt, then park the definition instead of failing the tick.
		e.degradeAutomationLocked(&a, nextErr)
	} else if a.Mode == "interval" {
		// Interval schedules wait for completion, not for a fixed instant.
		a.NextAt = time.Time{}
	} else {
		a.NextAt = next
	}
	e.state.Automations[i] = a
	// The appended record is running, so trimming never drops it: it stays last.
	e.state.AutomationRuns = trimAutomationRuns(append(e.state.AutomationRuns, r))
	// startLocked persists the accepted run and schedule together before launching
	// the model worker. A restart never replays an accepted prompt.
	err := preparationErr
	if err == nil {
		err = e.sendLocked(contracts.SendRequest{SessionID: r.SessionID, ProjectID: a.ProjectID, Text: a.Prompt, ModelID: a.ModelID, ReasoningLevel: a.ReasoningLevel, RequestID: r.ID})
	}
	if err != nil || e.runs[r.SessionID] == nil {
		// A synchronous command (for example /goal clear) has no worker to
		// settle the attempt. The running row survived trimming at the tail.
		attempt := &e.state.AutomationRuns[len(e.state.AutomationRuns)-1]
		attempt.Status = contracts.RunStatusCompleted
		if err != nil {
			attempt.Status, attempt.Error = contracts.RunStatusFailed, err.Error()
		}
		e.finishAutomationLocked(attempt, time.Now())
		if saveErr := e.persistLocked(r.SessionID); saveErr != nil {
			return saveErr
		}
	}
	// An accepted attempt also created its session, queue slot and run, and this
	// is the only frame the fire path sends: the kind names all of them. The
	// session is the event session, so the frame can address that one row (and
	// that one body) instead of shipping every conversation's row.
	e.publishLocked(contracts.Event{Kind: contracts.EventAutomationDue, SessionID: r.SessionID})
	// Execution failures are stored in history rather than erasing the attempt.
	return nil
}

// recoverAutomationsLocked settles runs the previous host left running, bounds
// the retained history and re-arms schedules that are missing or overdue.
//
// It skips slots missed while the host was offline, and it never fails on a bad
// definition: an unusable cron, timezone or interval is reported and disabled
// in place, so one bad job cannot stop the host from starting. The error result
// stays for the caller's shape; only a degraded definition is reported here.
func (e *Engine) recoverAutomationsLocked(now time.Time) error {
	for i := range e.state.AutomationRuns {
		r := &e.state.AutomationRuns[i]
		if r.Status == "running" {
			r.Status, r.Error, r.FinishedAt = "interrupted", "Host stopped during execution", now
			for _, run := range e.state.Runs {
				if run.RequestID == r.ID && run.Status != "running" {
					r.Status, r.Error = run.Status, run.Error
					if run.FinishedAt != nil {
						r.FinishedAt = *run.FinishedAt
					}
					break
				}
			}
		}
	}
	e.state.AutomationRuns = trimAutomationRuns(e.state.AutomationRuns)
	for i := range e.state.Automations {
		a := &e.state.Automations[i]
		if !a.Enabled || a.Mode == "manual" {
			// Nothing to arm. A stale slot would only advertise a time that never
			// fires, so clear it like the previous host did.
			if !a.NextAt.IsZero() && !a.NextAt.After(now) {
				a.NextAt = time.Time{}
			}
			continue
		}
		next, err := nextAutomation(*a, now)
		if err != nil {
			// Validate every armed definition, not only the overdue ones, so an
			// unusable schedule is reported at startup instead of at fire time.
			e.degradeAutomationLocked(a, err)
			continue
		}
		if a.NextAt.IsZero() || !a.NextAt.After(now) {
			a.NextAt = next
		}
	}
	return nil
}

func (e *Engine) finishAutomationLocked(attempt *contracts.AutomationRun, at time.Time) {
	attempt.FinishedAt = at
	i := e.automationIndex(attempt.AutomationID)
	if i < 0 || e.state.Automations[i].Mode != "interval" {
		return
	}
	job := &e.state.Automations[i]
	if next, err := nextAutomation(*job, at); err != nil {
		e.degradeAutomationLocked(job, err)
	} else {
		job.NextAt = next
	}
}

// Commit the attempt and interval deadline with their owning run. Waiting for
// a scheduler tick would let session eviction erase the error, or deletion
// remove the only record that could release the automation's concurrency slot.
func (e *Engine) settleRunAutomationLocked(run *contracts.Run) *contracts.AutomationRun {
	if run.RequestID == "" || run.FinishedAt == nil {
		return nil
	}
	for _, i := range e.activeAutomationIndexes() {
		attempt := &e.state.AutomationRuns[i]
		if attempt.ID == run.RequestID && attempt.SessionID == run.SessionID {
			attempt.Status, attempt.Error = run.Status, run.Error
			e.finishAutomationLocked(attempt, *run.FinishedAt)
			return attempt
		}
	}
	return nil
}

func (e *Engine) publishAutomationSettlementLocked(attempt *contracts.AutomationRun, persistErr error) {
	if attempt == nil {
		return
	}
	if persistErr != nil {
		attempt.Status, attempt.Error = contracts.RunStatusFailed, persistErr.Error()
	}
	e.publishLocked(contracts.Event{Kind: contracts.EventAutomationRunsChanged})
}

func (e *Engine) fireDueAutomations(now time.Time) {
	e.mu.Lock()
	due := []contracts.Automation{}
	if !e.closed {
		for _, a := range e.state.Automations {
			if a.Enabled && !a.NextAt.IsZero() && !a.NextAt.After(now) && !e.automationBusy(a.ID) {
				due = append(due, a)
			}
		}
	}
	e.mu.Unlock()
	slices.SortFunc(due, func(a, b contracts.Automation) int { return a.NextAt.Compare(b.NextAt) })
	for _, job := range due {
		id := job.ID
		// The normal command transaction provides rollback on storage failure.
		if err := e.runAutomation(e.background, id, true); err != nil {
			if strings.Contains(err.Error(), "concurrency limit") || strings.Contains(err.Error(), "session is busy") {
				continue
			}
			applog.Printf(applog.Automation, id, "automation fire %s: %v", id, err)
		}
	}
}

func (e *Engine) runAutomationScheduler() {
	defer close(e.automationDone)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-e.background.Done():
			return
		case now := <-ticker.C:
			e.runAutomationCycle(now)
		}
	}
}

// runAutomationCycle is the scheduler's unit of work, isolated so that one
// unexpected failure cannot end the loop and leave every schedule unserved for
// the rest of the host's life. A cycle that recovers is logged and retried on
// the next tick; the definition-level degradations above are the normal path.
func (e *Engine) runAutomationCycle(now time.Time) {
	defer func() {
		if failure := recover(); failure != nil {
			applog.Printf(applog.Automation, "", "automation scheduler: %v", failure)
		}
	}()
	e.fireDueAutomations(now)
}

// Automation history is bounded: it is part of the snapshot and of the persisted
// index, so an unbounded log would keep growing the files a long-lived host
// rewrites. Running records are never dropped — they are the durable evidence
// that a prompt was accepted, and settlement still needs them.
const (
	// maxAutomationRunsPerDefinition caps the history kept for one automation.
	maxAutomationRunsPerDefinition = 200
	// maxAutomationRunsTotal caps the history kept for the whole host.
	maxAutomationRunsTotal = 1000
)

// trimAutomationRuns drops the oldest finished runs until both caps hold,
// preserving the append order of what remains.
func trimAutomationRuns(runs []contracts.AutomationRun) []contracts.AutomationRun {
	// The per-definition cap is the tighter one, so a slice within it fits both.
	if len(runs) <= maxAutomationRunsPerDefinition {
		return runs
	}
	kept := make(map[string]int, len(runs))
	for _, r := range runs {
		kept[r.AutomationID]++
	}
	drop := make([]bool, len(runs))
	remaining := len(runs)
	for i := range runs {
		if runs[i].Status == "running" {
			continue
		}
		if kept[runs[i].AutomationID] <= maxAutomationRunsPerDefinition && remaining <= maxAutomationRunsTotal {
			continue
		}
		drop[i] = true
		kept[runs[i].AutomationID]--
		remaining--
	}
	trimmed := make([]contracts.AutomationRun, 0, remaining)
	for i, r := range runs {
		if !drop[i] {
			trimmed = append(trimmed, r)
		}
	}
	return trimmed
}

var automationCronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

// nextCronAutomation reports when a cron automation runs next, matching the
// cron expression against the wall clock of the automation's own timezone.
//
// Matching the wall clock (rather than elapsed absolute time, as the cron
// library does on its own) is what gives the two DST rules:
//
//   - Fall back repeats a wall clock. The job runs once: the next match is
//     searched from the wall clock that just ran, so the repeated hour is not
//     matched a second time.
//   - Spring forward skips a wall clock. The job still runs that day, at the
//     instant the local clock jumps over the missing wall minute, instead of
//     being dropped for the whole day.
//
// time.Date alone cannot place a missing wall clock: on this toolchain an
// America/New_York wall clock of 2026-03-08 02:30 resolves backwards to 01:30
// EST, i.e. before the jump. resolveWallClock therefore locates the end of the
// jump explicitly.
func nextCronAutomation(a contracts.Automation, now time.Time) (time.Time, error) {
	loc, err := time.LoadLocation(a.Timezone)
	if err != nil {
		return time.Time{}, fmt.Errorf("timezone: %w", err)
	}
	expr := strings.TrimSpace(a.Cron)
	if strings.HasPrefix(expr, "TZ=") || strings.HasPrefix(expr, "CRON_TZ=") {
		return time.Time{}, errors.New("set the timezone in the automation's timezone field")
	}
	spec, err := automationCronParser.Parse(expr)
	if err != nil {
		return time.Time{}, err
	}
	return nextWallClockOccurrence(spec, loc, now)
}

// nextWallClockOccurrence returns the first scheduled instant in loc that falls
// after now, matching the schedule on the wall clock.
func nextWallClockOccurrence(spec cron.Schedule, loc *time.Location, now time.Time) (time.Time, error) {
	local := now.In(loc)
	base := wallClock(local)
	// During a repeated interval every wall minute up to the previous zone's
	// last reading already occurred. Skip that interval in one step.
	if start, _ := local.ZoneBounds(); !start.IsZero() {
		if last := wallClock(start.Add(-time.Second)); last.After(base) {
			base = last
		}
	}
	match := spec.Next(base)
	if match.IsZero() {
		return time.Time{}, errors.New("cron has no future occurrence")
	}
	return resolveWallClock(match, loc), nil
}

// resolveWallClock maps a wall clock to the instant that reads it in loc.
//
// An ambiguous wall clock (fall back) resolves to its first reading, so the run
// happens before the clock is repeated. A missing wall clock (spring forward)
// resolves to the first instant after the jump, which keeps the run on the
// intended day.
func resolveWallClock(wall time.Time, loc *time.Location) time.Time {
	direct := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), wall.Second(), 0, loc)
	if !sameWallClock(direct, wall) {
		return jumpEnd(wall, direct, loc)
	}
	// time.Date picks whichever reading the zone data offers, which is not the
	// same side in every zone. Take the first reading explicitly: a fall back
	// makes the offset smaller, and the jump is exactly the distance between the
	// two readings of the same wall clock.
	if start, _ := direct.ZoneBounds(); !start.IsZero() {
		_, offset := direct.Zone()
		_, earlier := start.Add(-time.Second).Zone()
		if earlier > offset {
			if first := direct.Add(-time.Duration(earlier-offset) * time.Second); sameWallClock(first, wall) {
				return first
			}
		}
	}
	return direct
}

// jumpEnd returns the first instant whose local reading is at or past a wall
// clock the local clock skipped.
func jumpEnd(wall, direct time.Time, loc *time.Location) time.Time {
	low, high := direct.Add(-24*time.Hour), direct.Add(24*time.Hour)
	if !wallClock(low.In(loc)).Before(wall) || wallClock(high.In(loc)).Before(wall) {
		// The jump could not be bracketed; keep the location's own resolution.
		return direct
	}
	for high.Sub(low) > time.Second {
		// Whole seconds only: the answer must land on a scheduled second.
		middle := low.Add(high.Sub(low) / 2 / time.Second * time.Second)
		if wallClock(middle.In(loc)).Before(wall) {
			low = middle
		} else {
			high = middle
		}
	}
	return high
}

// wallClock reads t's local wall clock on an offset-free timeline: the same
// components labelled UTC. Matching runs there, so a schedule is a pure
// function of the wall clock and no jump can distort the arithmetic.
func wallClock(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
}

func sameWallClock(a, b time.Time) bool { return wallClock(a).Equal(wallClock(b)) }

func (e *Engine) runAutomation(ctx context.Context, id string, scheduled bool) error {
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		i := e.automationIndex(id)

		if i < 0 {
			return errors.New("automation not found")
		}
		if scheduled {
			a := e.state.Automations[i]
			if !a.Enabled || a.NextAt.IsZero() || a.NextAt.After(time.Now()) || e.automationBusy(a.ID) {
				return nil
			}
			if e.automationSlotTakenLocked(a, a.NextAt) {
				// The repeated wall clock after a fall back is the slot that just
				// ran; move past it instead of running the prompt a second time.
				if next, err := nextAutomation(a, a.NextAt); err != nil {
					e.degradeAutomationLocked(&e.state.Automations[i], err)
				} else {
					e.state.Automations[i].NextAt = next
				}
				if err := e.persistLocked(); err != nil {
					return err
				}
				e.publishLocked(contracts.Event{Kind: contracts.EventAutomationDefinitionsChanged})
				return nil
			}
		}
		return e.fireAutomationLocked(i, time.Now())
	})
}
