package store

import (
	"context"
	"encoding/json"
	"errors"
	sessions "gcode/internal/session"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/tree"
)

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

func (e *Repository) Tree(ctx context.Context, session contracts.Session, record string) (tree.View, error) {
	journal, _, err := e.ReadJournal(session, record)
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

func (e *Repository) SelectNode(session contracts.Session, record, nodeID string) (disk Record, revision tree.Revision, err error) {
	journal, _, err := e.ReadJournal(session, record)
	if err != nil {
		return Record{}, tree.Revision{}, err
	}
	_, targets, err := journal.View(previewSessionNode)
	if err != nil {
		return Record{}, tree.Revision{}, err
	}
	target, ok := targets[nodeID]
	if !ok {
		return Record{}, tree.Revision{}, errors.New("session node not found")
	}
	disk, revision, err = RestoreJournal(journal, target.Head)
	if err != nil {
		return Record{}, tree.Revision{}, err
	}
	if target.Count < 1 || target.Count > len(disk.Messages) {
		return Record{}, tree.Revision{}, errors.New("invalid session node position")
	}
	if target.Count < len(disk.Messages) || (disk.Messages[target.Count-1].Role == "user" && len(disk.History) > 0) {
		end := historyBoundary(disk.History, disk.Messages, target.Count)
		if end < 0 {
			return Record{}, tree.Revision{}, errors.New("session node has no matching model input")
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
	return disk, revision, nil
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
