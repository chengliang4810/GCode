package engine

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"gcode/internal/attachmentio"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const resourcePrefix = "resource://managed/"

func (e *Engine) ImportAttachments(ctx context.Context, request contracts.AttachmentImportRequest) ([]contracts.Attachment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	files, err := attachmentio.Plan(request)
	if err != nil {
		return nil, err
	}
	request = request.Clone()
	type stagedFile struct {
		name  string
		data  []byte
		index int
	}
	var staged []stagedFile
	attachments := make([]contracts.Attachment, len(files))
	remaining := int64(contracts.MaxAttachmentBatchBytes)
	if request.Clipboard != nil {
		remaining -= int64(len(request.Clipboard.Data))
	}
	for index, file := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if file.Reference {
			attachments[index] = contracts.Attachment{
				ID: id("attachment"), Name: file.Name, LocalPath: file.Path, Size: file.Size, Status: "ready",
			}
			continue
		}
		f, size, err := attachmentio.Open(file, remaining)
		if err != nil {
			return nil, err
		}
		data, readErr := attachmentio.Read(f, size, min(remaining, int64(contracts.MaxAttachmentBytes)))
		_ = f.Close()
		if readErr != nil {
			return nil, readErr
		}
		remaining -= int64(len(data))
		staged = append(staged, stagedFile{name: file.Name, data: data, index: index})
	}
	if request.Clipboard != nil {
		data := request.Clipboard.Data
		staged = append(staged, stagedFile{name: request.Clipboard.Name, data: data, index: len(attachments)})
		attachments = append(attachments, contracts.Attachment{})
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return nil, err
	}
	rootID := e.storage.ActiveRootID()
	if request.SessionID != "" {
		index := e.sessionIndex(request.SessionID)
		if index < 0 {
			return nil, errors.New("source session not found")
		}
		session := e.state.Sessions[index]
		rootID = session.StorageRootID
	}
	var uploads *os.Root
	for index := range attachments {
		attachments[index].StorageRootID = rootID
	}
	var paths []string
	cleanup := func() {
		if uploads != nil {
			for _, path := range paths {
				_ = uploads.Remove(path)
			}
		}
	}
	err = e.withStateUnlocked(true, func() error {
		if len(staged) == 0 {
			return nil
		}
		directory, err := e.storage.Resolve(rootID)
		if err != nil {
			return err
		}
		uploads, err = managedUploadsRoot(directory)
		if err != nil {
			return err
		}
		for _, file := range staged {
			key := id("attachment")
			// Keep common file extensions so agent tools can select the right reader.
			if ext := filepath.Ext(file.name); managedResourceComponent(ext) {
				key += ext
			}
			mime := http.DetectContentType(file.data)
			item := contracts.Attachment{ID: key, StorageRootID: rootID, Name: file.name, MIME: mime, Size: int64(len(file.data)), Status: "ready", AssetRef: managedResourceRef(rootID, key)}
			if strings.HasPrefix(mime, "image/") {
				config, _, err := image.DecodeConfig(bytes.NewReader(file.data))
				if err != nil {
					cleanup()
					return err
				}
				if config.Width > contracts.MaxAttachmentImageDimension || config.Height > contracts.MaxAttachmentImageDimension || config.Width*config.Height > contracts.MaxAttachmentImagePixels {
					cleanup()
					return errors.New("image dimensions are too large")
				}
				item.Width, item.Height = config.Width, config.Height
			}
			target, err := uploads.OpenFile(key, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				cleanup()
				return err
			}
			paths = append(paths, key)
			_, writeErr := target.Write(file.data)
			closeErr := target.Close()
			if err := errors.Join(writeErr, closeErr); err != nil {
				cleanup()
				return err
			}
			attachments[file.index] = item
		}
		return nil
	})
	if uploads != nil {
		defer uploads.Close()
	}
	if err != nil {
		return nil, err
	}
	before := len(e.state.Attachments)
	e.state.Attachments = append(e.state.Attachments, attachments...)
	if err := e.persistLocked(); err != nil {
		e.state.Attachments = e.state.Attachments[:before]
		cleanup()
		return nil, err
	}
	e.publishLocked(contracts.Event{Kind: "attachments.imported"})
	return attachments, nil
}

func (e *Engine) ReadResource(ctx context.Context, ref string) ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return nil, err
	}
	var data []byte
	err := e.withStateUnlocked(true, func() error {
		var err error
		data, err = e.resourceLocked(ref)
		return err
	})
	return data, err
}
func (e *Engine) resourceLocked(ref string) ([]byte, error) {
	file, err := e.openResourceLocked(ref)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return readManagedResource(file)
}

func readManagedResource(file io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(file, contracts.MaxAttachmentBytes+1))
	if len(data) > contracts.MaxAttachmentBytes {
		return nil, errors.New("managed resource exceeds size limit")
	}
	return data, err
}

// Open through os.Root before exposing a host path, preserving the same
// registered-root and symlink boundary used by resource reads.
func (e *Engine) openResourceLocked(ref string) (*os.File, error) {
	if !strings.HasPrefix(ref, resourcePrefix) {
		return nil, errors.New("unknown resource")
	}
	parts := strings.Split(strings.TrimPrefix(ref, resourcePrefix), "/")
	if len(parts) != 2 || !managedResourceComponent(parts[0]) || !managedResourceComponent(parts[1]) {
		return nil, errors.New("invalid managed resource")
	}
	directory, err := e.storage.Resolve(parts[0])
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	uploads, err := openManagedUploads(root)
	if err != nil {
		return nil, err
	}
	defer uploads.Close()
	file, size, err := e.openWorkspaceFile(uploads, parts[1])
	if err != nil {
		return nil, err
	}
	if size > contracts.MaxAttachmentBytes {
		_ = file.Close()
		return nil, errors.New("managed resource exceeds size limit")
	}
	return file, nil
}

func managedResourceRef(rootID, key string) string { return resourcePrefix + rootID + "/" + key }

func managedResourceComponent(value string) bool {
	if value == "" || value == "." || value == ".." {
		return false
	}
	for _, char := range value {
		if char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || char == '-' || char == '_' || char == '.' {
			continue
		}
		return false
	}
	return true
}

func managedUploadsRoot(directory string) (*os.Root, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := root.MkdirAll("uploads", 0700); err != nil {
		return nil, err
	}
	return openManagedUploads(root)
}

func openManagedUploads(root *os.Root) (*os.Root, error) {
	info, err := root.Lstat("uploads")
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("managed uploads must be a directory")
	}
	uploads, err := root.OpenRoot("uploads")
	if err != nil {
		return nil, err
	}
	opened, err := uploads.Stat(".")
	if err == nil && os.SameFile(info, opened) {
		return uploads, nil
	}
	uploads.Close()
	if err != nil {
		return nil, err
	}
	return nil, errors.New("managed uploads directory changed while opening it")
}

func (e *Engine) inputMessageLocked(text string, attachments []contracts.Attachment) (model.Message, error) {
	var message model.Message
	err := e.withStateUnlocked(false, func() error {
		var err error
		message, err = e.inputMessage(text, attachments)
		return err
	})
	return message, err
}

// The transaction gate keeps the attachment catalog stable during resource I/O.
func (e *Engine) inputMessage(text string, attachments []contracts.Attachment) (model.Message, error) {
	message := model.Message{Role: "user", Text: text, UserInput: true, InputIDs: []string{id("input")}}
	if len(attachments) > contracts.MaxAttachmentCount {
		return message, errors.New("too many attachments")
	}
	for _, input := range attachments {
		var stored *contracts.Attachment
		for i := range e.state.Attachments {
			if e.state.Attachments[i].ID == input.ID {
				stored = &e.state.Attachments[i]
				break
			}
		}
		if stored == nil {
			return message, errors.New("attachment not found")
		}
		if stored.LocalPath != "" {
			message.Text += fmt.Sprintf("\n\n<attachment name=%q path=%q />", stored.Name, stored.LocalPath)
			continue
		}
		file, err := e.openResourceLocked(stored.AssetRef)
		if err != nil {
			return message, err
		}
		path := file.Name()
		isImage := strings.HasPrefix(stored.MIME, "image/")
		var data []byte
		if isImage {
			data, err = readManagedResource(file)
		}
		if err := errors.Join(err, file.Close()); err != nil {
			return message, err
		}
		if isImage {
			message.Images = append(message.Images, (model.Image{
				MIME: stored.MIME, Data: base64.StdEncoding.EncodeToString(data),
				Width: stored.Width, Height: stored.Height,
			}).WithCachedHashes())
			message.Text += fmt.Sprintf("\n\n<attachment name=%q path=%q image=%q />", stored.Name, path, "original")
		} else {
			message.Text += fmt.Sprintf("\n\n<attachment name=%q path=%q />", stored.Name, path)
		}
	}
	return message, nil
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
	for _, session := range e.state.Sessions {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		var disk sessionDisk
		if e.loadedSessions[session.ID] {
			disk = sessionDisk{Messages: e.state.Messages[session.ID], History: e.history[session.ID], Context: e.context[session.ID]}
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
	disk := sessionDisk{Messages: e.state.Messages[sessionID], History: e.history[sessionID], Context: e.context[sessionID]}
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
