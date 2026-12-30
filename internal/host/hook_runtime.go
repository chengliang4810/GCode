package host

import (
	"context"
	"fmt"
	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/resources"
	sessions "gcode/internal/session"
	"log"
	"strings"
	"time"
)

func (e *Host) queueHookResult(sessionID string, execution agent.HookExecution, wakeIdle bool) error {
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
	reminder := agent.SystemReminder(text)
	id := contracts.NewID("hook")
	e.state.Queue = append(e.state.Queue, contracts.QueuedMessage{ID: id, SessionID: sessionID, Source: "hook", Delivery: contracts.DeliverySteer,
		Text: reminder, Prompt: reminder, CreatedAt: time.Now()})
	if err := e.saveNotificationLocked(sessionID, id); err != nil {
		return err
	}
	e.publishLocked(contracts.Event{Kind: contracts.EventQueueChanged, SessionID: sessionID})
	if wakeIdle {
		if err := e.wakeLocked(sessionID, sessions.Wake{Hook: true}); err != nil {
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

func (e *Host) compactHookResources(ctx context.Context, session contracts.Session, root string, profiles []contracts.SubagentProfile) (resources.Runtime, []agent.Tool, error) {
	loaded, err := e.prepareRuntimeResources(ctx, root, session, profiles)
	if err != nil {
		return loaded, nil, err
	}
	tools, err := e.sessionRuntimeTools(session, loaded)
	if err != nil {
		return loaded, nil, err
	}
	remote, warnings, err := e.loadMCPTools(ctx, root, session, loaded.Environment)
	reportResourceWarnings(len(loaded.Warnings), len(warnings), 0)
	return loaded, append(tools, remote...), err
}

// Resource diagnostics may include local paths and third-party error text.
func reportResourceWarnings(resources, servers, skipped int) {
	if resources+servers+skipped > 0 {
		log.Printf("resource warnings: local=%d mcp=%d protocol_skips=%d", resources, servers, skipped)
	}
}
