package engine

import (
	"context"
	"encoding/json"
	"errors"
	sessions "gcode/internal/session"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/tree"
)

var _ tree.Service = (*Engine)(nil)

func previewSessionNode(value json.RawMessage) (tree.Node, error) {
	var message contracts.Message
	if err := json.Unmarshal(value, &message); err != nil {
		return tree.Node{}, err
	}
	node := tree.Node{ID: message.ID, Role: message.Role, CreatedAt: message.CreatedAt}
	for _, block := range message.Blocks {
		if block.Kind == "text" && strings.TrimSpace(block.Text) != "" {
			node.Text = strings.TrimSpace(block.Text)
			break
		}
		if block.Tool != nil && node.Text == "" {
			node.Text = block.Tool.Name
		}
		if block.Attachment != nil && node.Text == "" {
			node.Text = block.Attachment.Name
		}
	}
	n := 0
	for i := range node.Text {
		if n == 120 {
			node.Text = node.Text[:i] + "…"
			break
		}
		n++
	}
	node.Text = strings.Join(strings.Fields(node.Text), " ")
	return node, nil
}

func (e *Engine) SessionTree(ctx context.Context, sessionID string) (tree.View, error) {
	e.mu.Lock()
	if err := e.checkLocked(ctx); err != nil {
		e.mu.Unlock()
		return tree.View{}, err
	}
	i := e.sessionIndex(sessionID)
	if i < 0 {
		e.mu.Unlock()
		return tree.View{}, errors.New("session not found")
	}
	// An appended turn cannot change this published prefix.
	session, record := e.state.Sessions[i], e.sessionRecords[sessionID]
	e.mu.Unlock()
	journal, _, err := e.readSessionJournal(session, record)
	if err != nil {
		return tree.View{}, err
	}
	view, _, err := journal.View(func(value json.RawMessage) (tree.Node, error) {
		if err := ctx.Err(); err != nil {
			return tree.Node{}, err
		}
		return previewSessionNode(value)
	})
	return view, err
}

func (e *Engine) selectedSessionLocked(session contracts.Session, nodeID string) (sessionDisk, tree.Revision, error) {
	var disk sessionDisk
	var revision tree.Revision
	record := e.sessionRecords[session.ID]
	err := e.withStateUnlocked(false, func() error {
		journal, _, err := e.readSessionJournal(session, record)
		if err != nil {
			return err
		}
		_, targets, err := journal.View(previewSessionNode)
		if err != nil {
			return err
		}
		target, ok := targets[nodeID]
		if !ok {
			return errors.New("session node not found")
		}
		disk, revision, err = restoreJournal(journal, target.Head)
		if err != nil {
			return err
		}
		if target.Count < 1 || target.Count > len(disk.Messages) {
			return errors.New("invalid session node position")
		}
		if target.Count < len(disk.Messages) || (disk.Messages[target.Count-1].Role == "user" && len(disk.History) > 0) {
			end := historyBoundary(disk.History, disk.Messages, target.Count)
			if end < 0 {
				return errors.New("session node has no matching model input")
			}
			contextEnd := historyBoundary(disk.Context, disk.Messages, target.Count)
			if target.Count < len(disk.Messages) || end < len(disk.History) || contextEnd < len(disk.Context) {
				disk.ContextUsage = contracts.ContextUsage{}
			}
			disk.History = slices.Clip(disk.History[:end])
			if contextEnd < 0 {
				disk.Context = model.CloneMessages(disk.History)
			} else {
				disk.Context = slices.Clip(disk.Context[:contextEnd])
			}
			disk.Messages = slices.Clip(disk.Messages[:target.Count])
		}
		disk.History = sessions.CloseInterruptedCalls(disk.History)
		disk.Context = sessions.CloseInterruptedCalls(disk.Context)
		sessions.SettleJournal(disk.Messages)
		return nil
	})
	return disk, revision, err
}

// One commit can contain several completed turns, especially a new fork.
func historyBoundary(history []model.Message, messages []contracts.Message, count int) int {
	input := func(i int) int {
		return slices.IndexFunc(history, func(m model.Message) bool { return m.UserInput && slices.Contains(m.InputIDs, messages[i].ID) })
	}
	at := count - 1
	if messages[at].Role == "user" {
		if p := input(at); p >= 0 {
			return p + 1
		}
		return -1
	}
	end := len(history)
	for i := count; i < len(messages); i++ {
		if messages[i].Role != "user" {
			continue
		}
		end = input(i)
		if end < 0 {
			return -1
		}
		if i == count {
			return end
		}
		break
	}
	text := contracts.MessageText(messages[at])
	for i := end - 1; i >= 0; i-- {
		m := history[i]
		if m.UserInput {
			return i + 1
		}
		if m.Role != "assistant" {
			continue
		}
		match := m.Text != "" && strings.Contains(text, m.Text)
		for _, b := range messages[at].Blocks {
			if b.Tool != nil && slices.ContainsFunc(m.Calls, func(c model.Call) bool { return c.ID == b.Tool.ID }) {
				match = true
				break
			}
		}
		if !match {
			continue
		}
		i++
		for i < end && history[i].Role == "tool" {
			i++
		}
		return i
	}
	return 0
}

func (e *Engine) SwitchSessionNode(ctx context.Context, sessionID, nodeID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.evictIdleSessionsLocked()
	if err := e.checkLocked(ctx); err != nil {
		return err
	}
	if nodeID == "" {
		return errors.New("session node is required")
	}
	if err := e.ensureSessionDataLocked(sessionID); err != nil {
		return err
	}
	index := e.sessionIndex(sessionID)
	current := e.state.Sessions[index]
	if e.runs[sessionID] != nil || current.ManagedExecution() || current.Status == contracts.Working || current.Status == contracts.AwaitingInput || current.RunningSubagents > 0 ||
		current.Goal != nil && current.Goal.Status == contracts.GoalActive ||
		slices.ContainsFunc(e.state.Queue, func(q contracts.QueuedMessage) bool { return q.SessionID == sessionID }) ||
		e.hasBackgroundTasksLocked(sessionID) {
		return tree.ErrBusy
	}
	messages := e.state.Messages[sessionID]
	if len(messages) > 0 && messages[len(messages)-1].ID == nodeID {
		return nil
	}
	if _, dirty := e.sessionDirty[sessionID]; dirty {
		if err := e.persistLocked(sessionID); err != nil {
			return err
		}
	}
	disk, revision, err := e.selectedSessionLocked(current, nodeID)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	history, execution := e.transcripts[sessionID].History, e.transcripts[sessionID].Context
	prompt, usage := e.transcripts[sessionID].Prompt, e.state.ContextUsage[sessionID]
	updated := current
	updated.UpdatedAt = time.Now()
	updated.Status, updated.LastOutcome, updated.PlanID = contracts.Idle, "", ""
	e.state.Sessions[index] = updated
	e.state.Messages[sessionID] = disk.Messages
	e.transcripts[sessionID].History, e.transcripts[sessionID].Context = disk.History, disk.Context
	e.transcripts[sessionID].Prompt, e.state.ContextUsage[sessionID] = disk.Prompt, disk.ContextUsage
	e.recordEncoding(sessionID)
	encoding := e.performance.encoding
	if encoding.navigation == nil {
		encoding.navigation = make(map[string]journalNavigation)
	}
	encoding.navigation[sessionID] = journalNavigation{nodeID: nodeID, revision: revision}
	defer delete(encoding.navigation, sessionID)
	if err = e.persistLocked(sessionID); err != nil {
		e.state.Sessions[index] = current
		e.state.Messages[sessionID] = messages
		e.transcripts[sessionID].History, e.transcripts[sessionID].Context = history, execution
		e.transcripts[sessionID].Prompt, e.state.ContextUsage[sessionID] = prompt, usage
		delete(e.sessionDirty, sessionID)
		return err
	}
	e.publishLocked(contracts.Event{Kind: contracts.EventSessionNavigated, SessionID: sessionID})
	return nil
}
