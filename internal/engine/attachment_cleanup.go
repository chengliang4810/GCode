package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"gcode/internal/contracts"
)

// releaseAttachment releases an explicitly discarded draft import only when no
// current or historical conversation still references its managed identity.
func (e *Engine) releaseAttachment(ctx context.Context, attachmentID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if e.closed {
		return errors.New("engine is closed")
	}
	index := slices.IndexFunc(e.state.Attachments, func(a contracts.Attachment) bool { return a.ID == attachmentID })
	if index < 0 {
		return nil
	}
	item := e.state.Attachments[index]
	used, err := e.attachmentReferencedLocked(ctx, item.ID)
	if err != nil {
		return err
	}
	if used {
		return nil
	}
	before := e.state.Attachments
	e.state.Attachments = slices.Delete(slices.Clone(before), index, index+1)
	if err := e.persistLocked(); err != nil {
		e.state.Attachments = before
		return err
	}
	e.removeAttachmentFile(item)
	e.publishLocked(contracts.Event{Kind: "attachments.released", ResourceID: item.ID})
	return nil
}

func (e *Engine) attachmentReferencedLocked(ctx context.Context, attachmentID string) (bool, error) {
	// IDs also occur in managed paths sent to tools. Inspecting saved text keeps
	// fork/context/tool-result references, not just visible attachment blocks.
	contains := func(value any) (bool, error) {
		data, err := json.Marshal(value)
		return bytes.Contains(data, []byte(attachmentID)), err
	}
	if used, err := contains(e.state.WorkflowRuns); used || err != nil {
		return used, err
	}
	for _, session := range e.state.Sessions {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		var disk sessionDisk
		if e.loadedSessions[session.ID] {
			disk = sessionDisk{Messages: e.state.Messages[session.ID], History: e.history[session.ID], Context: e.context[session.ID], ContextMemory: e.contextMemories[session.ID]}
			for _, queued := range e.state.Queue {
				if queued.SessionID == session.ID {
					disk.Queue = append(disk.Queue, queued)
				}
			}
		} else {
			var err error
			err = e.withStateUnlocked(true, func() error { disk, err = e.readSessionDisk(session, e.sessionRecords[session.ID]); return err })
			if err != nil {
				return false, err
			}
		}
		if used, err := contains(disk); used || err != nil {
			return used, err
		}
	}
	return false, nil
}

func (e *Engine) liveCleanupRecordLocked(sessionID string) sessionDisk {
	disk := sessionDisk{Messages: e.state.Messages[sessionID], History: e.history[sessionID], Context: e.context[sessionID], ContextMemory: e.contextMemories[sessionID]}
	for _, run := range e.state.Runs {
		if run.SessionID == sessionID {
			disk.Runs = append(disk.Runs, run)
		}
	}
	for _, queued := range e.state.Queue {
		if queued.SessionID == sessionID {
			disk.Queue = append(disk.Queue, queued)
		}
	}
	return disk
}

func (e *Engine) removeAttachmentFile(item contracts.Attachment) {
	if !strings.HasPrefix(item.ID, "attachment-") || !managedResourceComponent(item.ID) || item.AssetRef != managedResourceRef(item.StorageRootID, item.ID) {
		return
	}
	directory, err := e.storage.Resolve(item.StorageRootID)
	if err != nil {
		return
	}
	root, err := managedUploadsRoot(directory)
	if err != nil {
		return
	}
	defer root.Close()
	info, err := root.Lstat(item.ID)
	if err == nil && info.Mode().IsRegular() {
		_ = root.Remove(item.ID)
	}
}
