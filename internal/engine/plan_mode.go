package engine

import (
	"context"
	"errors"
	"fmt"
	"gcode/internal/i18n"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/plan"
)

var _ contracts.PlanService = (*Engine)(nil)

func (e *Engine) planCommandLocked(send *contracts.SendMessage) (bool, error) {
	body, command := plan.Command(send.Text)
	if !command {
		return false, nil
	}
	send.Text = body
	if send.SessionID == "" {
		if send.Text == "" && len(send.Attachments) == 0 {
			return true, errors.New("describe the task to plan")
		}
		send.PlanMode = true
		return false, nil
	}
	session, err := e.planSessionLocked(send.SessionID, true)
	if err != nil {
		return true, err
	}
	if send.Text == "" && len(send.Attachments) == 0 {
		return true, e.setPlanModeLocked(session, !session.PlanMode)
	}
	send.PlanMode = true
	if !session.PlanMode {
		session.PlanMode, session.PlanID = true, ""
		e.state.Sessions[e.state.SessionIndex(session.ID)] = session
	}
	return false, nil
}

func (e *Engine) planSessionLocked(sessionID string, edit bool) (contracts.Session, error) {
	index := e.state.SessionIndex(sessionID)
	if index < 0 {
		return contracts.Session{}, errors.New("session not found")
	}
	s := e.state.Sessions[index]
	if edit && (!s.CanChangePlanMode() || e.runs[sessionID] != nil) {
		return contracts.Session{}, errors.New("finish the active task and open an editable conversation first")
	}
	return s, nil
}

func (e *Engine) SetPlanMode(ctx context.Context, sessionID string, enabled bool) error {
	return e.mutate(ctx, mutationScope{sessionID: sessionID}, func(_ *mutation) error {
		session, err := e.planSessionLocked(sessionID, true)
		if err != nil {
			return err
		}
		return e.setPlanModeLocked(session, enabled)
	})
}

func (e *Engine) setPlanModeLocked(session contracts.Session, enabled bool) error {
	if session.PlanMode == enabled {
		return nil
	}
	updated := session
	updated.PlanMode = enabled
	if enabled {
		updated.PlanID = ""
	}
	return e.applyPlanLocked(updated)
}

func (e *Engine) applyPlanLocked(session contracts.Session) error {
	index := e.state.SessionIndex(session.ID)
	session.UpdatedAt = time.Now()
	e.state.Sessions[index] = session
	if err := e.persistLocked(session.ID); err != nil {
		return err
	}
	e.publishLocked(contracts.Event{Kind: contracts.EventSessionUpdated, SessionID: session.ID})
	return nil
}

func (e *Engine) capturePlanLocked(session contracts.Session, runID string) error {
	index := e.state.SessionIndex(session.ID)
	if index < 0 || !e.state.Sessions[index].PlanMode {
		return nil
	}
	proposal, err := plan.FromTurn(e.state.Messages[session.ID], runID)
	if err != nil || proposal.Markdown == "" {
		return err
	}
	doc, err := e.savePlanLocked(session, proposal.Markdown)
	if err != nil {
		return fmt.Errorf("save plan: %w", err)
	}
	e.state.Sessions[index].PlanID = doc.ID
	proposal.Present()
	return nil
}

func (e *Engine) beginPlanRead(ctx context.Context, sessionID string) (contracts.Session, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return contracts.Session{}, err
	}
	session, err := e.planSessionLocked(sessionID, false)
	if err == nil {
		e.wg.Add(1)
	}
	return session, err
}

func (e *Engine) ReadPlan(ctx context.Context, sessionID string) (contracts.PlanDocument, error) {
	session, err := e.beginPlanRead(ctx, sessionID)
	if err != nil {
		return contracts.PlanDocument{}, err
	}
	defer e.wg.Done()
	return e.journal.ReadPlan(session, session.PlanID)
}

func (e *Engine) ExportPlan(ctx context.Context, export contracts.PlanExport) (string, error) {
	session, err := e.beginPlanRead(ctx, export.SessionID)
	if err != nil {
		return "", err
	}
	defer e.wg.Done()
	if session.ProjectID == "" || session.WorktreeMissing || session.ManagedExecution() {
		return "", errors.New("choose a project conversation to export the plan")
	}
	doc, err := e.journal.ReadPlan(session, export.PlanID)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return plan.Export(session.CWD, export.RelativePath, doc.Markdown)
}

func (e *Engine) editPlan(ctx context.Context, sessionID, planID string, apply func(contracts.Session, contracts.PlanDocument) error) error {
	return e.mutate(ctx, mutationScope{sessionID: sessionID}, func(_ *mutation) error {
		session, err := e.planSessionLocked(sessionID, true)
		if err != nil {
			return err
		}
		if !session.PlanMode {
			return contracts.ErrPlanChanged
		}
		doc, err := e.readPlanLocked(session, planID)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return apply(session, doc)
	})
}

func (e *Engine) SavePlan(ctx context.Context, edit contracts.PlanEdit) (contracts.PlanDocument, error) {
	var result contracts.PlanDocument
	err := e.editPlan(ctx, edit.SessionID, edit.PlanID, func(session contracts.Session, previous contracts.PlanDocument) error {
		if previous.Markdown == edit.Markdown {
			result = previous
			return nil
		}
		doc, err := e.savePlanLocked(session, edit.Markdown)
		if err != nil {
			return err
		}
		session.PlanID = doc.ID
		if err := e.applyPlanLocked(session); err != nil {
			return err
		}
		result = doc
		return nil
	})
	return result, err
}

func (e *Engine) ConfirmPlan(ctx context.Context, sessionID, planID string) error {
	return e.editPlan(ctx, sessionID, planID, func(session contracts.Session, doc contracts.PlanDocument) error {
		session.PlanMode = false
		e.state.Sessions[e.state.SessionIndex(sessionID)] = session
		instruction := i18n.In(e.state.Settings.General.Language, "Implement the approved plan.")
		text := instruction + "\n\n" + doc.Markdown
		requestID := contracts.NewID("plan")
		e.journal.RecordInput(contracts.SendMessage{SessionID: session.ID, RequestID: requestID, Text: text}, model.Message{Role: "user", UserInput: true, Text: text})
		return e.startLocked(session, requestID)
	})
}

func (e *Engine) savePlanLocked(session contracts.Session, markdown string) (doc contracts.PlanDocument, err error) {
	err = e.withStateUnlocked(true, func() error {
		doc, err = e.journal.SavePlan(session, markdown)
		return err
	})
	return doc, err
}

func (e *Engine) readPlanLocked(session contracts.Session, planID string) (doc contracts.PlanDocument, err error) {
	err = e.withStateUnlocked(true, func() error {
		doc, err = e.journal.ReadPlan(session, planID)
		return err
	})
	return doc, err
}
