package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/compaction"
)

func (e *Engine) compactLocked(sessionID, requestID string) error {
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
	session := e.state.Sessions[index]
	config, err := e.projectProfileLocked(session.CWD)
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
	ctx, execution, err := runtime.Begin(context.Background())
	if err != nil {
		return err
	}
	run := &activeRun{general: config.Settings.General, id: contracts.NewID("run"), Execution: execution, compacting: true, model: target.model, providers: providers,
		selection: contracts.ModelSelection{ModelID: session.ModelID, Reasoning: session.ReasoningLevel}}
	hookRules := contracts.CloneHookRules(e.state.Settings.Hooks)
	profileSnapshot := contracts.CloneSubagentProfiles(e.state.Settings.Subagents)
	root := e.storage.ConfigDirectory()
	priorSession := e.state.Sessions[index]
	priorRunCount := len(e.state.Runs)
	priorDirty := maps.Clone(e.journal.Dirty)
	onceState := &runtime.HookOnce
	e.runs[sessionID] = run
	e.state.Sessions[index].Status = contracts.Working
	e.state.Runs = append(e.state.Runs, contracts.Run{ID: run.id, SessionID: sessionID, RequestID: requestID, Status: "running", Compacting: true, StartedAt: time.Now()})
	if err = e.persistLocked(sessionID); err != nil {
		delete(e.runs, sessionID)
		e.state.Sessions[index] = priorSession
		e.state.Runs = e.state.Runs[:priorRunCount]
		e.journal.Dirty = priorDirty
		run.Finish(err)
		return err
	}
	e.publishLocked(contracts.Event{Kind: contracts.EventRunStarted, SessionID: sessionID, RunID: run.id, RequestID: requestID})
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		bound := sessionModel{core: e, target: target, sessionID: session.ID, run: run}
		resources, tools, err := e.compactHookResources(ctx, session, root, profileSnapshot)
		hookRules = append(hookRules, resources.hooks...)
		_, invoke := e.runHookRunner(session, run, hookRules, hookRuntimeOptions{Model: bound, Protocol: target.provider.Protocol, Tools: tools, Warnings: resources.warnings, EnvFile: resources.envFile, OnceState: onceState})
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
			request := model.Request{System: prompt.System, Tools: prompt.Tools, Effort: prompt.Effort, History: history}
			compacted, err = compaction.Compact(ctx, bound, request, bound.contextLimits(), false)
		}
		if err == nil {
			startupContext, err = afterCompact(ctx, invoke, "manual", compacted[0].Text)
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		defer e.evictIdleSessionsLocked()
		previousContext, previousHistory := e.journal.Transcripts[sessionID].Context, e.journal.Transcripts[sessionID].History
		previousUsage := e.state.ContextUsage[sessionID]
		if err == nil {
			e.state.ContextUsage[sessionID] = contracts.ContextUsage{Window: previousUsage.Window}
			e.journal.Transcripts[sessionID].Context = append(model.CloneMessages(compacted), model.CloneMessages(startupContext)...)
			e.journal.Transcripts[sessionID].History = append(e.journal.Transcripts[sessionID].History, model.CloneMessages(startupContext)...)
		}
		if index := e.state.SessionIndex(sessionID); index >= 0 {
			e.state.Sessions[index].Status = contracts.Idle
			e.state.Sessions[index].ModelRetry = nil
		}
		var attempt *contracts.AutomationRun
		for i := range e.state.Runs {
			r := &e.state.Runs[i]
			if r.ID == run.id {
				now := time.Now()
				r.FinishedAt = &now
				r.DurationMS = now.Sub(r.StartedAt).Milliseconds()
				r.Status = "completed"
				r.Compacting = false
				if err != nil {
					r.Status = "failed"
					r.Error = err.Error()
					if errors.Is(err, context.Canceled) {
						r.Status = "interrupted"
					}
				}
				attempt = e.settleRunAutomationLocked(r)
			}
		}
		label := "Context compacted. Full execution history is retained."
		if e.chinese() {
			label = "上下文已压缩，完整执行历史仍保留。"
		}
		if err != nil {
			label = "Context compaction failed: " + err.Error()
			if e.chinese() {
				label = "上下文压缩未完成：" + err.Error()
			}
		}
		e.state.Messages[sessionID] = append(e.state.Messages[sessionID], contracts.Message{ID: contracts.NewID("message"), SessionID: sessionID, TurnID: run.id, Role: "assistant", CreatedAt: time.Now(), Blocks: []contracts.Block{{ID: contracts.NewID("block"), Kind: "text", Text: label}}})
		delete(e.runs, sessionID)
		persistErr := e.persistLocked(sessionID)
		if persistErr != nil {
			e.journal.Transcripts[sessionID].Context, e.journal.Transcripts[sessionID].History = previousContext, previousHistory
			e.state.ContextUsage[sessionID] = previousUsage
			e.state.Messages[sessionID][len(e.state.Messages[sessionID])-1].Blocks[0].Text = "Context compaction could not be saved: " + persistErr.Error()
			if e.chinese() {
				e.state.Messages[sessionID][len(e.state.Messages[sessionID])-1].Blocks[0].Text = "上下文压缩未保存：" + persistErr.Error()
			}
			for i := range e.state.Runs {
				if e.state.Runs[i].ID == run.id {
					e.state.Runs[i].Status = "failed"
					e.state.Runs[i].Error = persistErr.Error()
				}
			}
			e.refreshStatisticsLocked()
		}
		e.publishAutomationSettlementLocked(attempt, persistErr)
		e.publishLocked(contracts.Event{Kind: contracts.EventRunFinished, SessionID: sessionID, RunID: run.id, RequestID: requestID})
		run.Finish(errors.Join(err, persistErr))
		handoffErr := persistErr
		if handoffErr == nil && !e.closed && slices.ContainsFunc(e.state.Queue, func(message contracts.QueuedMessage) bool {
			return message.SessionID == sessionID && message.Source == "hook" && strings.HasPrefix(message.ID, "hook-rewake-")
		}) {
			if index := e.state.SessionIndex(sessionID); index >= 0 && !e.state.Sessions[index].Archived {
				handoffErr = e.startAutomaticLocked(e.state.Sessions[index], "")
			}
		}
	}()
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
	invoke := m.run.hook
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
	e.setCompactingLocked(m.sessionID, m.run.id, true, diagnostic)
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
	previous, history := e.journal.Transcripts[m.sessionID].Context, e.journal.Transcripts[m.sessionID].History
	usage := e.state.ContextUsage[m.sessionID]
	e.state.ContextUsage[m.sessionID] = contracts.ContextUsage{Window: usage.Window}
	e.journal.Transcripts[m.sessionID].Context = model.CloneMessages(req.History)
	e.journal.Transcripts[m.sessionID].History = append(history, startup...)
	if err := e.persistLocked(m.sessionID); err != nil {
		e.journal.Transcripts[m.sessionID].Context, e.journal.Transcripts[m.sessionID].History = previous, history
		e.state.ContextUsage[m.sessionID] = usage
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
	return []model.Message{{Role: "user", Text: "<system-reminder>\n" + started.Context + "\n</system-reminder>"}}, nil
}

func (e *Engine) setCompactingLocked(sessionID, runID string, active bool, diagnostic string) {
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
			r.CompactionDiagnostic = diagnostic
			e.publishLocked(contracts.Event{Kind: contracts.EventContextCompacting, SessionID: sessionID, RunID: runID, Text: diagnostic})
		} else {
			e.publishLocked(contracts.Event{Kind: contracts.EventContextCompactionFinished, SessionID: sessionID, RunID: runID})
		}
		return
	}
}
