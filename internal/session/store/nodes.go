package store

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/model"
	sessions "gcode/internal/session"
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
	if target.Count < 1 || target.Count > len(disk.Messages) || disk.Messages[target.Count-1].ID != nodeID {
		return Record{}, tree.Revision{}, errors.New("invalid session node position")
	}
	node := disk.Messages[target.Count-1]
	end := historyBoundary(disk.History, node)
	if end < 0 {
		return Record{}, tree.Revision{}, errors.New("session node has no matching model message")
	}
	if target.Count < len(disk.Messages) || node.Role == "user" {
		contextEnd := historyBoundary(disk.Context, node)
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

// A fork can publish several replies in one commit. Only a reply and its
// own tool results form a single selectable execution boundary.
func historyBoundary(history []model.Message, node contracts.Message) int {
	for i, m := range history {
		if node.Role == "user" && m.UserInput && slices.Contains(m.InputIDs, node.ID) {
			return i + 1
		}
		if node.Role != "assistant" || m.Role != "assistant" || m.ReplyID != node.ID {
			continue
		}
		end := i + 1
		for end < len(history) && history[end].Role == "tool" {
			if !slices.ContainsFunc(m.Calls, func(call model.Call) bool { return call.ID == history[end].CallID }) {
				break
			}
			end++
		}
		return end
	}
	return -1
}
