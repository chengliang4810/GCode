package engine

import (
	"errors"
	"gcode/internal/applog"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"

	"gcode/internal/contracts"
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

func (e *Engine) automationCommandLocked(command contracts.Command) error {
	i := e.automationIndex(command.ID)
	switch command.Kind {
	case "automation.save":
		a := *command.Automation
		a.Name, a.Prompt = strings.TrimSpace(a.Name), strings.TrimSpace(a.Prompt)
		if a.Name == "" || a.Prompt == "" {
			return errors.New("name and prompt are required")
		}
		if _, _, err := e.resolveModel(a.ModelID); err != nil {
			return err
		}
		if a.TargetSessionID != "" {
			target := e.sessionIndex(a.TargetSessionID)
			if target < 0 || e.state.Sessions[target].Archived || e.state.Sessions[target].SubagentType != "" {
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
			a.ID, a.CreatedAt = id("automation"), time.Now()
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
	case "automation.toggle":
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
	case "automation.delete":
		if i < 0 {
			return errors.New("automation not found")
		}
		if e.automationBusy(command.ID) {
			return errors.New("pause the automation and wait for it to stop before deleting it")
		}
		e.state.Automations = slices.Delete(e.state.Automations, i, i+1)
		e.state.AutomationRuns = slices.DeleteFunc(e.state.AutomationRuns, func(r contracts.AutomationRun) bool { return r.AutomationID == command.ID })
	case "automation.run", "automation.fire":
		if i < 0 {
			return errors.New("automation not found")
		}
		if command.Kind == "automation.fire" {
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
				break
			}
		}
		return e.fireAutomationLocked(i, time.Now())
	default:
		return errors.New("unknown automation command")
	}
	if err := e.persistLocked(); err != nil {
		return err
	}
	// Cancellation is a side effect, performed only after the pause is durable.
	if command.Kind == "automation.toggle" && !command.Enabled {
		for _, r := range e.state.AutomationRuns {
			if r.AutomationID == command.ID && r.Status == "running" {
				if run := e.runs[r.SessionID]; run != nil && slices.ContainsFunc(e.state.Runs, func(record contracts.Run) bool {
					return record.ID == run.id && record.RequestID == r.ID
				}) {
					run.cancel()
				}
			}
		}
	}
	// A saved, paused or deleted definition only rewrites the definition list and
	// its run history; the fire path returns above with its own wider kind.
	e.publishLocked(contracts.Event{Kind: "automation.definitions.changed"})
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
		si := e.sessionIndex(a.SessionID)
		if si < 0 || e.state.Sessions[si].Archived {
			preparationErr = errors.New("automation session is unavailable")
		}
		if e.runs[a.SessionID] != nil {
			return errors.New("automation session is busy")
		}
	}
	r := contracts.AutomationRun{ID: id("automation-run"), AutomationID: a.ID, Status: "running", StartedAt: now}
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
	if err != nil {
		// The appended record is running, so it is still last after trimming.
		if j := len(e.state.AutomationRuns) - 1; j >= 0 {
			e.state.AutomationRuns[j].Status, e.state.AutomationRuns[j].Error, e.state.AutomationRuns[j].FinishedAt = "failed", err.Error(), now
		}
		if a.Mode == "interval" {
			if next, nextErr := nextAutomation(a, now); nextErr != nil {
				e.degradeAutomationLocked(&e.state.Automations[i], nextErr)
			} else {
				e.state.Automations[i].NextAt = next
			}
		}
		if saveErr := e.persistLocked(r.SessionID); saveErr != nil {
			return saveErr
		}
	}
	// An accepted attempt also created its session, queue slot and run, and this
	// is the only frame the fire path sends: the kind names all of them. The
	// session is the event session, so the frame can address that one row (and
	// that one body) instead of shipping every conversation's row.
	e.publishLocked(contracts.Event{Kind: "automation.due", SessionID: r.SessionID})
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

func (e *Engine) automationTick(now time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return
	}
	type undo struct {
		index int
		run   contracts.AutomationRun
	}
	var before []undo
	var definitions []contracts.Automation
	changed := false
	for _, i := range e.activeAutomationIndexes() {
		r := &e.state.AutomationRuns[i]
		if active := e.runs[r.SessionID]; active != nil && slices.ContainsFunc(e.state.Runs, func(run contracts.Run) bool { return run.ID == active.id && run.RequestID == r.ID }) {
			continue
		}
		for j := len(e.state.Runs) - 1; j >= 0; j-- {
			run := e.state.Runs[j]
			if run.RequestID != r.ID || run.Status == "running" || run.Status == "stopping" {
				continue
			}
			if !changed {
				definitions = slices.Clone(e.state.Automations)
			}
			before = append(before, undo{index: i, run: *r})
			r.Status, r.Error, r.FinishedAt = run.Status, run.Error, now
			if run.FinishedAt != nil {
				r.FinishedAt = *run.FinishedAt
			}
			if j := e.automationIndex(r.AutomationID); j >= 0 && e.state.Automations[j].Mode == "interval" {
				if next, err := nextAutomation(e.state.Automations[j], r.FinishedAt); err != nil {
					e.degradeAutomationLocked(&e.state.Automations[j], err)
				} else {
					e.state.Automations[j].NextAt = next
				}
			}
			changed = true
			break
		}
	}
	if changed {
		if err := e.persistLocked(); err != nil {
			for _, old := range before {
				e.state.AutomationRuns[old.index] = old.run
			}
			e.state.Automations = definitions
			applog.Printf(applog.Automation, "", "automation settlement: %v", err)
			return
		}
		// Settlement copies a finished run into its history record and may re-arm
		// an interval definition; it never touches a session, message or run.
		e.publishLocked(contracts.Event{Kind: "automation.runs.changed"})
	}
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
		if err := e.executeCommand(e.background, contracts.Command{Kind: "automation.fire", ID: id}, nil); err != nil {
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
	e.automationTick(now)
	e.fireDueAutomations(now)
}
