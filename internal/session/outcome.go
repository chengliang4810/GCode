package session

import (
	"context"
	"errors"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/model"
)

type Outcome struct {
	SessionID  string
	RunID      string
	ReplyID    string
	OutputFile string
	Changes    []contracts.ReplyFileChange
	At         time.Time
	Err        error
}

func (o Outcome) Finish(state *contracts.Snapshot) *contracts.Run {
	cancelled := errors.Is(o.Err, context.Canceled)
	for i := range state.Sessions {
		s := &state.Sessions[i]
		if s.ID != o.SessionID {
			continue
		}
		s.ModelRetry, s.Unread, s.UpdatedAt = nil, true, o.At
		s.Status, s.LastOutcome = contracts.Idle, contracts.RunStatusCompleted
		switch {
		case cancelled:
			s.LastOutcome = contracts.RunStatusInterrupted
		case o.Err != nil:
			s.Status, s.LastOutcome = contracts.Errored, contracts.RunStatusFailed
		}
		break
	}
	messages := state.Messages[o.SessionID]
	if len(o.Changes) > 0 && o.ReplyID == "" {
		o.ReplyID = contracts.NewID("message")
		messages = append(messages, contracts.Message{ID: o.ReplyID, SessionID: o.SessionID, TurnID: o.RunID, Role: "assistant", CreatedAt: o.At})
	}
	for i := range messages {
		m := &messages[i]
		if m.TurnID != o.RunID {
			continue
		}
		if m.Streaming {
			m.FinishThinking(o.At)
			m.Streaming = false
		}
		if m.ID == o.ReplyID {
			m.FileChanges = o.Changes
		}
		for _, block := range m.Blocks {
			if q := block.Question; q != nil {
				q.Resolved = true
			}
			if tool := block.Tool; tool != nil && tool.Status == "running" {
				tool.Status, tool.FinishedAt = "interrupted", &o.At
			}
		}
	}
	if o.Err != nil && !cancelled {
		lang := state.Settings.General.Language
		detail := o.Err.Error()
		if errors.Is(o.Err, model.ErrStreamInterrupted) {
			detail = i18n.In(lang, "The model connection closed before the reply finished, and retries did not recover it. Completed tool results are saved; send a message to continue.")
		}
		messages = append(messages, contracts.Message{ID: contracts.NewID("message"), SessionID: o.SessionID, TurnID: o.RunID, Role: "assistant", CreatedAt: o.At,
			Blocks: []contracts.Block{{ID: contracts.NewID("block"), Kind: "error", Text: i18n.In(lang, "Run failed: %s", detail)}}})
	}
	state.Messages[o.SessionID] = messages
	return o.finishRecord(state)
}

func (o Outcome) finishRecord(state *contracts.Snapshot) *contracts.Run {
	cancelled := errors.Is(o.Err, context.Canceled)
	for i := len(state.Runs) - 1; i >= 0; i-- {
		r := &state.Runs[i]
		if r.ID != o.RunID || r.SessionID != o.SessionID {
			continue
		}
		r.FinishedAt, r.DurationMS = &o.At, o.At.Sub(r.StartedAt).Milliseconds()
		r.Compacting, r.OutputFile = false, o.OutputFile
		if o.Err == nil {
			r.Status, r.FinishReason = contracts.RunStatusCompleted, contracts.FinishReasonStop
			return r
		}
		r.Error = o.Err.Error()
		if !cancelled {
			r.Status, r.FinishReason = contracts.RunStatusFailed, contracts.FinishReasonError
			return r
		}
		r.Status = contracts.RunStatusInterrupted
		if r.FinishReason != contracts.FinishReasonUserStop {
			r.FinishReason = contracts.FinishReasonCanceled
		}
		return r
	}
	return nil
}

func (o Outcome) FinishCompaction(state *contracts.Snapshot) func(error) {
	if index := state.SessionIndex(o.SessionID); index >= 0 {
		state.Sessions[index].Status = contracts.Idle
		state.Sessions[index].ModelRetry = nil
	}
	o.finishRecord(state)
	language := state.Settings.General.Language
	label := i18n.In(language, "Context compacted. Full execution history is retained.")
	if errors.Is(o.Err, context.Canceled) {
		label = i18n.In(language, "Context compaction canceled.")
	} else if o.Err != nil {
		label = i18n.In(language, "Context compaction failed: %s", o.Err)
	}
	message := contracts.Message{ID: contracts.NewID("message"), SessionID: o.SessionID, TurnID: o.RunID, Role: "assistant", CreatedAt: o.At, Blocks: []contracts.Block{{ID: contracts.NewID("block"), Kind: "text", Text: label}}}
	state.Messages[o.SessionID] = append(state.Messages[o.SessionID], message)
	return func(err error) {
		message.Blocks[0].Text = i18n.In(language, "Context compaction could not be saved: %s", err)
		o.Err = err
		o.finishRecord(state)
	}
}
