package engine

import (
	"context"
	"errors"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
	sessions "gcode/internal/session"
	"gcode/internal/session/tree"
)

func (e *Engine) ForkSession(ctx context.Context, command contracts.ForkSession) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	request := tree.Fork{SessionID: command.SessionID, RequestID: command.RequestID, Title: command.Name, SideChat: command.Action == contracts.ForkSideChat}
	if command.Checkout != nil {
		return e.branchCheckout(ctx, request, *command.Checkout)
	}
	_, err := e.fork(ctx, request, nil)
	return err
}

func (e *Engine) ForkSessionNode(ctx context.Context, request tree.Fork) (string, error) {
	if request.SessionID == "" || request.NodeID == "" || strings.TrimSpace(request.RequestID) == "" {
		return "", errors.New("session, node and request IDs are required")
	}
	return e.fork(ctx, request, nil)
}

func (e *Engine) fork(ctx context.Context, request tree.Fork, checkout *gitworkspace.Checkout) (string, error) {
	var id string
	err := e.mutate(ctx, mutationScope{sessionID: request.SessionID, checkout: checkout}, func(tx *mutation) error {
		if prior, ok := e.library.Creation(request.RequestID); ok {
			id = prior.ID
			return e.withStateUnlocked(false, func() error { return e.journal.VerifyFork(prior, request) })
		}
		parent := e.state.Sessions[e.state.SessionIndex(request.SessionID)]
		if request.NodeID != "" && (!parent.TopLevel() || parent.Archived) {
			return errors.New("cannot branch from this conversation")
		}
		rootID := e.storage.ActiveRootID()
		if checkout != nil {
			rootID = checkout.StorageRootID
		}
		child, err := e.journal.Begin(sessions.ForkSession(parent, request, rootID))
		if err != nil {
			return err
		}
		if checkout != nil {
			child = checkout.Attach(&e.state, 0)
			tx.afterCommit = func() {
				checkout.Accepted = true
				e.publishLocked(contracts.Event{Kind: contracts.EventGitRefsChanged, ResourceID: child.ProjectID})
			}
		}
		var active *sessions.Transcript
		if run := e.runs[parent.ID]; run != nil && !run.Compacting {
			active = &run.SideChat
		}
		if err := e.journal.Inherit(parent, child, request.NodeID, active); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		id = child.ID
		return tx.commit(contracts.Event{Kind: contracts.EventSessionForked, SessionID: id, RequestID: request.RequestID})
	})
	if err != nil {
		return "", err
	}
	return id, nil
}
