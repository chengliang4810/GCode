package engine

import (
	"context"
	"errors"
	"fmt"
	sessionstore "gcode/internal/session/store"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/plan"
)

var _ contracts.PlanService = (*Engine)(nil)

func (e *Engine) planCommandLocked(send *contracts.SendRequest) (bool, error) {
	body, command := strings.CutPrefix(strings.TrimSpace(send.Text), "/plan")
	if send.ReplaceMessageID != "" || !command {
		return false, nil
	}
	if first, n := utf8.DecodeRuneInString(body); n != 0 && !unicode.IsSpace(first) {
		return false, nil
	}
	send.Text = strings.TrimSpace(body)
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
	if err := e.setPlanModeLocked(session, true); err != nil {
		return true, err
	}
	return false, nil
}

func (e *Engine) planSessionLocked(sessionID string, edit bool) (contracts.Session, error) {
	if err := e.journal.EnsureLoaded(sessionID); err != nil {
		return contracts.Session{}, err
	}
	s := e.state.Sessions[e.state.SessionIndex(sessionID)]
	if edit && (!s.CanChangePlanMode() || e.runs[sessionID] != nil) {
		return contracts.Session{}, errors.New("finish the active task and open an editable conversation first")
	}
	return s, nil
}

func (e *Engine) SetPlanMode(ctx context.Context, sessionID string, enabled bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.evictIdleSessionsLocked()
	if err := e.checkLocked(ctx); err != nil {
		return err
	}
	session, err := e.planSessionLocked(sessionID, true)
	if err != nil {
		return err
	}
	return e.setPlanModeLocked(session, enabled)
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
	previous := e.state.Sessions[index]
	session.UpdatedAt = time.Now()
	e.state.Sessions[index] = session
	if err := e.persistLocked(session.ID); err != nil {
		e.state.Sessions[index] = previous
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
	for _, message := range slices.Backward(e.state.Messages[session.ID]) {
		if message.TurnID != runID || message.Role != "assistant" {
			continue
		}
		var text strings.Builder
		for _, block := range message.Blocks {
			if block.Kind == "text" {
				text.WriteString(block.Text)
			}
		}
		markdown, display, err := plan.Parse(text.String())
		if err != nil || markdown == "" {
			return err
		}
		doc, err := e.savePlanLocked(session, markdown)
		if err != nil {
			return fmt.Errorf("save plan: %w", err)
		}
		e.state.Sessions[index].PlanID = doc.ID
		replaced := false
		for i, block := range message.Blocks {
			if block.Kind != "text" {
				continue
			}
			message.Blocks[i].Text = ""
			if !replaced {
				message.Blocks[i].Text = display
				replaced = true
			}
		}
		return nil
	}
	return nil
}

func (e *Engine) ReadPlan(ctx context.Context, sessionID string) (contracts.PlanDocument, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.evictIdleSessionsLocked()
	if err := e.checkLocked(ctx); err != nil {
		return contracts.PlanDocument{}, err
	}
	session, err := e.planSessionLocked(sessionID, false)
	if err != nil {
		return contracts.PlanDocument{}, err
	}
	return e.readPlanLocked(session, session.PlanID)
}

func (e *Engine) SavePlan(ctx context.Context, edit contracts.PlanEdit) (contracts.PlanDocument, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.evictIdleSessionsLocked()
	if err := e.checkLocked(ctx); err != nil {
		return contracts.PlanDocument{}, err
	}
	session, err := e.planSessionLocked(edit.SessionID, true)
	if err != nil {
		return contracts.PlanDocument{}, err
	}
	if !session.PlanMode {
		return contracts.PlanDocument{}, contracts.ErrPlanChanged
	}
	if _, err := e.readPlanLocked(session, edit.PlanID); err != nil {
		return contracts.PlanDocument{}, err
	}
	doc, err := e.savePlanLocked(session, edit.Markdown)
	if err != nil {
		return contracts.PlanDocument{}, err
	}
	session.PlanID = doc.ID
	if err = e.applyPlanLocked(session); err != nil {
		return contracts.PlanDocument{}, err
	}
	return doc, nil
}

func (e *Engine) ExportPlan(ctx context.Context, export contracts.PlanExport) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.evictIdleSessionsLocked()
	if err := e.checkLocked(ctx); err != nil {
		return "", err
	}
	session, err := e.planSessionLocked(export.SessionID, false)
	if err != nil {
		return "", err
	}
	if session.ProjectID == "" || session.WorktreeMissing || session.ManagedExecution() {
		return "", errors.New("choose a project conversation to export the plan")
	}
	doc, err := e.readPlanLocked(session, export.PlanID)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var path string
	err = e.withStateUnlocked(true, func() error {
		var writeErr error
		path, writeErr = plan.Export(session.CWD, export.RelativePath, doc.Markdown)
		return writeErr
	})
	return path, err
}

func (e *Engine) ConfirmPlan(ctx context.Context, sessionID, planID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.evictIdleSessionsLocked()
	if err := e.checkLocked(ctx); err != nil {
		return err
	}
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
	index := e.state.SessionIndex(sessionID)
	prior := session
	beforeMessages, beforeHistory, beforeContext := e.state.Messages[sessionID], e.journal.Transcripts[sessionID].History, e.journal.Transcripts[sessionID].Context
	session.PlanMode = false
	e.state.Sessions[index] = session
	instruction := "Implement the approved plan."
	if e.chinese() {
		instruction = "请执行已确认的计划。"
	}
	text := instruction + "\n\n" + doc.Markdown
	e.appendUserLocked(sessionID, text)
	messages := e.state.Messages[sessionID]
	message := &messages[len(messages)-1]
	message.RequestID = contracts.NewID("plan")
	e.appendTaskInputLocked(session, model.Message{Role: "user", UserInput: true, SourceText: text, Text: text, InputIDs: []string{message.ID}})
	if err = e.startLocked(session, message.RequestID); err != nil {
		e.state.Sessions[index] = prior
		e.state.Messages[sessionID], e.journal.Transcripts[sessionID].History, e.journal.Transcripts[sessionID].Context = beforeMessages, beforeHistory, beforeContext
		return err
	}
	return nil
}

func (e *Engine) openPlanFolder(session contracts.Session, create bool) (*os.Root, error) {
	dir, err := e.journal.OpenDirectory(session.StorageRootID, session.ID)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	if create {
		if err := dir.Mkdir("plans", 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	return sessionstore.OpenRealDirectory(dir, "plans")
}

func (e *Engine) savePlanLocked(session contracts.Session, markdown string) (contracts.PlanDocument, error) {
	var doc contracts.PlanDocument
	err := e.withStateUnlocked(true, func() error {
		folder, err := e.openPlanFolder(session, true)
		if err != nil {
			return err
		}
		defer folder.Close()
		doc, err = plan.Save(folder, session, markdown)
		return err
	})
	return doc, err
}

func (e *Engine) readPlanLocked(session contracts.Session, planID string) (contracts.PlanDocument, error) {
	if planID == "" || session.PlanID != planID {
		return contracts.PlanDocument{}, contracts.ErrPlanChanged
	}
	var doc contracts.PlanDocument
	err := e.withStateUnlocked(true, func() error {
		folder, err := e.openPlanFolder(session, false)
		if err != nil {
			return err
		}
		defer folder.Close()
		doc, err = plan.Read(folder, session)
		return err
	})
	return doc, err
}

func (e *Engine) removeSessionPlans(session contracts.Session) error {
	root, err := e.journal.OpenDirectory(session.StorageRootID, session.ID)
	if err != nil {
		return err
	}
	defer root.Close()
	plans, err := sessionstore.OpenRealDirectory(root, "plans")
	if err != nil {
		return err
	}
	err = errors.Join(plan.RemoveSaved(plans), plans.Close())
	if err != nil {
		return err
	}
	_ = root.Remove("plans")
	return nil
}
