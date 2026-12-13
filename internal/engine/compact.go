package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func (e *Engine) compactLocked(sessionID, requestID string) error {
	if err := e.ensureSessionDataLocked(sessionID); err != nil {
		return err
	}
	if e.hasRecoverableTeamTurnLocked(sessionID) {
		return errors.New("finish the interrupted team turn before compacting its context")
	}
	index := e.sessionIndex(sessionID)
	if index < 0 {
		return errors.New("select a conversation before compacting")
	}
	if e.runs[sessionID] != nil {
		return errors.New("stop the current run before compacting")
	}
	session := e.state.Sessions[index]
	providers := model.CloneProviders(e.providers)
	target, err := concreteTarget(providers, session.ModelID, session.ReasoningLevel)
	if err != nil {
		return err
	}
	if _, err := e.bindModelLocked(target.provider, target.model); err != nil {
		return err
	}
	history := model.CloneMessages(e.context[sessionID])
	var goalInputID string
	if session.Goal != nil {
		goalInputID = session.Goal.InitialInputID
	}
	hierarchicalContext := e.state.Settings.General.HierarchicalContext
	var contextMemory agent.ContextMemory
	if hierarchicalContext {
		contextMemory = agent.CloneContextMemory(e.contextMemories[sessionID])
	}
	prompt := model.ClonePrompt(e.prompts[sessionID])
	if len(history) < 6 {
		return errors.New("not enough history to compact")
	}
	ctx, cancel := context.WithCancel(context.Background())
	run := &activeRun{id: id("run"), cancel: cancel, answers: map[string]chan []contracts.QuestionAnswer{}, compacting: true, pending: map[string]contracts.QueuedMessage{}, wake: make(chan struct{}, 1), model: target.model, providers: providers,
		selection: contracts.ModelSelection{ModelID: session.ModelID, Reasoning: session.ReasoningLevel}}
	hookRules := contracts.CloneHookRules(e.state.Settings.Hooks)
	configSnapshot := clonePluginConfig(e.pluginConfig)
	profileSnapshot := contracts.CloneSubagentProfiles(e.state.Settings.Subagents)
	root := e.storage.ConfigDirectory()
	priorSession := e.state.Sessions[index]
	priorRunCount := len(e.state.Runs)
	priorDirty := maps.Clone(e.sessionDirty)
	if e.sessionHookOnce == nil {
		e.sessionHookOnce = map[string]*agent.HookOnceState{}
	}
	if e.sessionHookOnce[sessionID] == nil {
		e.sessionHookOnce[sessionID] = &agent.HookOnceState{}
	}
	onceState := e.sessionHookOnce[sessionID]
	e.runs[sessionID] = run
	e.state.Sessions[index].Status = contracts.Working
	e.state.Runs = append(e.state.Runs, contracts.Run{ID: run.id, SessionID: sessionID, RequestID: requestID, Status: "running", Compacting: true, StartedAt: time.Now()})
	if err = e.persistLocked(sessionID); err != nil {
		delete(e.runs, sessionID)
		e.state.Sessions[index] = priorSession
		e.state.Runs = e.state.Runs[:priorRunCount]
		e.sessionDirty = priorDirty
		cancel()
		return err
	}
	e.publishLocked(contracts.Event{Kind: "run.started", SessionID: sessionID, RunID: run.id, RequestID: requestID})
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		defer cancel()
		bound := sessionModel{core: e, sessionID: session.ID, run: run}
		resources, tools, cleanup, err := e.compactHookResources(ctx, session, root, configSnapshot, profileSnapshot)
		defer cleanup()
		hookRules = append(hookRules, resources.hooks...)
		_, invoke := e.runHookRunner(session, run, hookRules, hookRuntimeOptions{Model: bound, Tools: tools, Warnings: resources.warnings, EnvFile: resources.envFile, OnceState: onceState})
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
			history, err = e.executionImages(session.StorageRootID, history)
		}
		if err == nil {
			request := model.Request{System: prompt.System, Tools: prompt.Tools, Effort: prompt.Effort, History: history}
			if hierarchicalContext {
				compacted, contextMemory, err = agent.CompactContext(ctx, bound, request, contextMemory)
			} else {
				compacted, err = agent.Compact(ctx, bound, agent.WithoutContextMemory(request), goalInputID)
			}
		}
		if err == nil {
			summary := ""
			if len(compacted) > 0 {
				summary = compacted[0].Text
			}
			if hierarchicalContext && len(contextMemory.Blocks) > 0 {
				summary = contextMemory.Blocks[len(contextMemory.Blocks)-1].Summary
			}
			_, err = invoke(ctx, agent.HookInput{Event: contracts.HookPostCompact, Trigger: "manual", CompactSummary: summary})
		}
		if err == nil {
			started, hookErr := invoke(ctx, agent.HookInput{Event: contracts.HookSessionStart, Source: "compact"})
			err = hookErr
			if err == nil && started.Context != "" {
				startupContext = []model.Message{{Role: "user", Text: "<system-reminder>\n" + started.Context + "\n</system-reminder>"}}
			}
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		defer e.evictIdleSessionsLocked()
		previousContext, previousHistory := e.context[sessionID], e.history[sessionID]
		previousMemory := e.contextMemories[sessionID]
		if err == nil {
			e.context[sessionID] = append(model.CloneMessages(compacted), model.CloneMessages(startupContext)...)
			if hierarchicalContext {
				e.contextMemories[sessionID] = contextMemory
			}
			e.history[sessionID] = append(e.history[sessionID], model.CloneMessages(startupContext)...)
		}
		if index := e.sessionIndex(sessionID); index >= 0 {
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
		if e.state.Settings.General.Language == "zh-CN" {
			label = "上下文已压缩，完整执行历史仍保留。"
		}
		if err != nil {
			label = "Context compaction failed: " + err.Error()
			if e.state.Settings.General.Language == "zh-CN" {
				label = "上下文压缩未完成：" + err.Error()
			}
		}
		e.state.Messages[sessionID] = append(e.state.Messages[sessionID], contracts.Message{ID: id("message"), SessionID: sessionID, TurnID: run.id, Role: "assistant", CreatedAt: time.Now(), Blocks: []contracts.Block{{ID: id("block"), Kind: "text", Text: label}}})
		delete(e.runs, sessionID)
		persistErr := e.persistLocked(sessionID)
		if persistErr != nil {
			e.context[sessionID], e.history[sessionID] = previousContext, previousHistory
			e.contextMemories[sessionID] = previousMemory
			e.state.Messages[sessionID][len(e.state.Messages[sessionID])-1].Blocks[0].Text = "Context compaction could not be saved: " + persistErr.Error()
			if e.state.Settings.General.Language == "zh-CN" {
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
		e.publishLocked(contracts.Event{Kind: "run.finished", SessionID: sessionID, RunID: run.id, RequestID: requestID})
		handoffErr := persistErr
		if handoffErr == nil && !e.closed && slices.ContainsFunc(e.state.Queue, func(message contracts.QueuedMessage) bool {
			return message.SessionID == sessionID && message.Source == "hook" && strings.HasPrefix(message.ID, "hook-rewake-")
		}) {
			if index := e.sessionIndex(sessionID); index >= 0 && !e.state.Sessions[index].Archived {
				handoffErr = e.startAutomaticLocked(e.state.Sessions[index], "")
			}
		}
		if handoffErr == nil && !e.closed && e.runs[sessionID] == nil {
			handoffErr = e.handoffWorkflowResultLocked(sessionID)
		}
		e.settlePendingGoalResumeLocked(sessionID, handoffErr)
	}()
	return nil
}
