package engine

import (
	"context"
	"errors"
	"slices"

	"gcode/internal/attachmentio"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/workspace"
)

func (e *Engine) uploads() workspace.Uploads {
	return workspace.Uploads{Roots: e.storage, Files: e.Files}
}

func (e *Engine) attachmentRootLocked(ctx context.Context, id string) (string, error) {
	if err := e.checkLocked(ctx); err != nil {
		return "", err
	}
	if id == "" {
		return e.storage.ActiveRootID(), nil
	}
	index := e.state.SessionIndex(id)
	if index < 0 {
		return "", errors.New("source session not found")
	}
	return e.state.Sessions[index].StorageRootID, nil
}

func (e *Engine) ImportAttachments(ctx context.Context, request contracts.AttachmentImportRequest) (items []contracts.Attachment, err error) {
	e.mu.Lock()
	root, err := e.attachmentRootLocked(ctx, request.SessionID)
	if err != nil {
		e.mu.Unlock()
		return nil, err
	}
	e.wg.Add(1)
	e.mu.Unlock()
	defer e.wg.Done()
	batch, err := e.uploads().Stage(ctx, root, request.Clone())
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, batch.Close()) }()
	e.mu.Lock()
	defer e.mu.Unlock()
	current, err := e.attachmentRootLocked(ctx, request.SessionID)
	if err != nil {
		return nil, err
	}
	if current != root {
		return nil, errors.New("attachment storage changed during import")
	}
	before := e.state.Attachments
	e.state.Attachments = append(e.state.Attachments, batch.Items...)
	if err = e.persistLocked(); err != nil {
		e.state.Attachments = before
		return nil, err
	}
	batch.Commit()
	e.publishLocked(contracts.Event{Kind: contracts.EventAttachmentsImported})
	return batch.Items, nil
}

func (e *Engine) ReadResource(ctx context.Context, ref string) ([]byte, error) {
	e.mu.Lock()
	if err := e.checkLocked(ctx); err != nil {
		e.mu.Unlock()
		return nil, err
	}
	e.wg.Add(1)
	e.mu.Unlock()
	defer e.wg.Done()
	return e.uploads().Read(ref)
}
func (e *Engine) inputMessageLocked(text string, attachments []contracts.Attachment) (model.Message, error) {
	if len(attachments) == 0 {
		return e.uploads().Input(text, nil)
	}
	var message model.Message
	err := e.withStateUnlocked(false, func() error {
		var err error
		message, err = e.uploads().Input(text, attachments)
		return err
	})
	return message, err
}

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
	used, err := e.journal.AttachmentReferenced(ctx, item.ID)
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
	if item.AssetRef == attachmentio.ManagedRef(item.StorageRootID, item.ID) {
		if err := e.uploads().Remove(item.StorageRootID, item.ID); err != nil {
			e.state.Attachments = before
			return errors.Join(err, e.persistLocked())
		}
	}
	e.publishLocked(contracts.Event{Kind: contracts.EventAttachmentsReleased, ResourceID: item.ID})
	return nil
}
