package host

import (
	"context"
	"errors"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
	sessions "gcode/internal/session"
)

// Observe the actual execution directory on the run worker, never while holding
// the view lock. A failed probe keeps the previous observation and its old time;
// it must not turn stale metadata into a seemingly fresh observation.
func (e *Host) refreshRunSource(ctx context.Context, session contracts.Session, run *sessions.Execution,
	inspect func(context.Context, string) (*gitworkspace.Repository, error),
) (*bool, error) {
	ctx, cancel := context.WithTimeout(ctx, gitworkspace.SourceTimeout)
	defer cancel()
	if ctx.Err() != nil {
		return nil, nil
	}
	started := time.Now()
	repo, err := inspect(ctx, session.CWD)
	if errors.Is(err, gitworkspace.ErrNotRepository) {
		return new(false), nil
	}
	if err != nil || ctx.Err() != nil || repo == nil || repo.Root == "" || (repo.Branch == "" && repo.Head == "") {
		return nil, nil
	}
	return new(true), e.commitRunSource(ctx, session, run, started, repo.Source(session.CWD))
}

func (e *Host) commitRunSource(ctx context.Context, session contracts.Session, run *sessions.Execution,
	started time.Time, observed *contracts.ConversationSourceContext,
) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || ctx.Err() != nil || e.runs[session.ID] != run {
		return nil
	}
	index := e.state.SessionIndex(session.ID)
	if index < 0 {
		return nil
	}
	current := &e.state.Sessions[index]
	if !gitworkspace.SameRecordedPath(current.CWD, session.CWD) || current.WorktreeID != session.WorktreeID ||
		(current.SourceContext != nil && current.SourceContext.ObservedAt.After(started)) {
		// A newer run, checkout selection or explicit Git refresh owns the view.
		return nil
	}
	if expected := gitworkspace.SessionBinding(*current).ID; expected != "" && expected != observed.CheckoutID {
		return gitworkspace.ErrWorktreeChanged
	}
	priorBranch, priorSource := current.Branch, current.SourceContext
	current.Branch, current.SourceContext = observed.Branch, observed
	e.journal.MarkDirty(session.ID)
	if err := e.persistLocked(session.ID); err != nil {
		e.state.Sessions[index].Branch, e.state.Sessions[index].SourceContext = priorBranch, priorSource
		return err
	}
	e.publishLocked(contracts.Event{Kind: contracts.EventSessionUpdated, SessionID: session.ID, RunID: run.ID})
	return nil
}
