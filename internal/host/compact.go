package host

import (
	"context"
	"errors"
	"fmt"
	sessions "gcode/internal/session"
	"gcode/internal/session/hooks"
	"log/slog"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/compaction"
)

func (e *Host) compactLocked(sessionID, requestID string) error {
	if err := e.journal.EnsureLoaded(sessionID); err != nil {
		return err
	}
	index := e.state.SessionIndex(sessionID)
	if index < 0 {
		return errors.New("select a conversation before compacting")
	}
	if e.runs[sessionID] != nil {
		return errors.New("stop the current run before compacting")
	}
	session, err := e.prepareSessionWorkspaceLocked(e.background, e.state.Sessions[index], false)
	if err != nil {
		return err
	}
	config, err := e.sessionProfileLocked(session)
	if err != nil {
		return err
	}
	providers := model.CloneProviders(config.Providers)
	target, err := concreteTarget(providers, session.ModelID, session.ReasoningLevel)
	if err != nil {
		return err
	}
	if _, err := e.bindModelLocked(target.provider, target.model); err != nil {
		return err
	}
	history := model.CloneMessages(e.journal.Transcripts[sessionID].Context)
	prompt := model.ClonePrompt(e.journal.Transcripts[sessionID].Prompt)
	if len(history) < 2 {
		return errors.New("not enough history to compact")
	}
	runtime := e.runtimeLocked(sessionID)
	ctx, run, err := runtime.Begin(e.background)
	if err != nil {
		return err
	}
	run.General, run.Compacting = config.Settings.General, true
	run.Model, run.Providers = target.model, providers
	run.Selection = contracts.ModelSelection{ModelID: session.ModelID, Reasoning: session.ReasoningLevel}
	hookRules := contracts.CloneHookRules(e.state.Settings.Hooks)
	profileSnapshot := contracts.CloneSubagentProfiles(e.state.Settings.Subagents)
	root := e.storage.ConfigDirectory()
	onceState := &runtime.HookOnce
	if err := e.acceptExecutionLocked(&session, run, requestID, false); err != nil {
		return err
	}
	e.wg.Go(func() {
		bound := sessionModel{core: e, target: target, sessionID: session.ID, run: run}
		loaded, tools, err := e.compactHookResources(ctx, session, root, profileSnapshot)
		hookRules = append(hookRules, loaded.Hooks...)
		_, invoke := e.runHookRunner(session, run, hookRules, hooks.Options{Model: bound, Protocol: target.provider.Protocol, Tools: tools, Warnings: loaded.Warnings, EnvFile: loaded.EnvFile, Environment: loaded.Environment, OnceState: onceState})
		var compacted []model.Message
		var startupContext []model.Message
		if err == nil {
			before, hookErr := invoke(ctx, agent.HookInput{Event: contracts.HookPreCompact, Trigger: "manual"})
			err = hookErr
			if err == nil && before.Deny {
				err = fmt.Errorf("PreCompact hook blocked compaction: %s", before.Reason)
			}
		}
		if err == nil {
			history, err = e.journal.ExecutionImages(session.StorageRootID, history)
		}
		if err == nil {
			request := model.Request{System: prompt.System, Sections: prompt.Sections, Tools: prompt.Tools, Effort: prompt.Effort, History: history}
			sessions.AppendWarnings(&request, loaded.Warnings)
			compacted, err = compaction.Compact(ctx, bound, request, bound.contextLimits(), false)
		}
		if err == nil {
			startupContext, err = afterCompact(ctx, invoke, "manual", compacted[0].Text)
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		defer e.evictIdleSessionsLocked()
		if err == nil {
			err = ctx.Err()
		}
		var rollback func()
		if err == nil {
			rollback = e.journal.StageCompaction(sessionID, append(compacted, startupContext...), startupContext)
		}
		result := sessions.Outcome{SessionID: sessionID, RunID: run.ID, At: time.Now(), Err: err}
		saveFailed := result.FinishCompaction(&e.state)
		delete(e.runs, sessionID)
		if run.AutomationID != "" {
			e.scheduler.Wake()
		}
		persistErr := e.saveFinishedRunLocked(sessionID, run)
		if retryableStorageError(persistErr) {
			if errors.Is(persistErr, context.Canceled) {
				err = context.Canceled
			}
		} else if persistErr != nil {
			if rollback != nil {
				rollback()
			}
			saveFailed(persistErr)
			e.refreshStatisticsLocked()
			err = errors.Join(err, persistErr)
		}
		e.publishLocked(contracts.Event{Kind: contracts.EventRunFinished, SessionID: sessionID, RunID: run.ID, RequestID: requestID})
		run.Finish(err)
		if persistErr == nil && run.PendingWake != nil && !errors.Is(err, context.Canceled) {
			if err := e.wakeLocked(sessionID, *run.PendingWake); err != nil {
				e.failTaskContinuationLocked(sessionID, err)
			}
		}
	})
	return nil
}

func (m sessionModel) prepareRequest(ctx context.Context, req model.Request, overflow error) (model.Request, error) {
	if compaction.NeedsBaseline(req.History) {
		req.ContextChange = "compacted"
	}
	limits := m.contextLimits()
	if (limits.Window <= 0 && overflow == nil) || len(req.History) < 2 {
		return req, overflow
	}
	used, source, reported := compaction.Measure(req, limits)
	if overflow == nil && used <= limits.Threshold() {
		return req, nil
	}
	invoke := m.run.Hook
	before, err := invoke(ctx, agent.HookInput{Event: contracts.HookPreCompact, Trigger: "auto"})
	if err != nil {
		return req, err
	}
	if before.Deny {
		return req, overflow
	}
	e := m.core
	diagnostic := fmt.Sprintf("usage=%d threshold=%d source=%s provider_overflow=%t", used, limits.Threshold(), source, overflow != nil)
	e.mu.Lock()
	if e.runs[m.sessionID] != m.run {
		e.mu.Unlock()
		return req, context.Canceled
	}
	e.setCompactingLocked(m.sessionID, m.run.ID, true, diagnostic)
	e.mu.Unlock()
	compacted, err := compaction.Compact(ctx, m, req, limits, true)
	if ctx.Err() != nil {
		return req, ctx.Err()
	}
	if err != nil {
		if overflow != nil {
			return req, errors.Join(overflow, err)
		}
		if limits.Window > 0 && reported >= limits.Window && used >= limits.Window {
			return req, fmt.Errorf("%w (%d/%d): %w", compaction.ErrContextBudget, reported, limits.Window, err)
		}
		slog.Warn("automatic context compaction failed", "error", err)
		return req, nil
	}
	startup, err := afterCompact(ctx, invoke, "auto", compacted[0].Text)
	if err != nil {
		return req, err
	}
	req.History = append(compacted, startup...)
	req.ContextChange = "compacted"
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return req, err
	}
	err = e.retryRunSaveLocked(m.sessionID, m.run, func() error {
		rollback := e.journal.StageCompaction(m.sessionID, req.History, startup)
		if err := e.persistLocked(m.sessionID); err != nil {
			rollback()
			return err
		}
		return nil
	})
	if err != nil {
		return req, err
	}
	return req, nil
}

func afterCompact(ctx context.Context, invoke func(context.Context, agent.HookInput) (agent.HookResult, error), trigger, summary string) ([]model.Message, error) {
	if _, err := invoke(ctx, agent.HookInput{Event: contracts.HookPostCompact, Trigger: trigger, CompactSummary: summary}); err != nil {
		return nil, err
	}
	started, err := invoke(ctx, agent.HookInput{Event: contracts.HookSessionStart, Source: "compact"})
	if err != nil {
		return nil, err
	}
	if started.Continue != nil && !*started.Continue {
		return nil, agent.HookStopError{Reason: started.StopReason}
	}
	if started.Context == "" {
		return nil, nil
	}
	return []model.Message{agent.ReminderMessage(started.Context)}, nil
}

func (e *Host) setCompactingLocked(sessionID, runID string, active bool, diagnostic string) {
	for i := len(e.state.Runs) - 1; i >= 0; i-- {
		r := &e.state.Runs[i]
		if r.ID != runID {
			continue
		}
		if r.Compacting == active {
			return
		}
		r.Compacting = active
		if active {
			e.publishLocked(contracts.Event{Kind: contracts.EventContextCompacting, SessionID: sessionID, RunID: runID, Text: diagnostic})
		} else {
			e.publishLocked(contracts.Event{Kind: contracts.EventContextCompactionFinished, SessionID: sessionID, RunID: runID})
		}
		return
	}
}
