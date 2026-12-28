package host

import (
	"context"
	"errors"
	"time"

	"gcode/internal/automation"
	"gcode/internal/contracts"
	"gcode/internal/providers"
	sessions "gcode/internal/session"
)

func (e *Host) EditAutomation(ctx context.Context, command contracts.EditAutomation) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		id := command.ID
		if command.Action == contracts.SaveAutomation {
			id = command.Automation.ID
		}
		var stop *sessions.Execution
		for _, run := range e.runs {
			if command.Create || run.AutomationID != id {
				continue
			}
			if command.Action != contracts.ToggleAutomation || command.Enabled {
				return errors.New("stop the automation before editing it")
			}
			stop = run
		}
		changed, err := automation.Edit(&e.state, command, time.Now())
		if err != nil || !changed {
			return err
		}
		tx.afterCommit = func() {
			if stop != nil {
				stop.Stop()
			}
			e.scheduler.Wake()
		}
		return tx.commit(contracts.Event{Kind: contracts.EventAutomationDefinitionsChanged})
	})
}

func (e *Host) nextAutomation() contracts.Automation {
	e.mu.Lock()
	defer e.mu.Unlock()
	active := make(map[string]bool)
	for _, run := range e.runs {
		if run.AutomationID != "" {
			active[run.AutomationID] = true
		}
	}
	return automation.Earliest(e.state.Automations, active)
}

func (e *Host) fireAutomation(ctx context.Context, due contracts.Automation, now time.Time) error {
	if !due.Enabled || due.NextAt.IsZero() || due.NextAt.After(now) {
		return nil
	}
	err := e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		i := automation.Index(e.state.Automations, due.ID)
		if i < 0 || e.state.Automations[i] != due {
			return nil
		}
		job := &e.state.Automations[i]
		if err := automation.Advance(job, now); err != nil {
			return tx.commit(contracts.Event{Kind: contracts.EventAutomationDefinitionsChanged})
		}
		s, err := e.journal.Create(contracts.CreateSession{ProjectID: job.ProjectID, Name: job.Name}, "")
		if err != nil {
			return err
		}
		cfg, err := e.sessionProfileLocked(s)
		if err != nil {
			return err
		}
		selected, err := providers.Preferred(cfg.Providers, cfg.Settings.ModelPicker)
		if err != nil {
			return err
		}
		job.LastSessionID = s.ID
		err = e.sendLocked(contracts.SendMessage{SessionID: s.ID, ProjectID: s.ProjectID, Text: job.Prompt,
			ModelID: selected.ModelID, ReasoningLevel: selected.Reasoning, RequestID: contracts.NewID("scheduled")})
		if err != nil {
			return err
		}
		if run := e.runs[s.ID]; run != nil {
			run.AutomationID = job.ID
		}
		e.publishLocked(contracts.Event{Kind: contracts.EventAutomationDue, SessionID: s.ID})
		return nil
	})
	if err == nil || ctx.Err() != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		i := automation.Index(e.state.Automations, due.ID)
		if i < 0 || e.state.Automations[i] != due {
			return nil
		}
		job := &e.state.Automations[i]
		if automation.Advance(job, now) == nil {
			job.Error = err.Error()
		}
		return tx.commit(contracts.Event{Kind: contracts.EventAutomationDefinitionsChanged})
	})
}
