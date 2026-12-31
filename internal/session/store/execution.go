package store

import (
	"gcode/internal/model"
	"maps"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/session"
	goals "gcode/internal/session/goal"
)

func (r *Repository) StageExecution(input *contracts.Session, run *session.Execution, requestID string, restore bool, now time.Time) func() {
	index := r.state.SessionIndex(input.ID)
	row := &r.state.Sessions[index]
	transcript := r.Transcripts[input.ID]
	before, history := *row, *transcript
	before.Goal = before.Goal.Clone()
	dirty, count := maps.Clone(r.Dirty), len(r.state.Runs)
	row.Status = contracts.Working
	if !run.Compacting {
		if restore && row.Archived {
			input.SetArchived(false, now)
			row.SetArchived(false, now)
		}
		row.Title, row.TitlePlaceholder = input.Title, input.TitlePlaceholder
		row.CWD, row.Branch = input.CWD, input.Branch
		row.WorktreeID, row.WorktreeMissing, row.SourceContext = input.WorktreeID, input.WorktreeMissing, input.SourceContext
		row.UpdatedAt = now
		if run.Subagent != nil {
			row.ModelID, row.ReasoningLevel = input.ModelID, input.ReasoningLevel
			run.Goal = run.Subagent.Goal
		} else if goal := row.Goal; goal.Running() {
			run.Goal = goals.Scope{SessionID: input.ID, ID: goal.ID}
			run.Continuation.Accept(goal)
			goal.ActiveSince, goal.LastSeenAt, goal.UpdatedAt = &now, now, now
		}
		transcript.Interrupt()
		run.SideChat = transcript.SideChatBoundary()
	}
	r.state.Runs = append(r.state.Runs, contracts.Run{ID: run.ID, SessionID: input.ID, RequestID: requestID, Status: contracts.RunStatusRunning, StartedAt: now, Compacting: run.Compacting})
	return func() {
		r.state.Sessions[index] = before
		r.state.Runs = r.state.Runs[:count]
		*transcript = history
		r.Dirty = dirty
	}
}

func (r *Repository) StageCompaction(sessionID string, summary, startup []model.Message) func() {
	transcript := r.Transcripts[sessionID]
	previous, usage := *transcript, r.state.ContextUsage[sessionID]
	r.state.ContextUsage[sessionID] = contracts.ContextUsage{Window: usage.Window, Threshold: usage.Threshold}
	transcript.SetCompactedContext(summary)
	transcript.History = append(transcript.History, model.CloneMessages(startup)...)
	return func() {
		*transcript = previous
		r.state.ContextUsage[sessionID] = usage
	}
}
