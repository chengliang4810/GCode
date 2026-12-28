package host

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
	"gcode/internal/model"
	"gcode/internal/providers"
	"gcode/internal/session/delegation"
)

// Retain only the transition needed by a card or job. The conversation can be
// evicted before the worker gets CPU time, including on a headless host.
type workNote struct {
	sessionID  string
	jobID      string
	dispatchID string
	status     contracts.SessionStatus
	output     string
	err        error
}

func (e *Host) activeLegionJobLocked(id string) (*contracts.LegionOperation, *contracts.LegionJob) {
	for i := range e.state.Legion.Operations {
		op := &e.state.Legion.Operations[i]
		if !op.Active() {
			continue
		}
		for j := range op.Jobs {
			job := &op.Jobs[j]
			if job.SessionID == id && (job.Status == contracts.LegionJobRunning || job.Status == contracts.LegionJobStopping) {
				return op, job
			}
		}
	}
	return nil, nil
}

func (e *Host) workRoleLocked(id string) (agent string, readOnly, boardTask bool) {
	if op, job := e.activeLegionJobLocked(id); job != nil {
		for _, member := range op.Members {
			if member.ID == job.MemberID {
				return member.Agent, job.Stage != contracts.LegionImplementing, false
			}
		}
	}
	for _, board := range e.state.Boards {
		for _, card := range board.Cards {
			if card.SessionID == id && (card.Column == contracts.BoardDoing || card.Column == contracts.BoardReview) {
				return card.AssignedAgent, contracts.IsReadOnlySubagent(card.AssignedAgent), true
			}
		}
	}
	return "", false, false
}

func (e *Host) noteProjectWorkLocked(id, output string, err error) {
	if id == "" || (len(e.state.Boards) == 0 && len(e.state.Legion.Operations) == 0) {
		return
	}
	n := workNote{sessionID: id, output: output, err: err}
	if i := e.state.SessionIndex(id); i >= 0 {
		n.status = e.state.Sessions[i].Status
	} else {
		n.status, n.err = contracts.Errored, errors.New("task conversation was deleted")
	}
	if _, job := e.activeLegionJobLocked(id); job != nil {
		if n.status == contracts.Working || n.status == contracts.AwaitingInput {
			return
		}
		n.jobID = job.ID
		e.workNotes = append(e.workNotes, n)
		e.wakeProjectWork()
		return
	}
	for _, b := range e.state.Boards {
		for _, c := range b.Cards {
			if c.SessionID == id && (c.Column == contracts.BoardDoing || c.Column == contracts.BoardReview) {
				e.workNotes = append(e.workNotes, n)
				e.wakeProjectWork()
				return
			}
		}
	}
}

func (e *Host) runProjectWork(ctx context.Context) {
	var next <-chan time.Time
	e.wakeProjectWork()
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.workReady:
		case <-next:
		}
		next = nil
		if err := e.advanceProjectWork(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("project task state: %v", err)
			next = time.After(5 * time.Second)
			continue
		}
		// Only a configured local pause window needs a clock. Ordinary
		// progress and completions arrive as events, including questions.
		e.mu.Lock()
		for _, b := range e.state.Boards {
			if b.AutoRun && b.Pause != "" {
				next = time.After(time.Until(time.Now().Truncate(time.Minute).Add(time.Minute)))
				break
			}
		}
		e.mu.Unlock()
	}
}

func (e *Host) deliverWorkNotes(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return err
	}
	for len(e.workNotes) > 0 {
		n := e.workNotes[0]
		kind := contracts.EventBoardsChanged
		changed := true
		err := e.withStateUnlocked(true, func() error {
			if n.jobID != "" {
				kind = contracts.EventLegionChanged
				if n.sessionID == "" {
					return e.legion.FailStart(n.jobID, n.err)
				}
				return e.legion.Finish(n.jobID, n.output, n.err)
			}
			if n.dispatchID != "" {
				return e.boards.Fail(n.dispatchID, n.err.Error())
			}
			var failure string
			if n.err != nil {
				failure = n.err.Error()
			}
			var err error
			changed, err = e.boards.Sync(n.sessionID, n.status, n.output, failure)
			return err
		})
		if err != nil {
			return err
		}
		e.workNotes[0] = workNote{}
		e.workNotes = e.workNotes[1:]
		if changed {
			e.publishWorkLocked(kind)
		}
	}
	return nil
}

func (e *Host) recordStartFailure(n workNote) {
	e.mu.Lock()
	e.workNotes = append(e.workNotes, n)
	e.mu.Unlock()
	e.wakeProjectWork()
}

func (e *Host) advanceProjectWork(ctx context.Context) error {
	if err := e.deliverWorkNotes(ctx); err != nil {
		return err
	}
	cards, err := e.boards.TakeReady(time.Now())
	if err != nil {
		return err
	}
	for _, card := range cards {
		task := projectAssignment{projectID: card.ProjectID, id: card.DispatchID, title: card.Title, prompt: card.Prompt, agent: card.Agent, modelID: card.ModelID, reasoning: card.ReasoningLevel}
		if err := e.startAssignment(ctx, task); err != nil {
			e.recordStartFailure(workNote{dispatchID: task.id, err: err})
		}
	}
	for ctx.Err() == nil {
		job, ok, err := e.legion.Claim()
		if err != nil || !ok {
			return err
		}
		task := projectAssignment{projectID: job.ProjectID, id: job.JobID, title: job.Title, prompt: job.Prompt, agent: job.Agent, modelID: job.ModelID, reasoning: job.Reasoning, legion: true}
		if job.Worktree {
			task.checkout = &contracts.CheckoutPlan{Kind: contracts.CheckoutNew}
			if job.WorktreePath != "" {
				task.checkout = &contracts.CheckoutPlan{Kind: contracts.CheckoutReuse, Path: job.WorktreePath, Branch: job.Branch}
			}
		}
		if err := e.startAssignment(ctx, task); err != nil {
			e.recordStartFailure(workNote{jobID: task.id, err: err})
			return nil
		}
	}
	return ctx.Err()
}

type projectAssignment struct {
	projectID, id, title, prompt string
	agent, modelID, reasoning    string
	legion                       bool
	checkout                     *contracts.CheckoutPlan
}

func (e *Host) startAssignment(ctx context.Context, task projectAssignment) error {
	if task.checkout == nil {
		return e.acceptAssignment(ctx, task, nil)
	}
	e.mu.Lock()
	request, err := e.checkoutRequestLocked(ctx, task.projectID, task.id, *task.checkout)
	e.mu.Unlock()
	if err != nil {
		return err
	}
	return e.git.Checkout(ctx, e.storage, request, func(ctx context.Context, checkout *gitworkspace.Checkout) error {
		return e.acceptAssignment(ctx, task, checkout)
	})
}

func (e *Host) acceptAssignment(ctx context.Context, task projectAssignment, checkout *gitworkspace.Checkout) error {
	return e.mutate(ctx, mutationScope{checkout: checkout}, func(tx *mutation) error {
		var rootID string
		if checkout != nil {
			rootID = checkout.StorageRootID
		}
		session, err := e.journal.Create(contracts.CreateSession{ProjectID: task.projectID, RequestID: task.id, Name: task.title}, rootID)
		if err != nil {
			return err
		}
		if checkout != nil {
			session = checkout.Attach(&e.state, e.state.SessionIndex(session.ID))
		}
		if task.modelID == "" {
			cfg, err := e.sessionProfileLocked(session)
			if err != nil {
				return err
			}
			selection, err := providers.Preferred(cfg.Providers, cfg.Settings.ModelPicker)
			if err != nil {
				return err
			}
			if task.agent != "" {
				for _, profile := range contracts.EffectiveSubagentProfiles(cfg.Settings.Subagents) {
					if profile.ID == task.agent && !profile.Disabled {
						selection = (delegation.Task{Profile: profile}).Selection(selection)
						break
					}
				}
			}
			task.modelID = selection.ModelID
			if task.reasoning == "" {
				task.reasoning = selection.Reasoning
			}
		}
		if err := e.setSessionModelLocked(&session, &task.modelID, &task.reasoning); err != nil {
			return err
		}
		e.state.Sessions[e.state.SessionIndex(session.ID)] = session
		kind := contracts.EventBoardsChanged
		if err := e.withStateUnlocked(false, func() error {
			if !task.legion {
				return e.boards.Bind(task.id, session.ID)
			}
			kind = contracts.EventLegionChanged
			if checkout != nil {
				return e.legion.StartedIn(task.id, session.ID, session.CWD, session.Branch)
			}
			return e.legion.Started(task.id, session.ID)
		}); err != nil {
			return fmt.Errorf("assign task: %w", err)
		}
		if task.legion {
			e.state.Legion = e.legion.Snapshot()
		} else {
			e.state.Boards = e.boards.Snapshot()
		}
		// The task is visible in the session, but generated coordination text
		// must never enter user preference extraction or slash-command parsing.
		send := contracts.SendMessage{SessionID: session.ID, RequestID: task.id, Text: task.prompt, ProjectID: session.ProjectID, ModelID: session.ModelID, ReasoningLevel: session.ReasoningLevel}
		e.journal.RecordInput(send, model.Message{Role: "user", Text: task.prompt})
		if err := e.startLocked(session, task.id); err != nil {
			return err
		}
		if checkout != nil {
			checkout.Accepted = true
			e.publishLocked(contracts.Event{Kind: contracts.EventGitRefsChanged, ResourceID: session.ProjectID})
		}
		e.publishLocked(contracts.Event{Kind: kind})
		return nil
	})
}
