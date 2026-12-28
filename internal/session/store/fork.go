package store

import (
	"errors"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session"
	"gcode/internal/session/tree"
)

func (r *Repository) VerifyFork(child contracts.Session, request tree.Fork) error {
	doc, _, err := r.ReadJournal(child, r.Records[child.ID])
	if err != nil {
		return err
	}
	if doc.Header.ParentSession != request.SessionID || request.NodeID != "" && doc.Header.ParentEntry != request.NodeID || child.SideChat != request.SideChat {
		return errors.New("request ID already belongs to another conversation")
	}
	return nil
}

func (r *Repository) Inherit(parent, child contracts.Session, nodeID string, active *session.Transcript) error {
	messages := r.state.Messages[parent.ID]
	source := *r.Transcripts[parent.ID]
	if nodeID != "" {
		disk, _, err := r.SelectNode(parent, r.Records[parent.ID], nodeID)
		if err != nil {
			return err
		}
		messages = disk.Messages
		source = session.Transcript{History: disk.History, Context: disk.Context, Prompt: disk.Prompt}
	} else if child.SideChat && active != nil {
		source.History, source.Context = active.History, active.Context
		for i := len(messages) - 1; i >= 0; i-- {
			if messages[i].Role == "user" {
				nodeID = messages[i].ID
				break
			}
		}
	}
	if nodeID == "" && len(messages) > 0 {
		nodeID = messages[len(messages)-1].ID
	}
	target := r.Transcripts[child.ID]
	if child.SideChat {
		target.History, target.Context = source.SideChat()
		target.Prompt = model.ClonePrompt(source.Prompt)
	} else {
		*target, r.state.Messages[child.ID] = source.Branch(child.ID, messages)
	}
	if target.Prompt.CacheRoot == "" {
		target.Prompt.CacheRoot = parent.ID
	}
	if child.StorageRootID != parent.StorageRootID {
		disk := Record{History: target.History, Context: target.Context}
		if err := r.ResolveImages(parent.StorageRootID, &disk); err != nil {
			return err
		}
		target.History, target.Context = disk.History, disk.Context
	}
	r.fork(child.ID, parent.ID, nodeID)
	return nil
}
