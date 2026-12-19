package engine

import (
	"context"
	"errors"
	"fmt"
	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/resources"
	"strings"
	"time"
)

func (e *Engine) queueHookResult(sessionID string, execution agent.HookExecution, wakeIdle bool) error {
	text := strings.TrimSpace(execution.Result.Context + "\n" + execution.Result.SystemMessage)
	if wakeIdle {
		text = firstHookRuntimeText(execution.Stderr, execution.Result.Reason, text, "A background hook requires attention.")
	}
	if text == "" {
		return nil
	}
	redact, _ := e.hookTextRedactorState(sessionID, []contracts.HookRule{execution.Rule})
	text = redact(text)
	e.mu.Lock()
	defer e.mu.Unlock()
	index := e.state.SessionIndex(sessionID)
	if index < 0 || e.closed || e.state.Sessions[index].Archived {
		return nil
	}
	if err := e.journal.EnsureLoaded(sessionID); err != nil {
		return err
	}
	idPrefix := "hook"
	if wakeIdle {
		idPrefix = "hook-rewake"
	}
	e.state.Queue = append(e.state.Queue, contracts.QueuedMessage{ID: contracts.NewID(idPrefix), SessionID: sessionID, Source: "hook", Delivery: contracts.DeliverySteer,
		Text: "<system-reminder>\n" + text + "\n</system-reminder>", Prompt: "<system-reminder>\n" + text + "\n</system-reminder>", CreatedAt: time.Now()})
	if err := e.persistLocked(sessionID); err != nil {
		return err
	}
	e.publishLocked(contracts.Event{Kind: contracts.EventQueueChanged, SessionID: sessionID})
	if wakeIdle && e.runs[sessionID] == nil {
		if err := e.startAutomaticLocked(e.state.Sessions[index], ""); err != nil {
			return fmt.Errorf("background hook result is queued but session cannot resume: %w", err)
		}
	}
	return nil
}

func firstHookRuntimeText(texts ...string) string {
	for _, text := range texts {
		if strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return ""
}

func (e *Engine) signalSubagentStarted(child *subagentExecution) {
	if child == nil || child.started == nil {
		return
	}
	child.startSignal.Do(func() { close(child.started) })
}

func (e *Engine) waitSubagentStarted(run *activeRun) {
	if run != nil && run.subagent != nil && run.subagent.started != nil {
		<-run.subagent.started
	}
}

// Background delegation retains the parent's Start rules until this boundary
// completes, then accepted background work continues on its own context.
func (e *Engine) subagentStartHook(ctx context.Context, session contracts.Session, child *subagentExecution) (agent.HookResult, error) {
	defer e.signalSubagentStarted(child)
	if child == nil || child.startHook == nil {
		return agent.HookResult{}, nil
	}
	startContext := child.startContext
	if startContext == nil {
		startContext = ctx
	}
	result, err := child.startHook(startContext, agent.HookInput{Event: contracts.HookSubagentStart, AgentID: session.ID, SubagentType: child.profile.ID})
	if err != nil && child.background && startContext.Err() != nil && ctx.Err() == nil {
		return agent.HookResult{}, nil
	}
	// The creation already succeeded; Start cannot reverse it.
	result.Deny = false
	if errors.Is(err, context.Canceled) && ctx.Err() != nil {
		return result, ctx.Err()
	}
	return result, err
}

func (e *Engine) compactHookResources(ctx context.Context, session contracts.Session, root string, profiles []contracts.SubagentProfile) (resources.Runtime, []agent.Tool, error) {
	loaded, err := e.prepareRuntimeResources(root, session, profiles)
	if err != nil {
		return loaded, nil, err
	}
	tools, err := e.sessionRuntimeTools(session, loaded)
	if err != nil {
		return loaded, nil, err
	}
	remote, warnings, err := e.loadMCPTools(ctx, root, session, loaded.Environment)
	loaded.Warnings = append(loaded.Warnings, warnings...)
	return loaded, append(tools, remote...), err
}
