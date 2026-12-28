package desktop

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"gcode/internal/contracts"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func (c *composerController) chooseAttachments() {
	c.attachmentWork(contracts.AttachmentImportRequest{}, true)
}

func (a *App) attachmentScope() string {
	if a.sessionID != "" {
		return "session:" + a.sessionID
	}
	return "draft:" + strconv.FormatUint(a.draftEpoch, 10)
}

func (c *composerController) dropAttachments(paths []string) {
	c.attachmentWork(contracts.AttachmentImportRequest{Paths: paths}, false)
}

func (c *composerController) attachmentError(message string) {
	if c.side != nil {
		c.side.setFailure(message)
	} else {
		c.setError(message)
	}
}

// Capture the draft before the picker or upload starts. A successful import
// already belongs to the host, even if its destination disappeared meanwhile.
func (c *composerController) beginAttachmentImport() func([]contracts.Attachment, error) {
	a, id, side := c.App, c.sessionID, c.side
	scope, epoch := a.attachmentScope(), a.draftEpoch
	if side != nil {
		side.Importing++
		side.refreshStaged()
	} else {
		if a.attachmentImports == nil {
			a.attachmentImports = make(map[string]int)
		}
		a.attachmentImports[scope]++
		a.refreshStagedComposer()
	}
	return func(items []contracts.Attachment, err error) {
		if side != nil {
			side.Importing--
			defer side.refreshStaged()
			editor := a.messageEditors[id]
			if a.sideComposers[id] != side && (editor == nil || editor.staged != side) {
				a.releaseAttachments(items)
				return
			}
		} else {
			a.attachmentImports[scope]--
			if a.attachmentImports[scope] == 0 {
				delete(a.attachmentImports, scope)
			}
			defer a.refreshStagedComposer()
		}
		if id == "" && epoch != a.draftEpoch || id != "" && !a.hasSession(id) {
			a.releaseAttachments(items)
			return
		}
		if err != nil {
			a.releaseAttachments(items)
			c.attachmentError(err.Error())
			return
		}
		if len(items) == 0 {
			return
		}
		switch {
		case side != nil:
			side.Attachments = append(side.Attachments, items...)
			side.Failure, side.FocusPending = "", true
		case id == a.sessionID:
			a.attachments = append(a.attachments, items...)
			a.focusComposer = true
		default:
			view := a.sessionStates[id]
			view.Attachments = append(view.Attachments, items...)
			a.sessionStates[id] = view
			return
		}
		a.prefetchMedia(attachmentMediaRefs(items))
	}
}

func (c *composerController) attachmentWork(request contracts.AttachmentImportRequest, pick bool) {
	a := c.App
	importer, ok := a.service.(contracts.AttachmentImporter)
	if !ok {
		c.attachmentError("Attachments are unavailable")
		return
	}
	if pick {
		if a.attachmentOpen {
			return
		}
		a.attachmentOpen = true
	}
	request = request.Clone()
	request.SessionID = c.sessionID
	request.ReferenceFiles = true
	finish := c.beginAttachmentImport()
	sessionScope, sessionGeneration := a.captureSessionScope()
	window, ctx, picker := a.win, a.ctx, a.pickAttachmentFiles
	work := func() func() {
		var err error
		if pick {
			switch {
			case picker != nil:
				request.Paths, err = picker()
			case window != nil:
				request.Paths, err = mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Multiple: true})
			default:
				err = errors.New("file selection is unavailable")
			}
		}
		var items []contracts.Attachment
		if err == nil && (len(request.Paths) > 0 || request.Clipboard != nil) {
			items, err = importer.ImportAttachments(ctx, request)
		}
		snapshot, snapshotErr := a.service.Snapshot(ctx, sessionScope...)
		return func() {
			if a.closed {
				return
			}
			if pick {
				a.attachmentOpen = false
			}
			if snapshotErr == nil && a.sessionGenerationCurrent(sessionGeneration, sessionScope) {
				a.apply(snapshot)
			}
			finish(items, err)
		}
	}
	if window == nil {
		work()()
		return
	}
	go func() { commit := work(); window.Update(commit) }()
}

func (c *composerController) pasteAttachments(services ui.Clipboard) bool {
	formats := services.Formats()
	for _, preferred := range []transfer.Format{transfer.FileList, transfer.PNG} {
		for _, format := range formats {
			if format != preferred {
				continue
			}
			data := services.Data(preferred)
			if preferred == transfer.FileList {
				paths, err := data.Files()
				if err == nil && len(paths) > 0 {
					c.dropAttachments(paths)
					return true
				}
			} else if bytes, err := data.Read(transfer.PNG); err == nil && len(bytes) > 0 {
				c.attachmentWork(contracts.AttachmentImportRequest{Clipboard: &contracts.ClipboardAttachment{Name: "Image.png", MIME: "image/png", Data: bytes}}, false)
				return true
			}
		}
	}
	return false
}

func attachmentMediaRefs(items []contracts.Attachment) []string {
	var refs []string
	for _, attachment := range items {
		if strings.HasPrefix(attachment.MIME, "image/") {
			refs = append(refs, attachment.AssetRef)
		}
	}
	return refs
}

// Only the conversations currently shown in a pane and the composer need
// their previews preloaded. Loaded history that is no longer on screen keeps
// its messages in the snapshot but not its decoded pictures in memory.
func (a *App) visibleMediaRefs(snapshot contracts.Snapshot) []string {
	shown := map[string]bool{}
	for _, id := range a.paneRegion().sessions {
		if id != "" {
			shown[id] = true
		}
	}
	if a.sessionID != "" {
		shown[a.sessionID] = true
	}
	var items []contracts.Attachment
	for id, messages := range snapshot.Messages {
		if !shown[id] {
			continue
		}
		for _, message := range messages {
			for _, block := range message.Blocks {
				if block.Attachment != nil {
					items = append(items, *block.Attachment)
				}
			}
		}
	}
	for _, queued := range snapshot.Queue {
		if queued.SessionID == "" || shown[queued.SessionID] {
			items = append(items, queued.Attachments...)
		}
	}
	return attachmentMediaRefs(items)
}

// Preload only a small trailing window; repeated state snapshots must not refill
// the cache with every historical image. Visible cache misses use the same queue.
func (a *App) prefetchMedia(refs []string) {
	if len(refs) > 16 {
		refs = refs[len(refs)-16:]
	}
	for _, ref := range refs {
		a.requestMedia(ref, false)
	}
}

func (a *App) reconcileMediaRefs(refs []string) {
	wanted := make(map[string]bool, len(refs))
	for _, ref := range refs {
		wanted[ref] = true
	}
	for _, state := range a.sessionStates {
		for _, ref := range attachmentMediaRefs(state.Attachments) {
			wanted[ref] = true
		}
	}
	for _, state := range a.sideComposers {
		for _, ref := range attachmentMediaRefs(state.Attachments) {
			wanted[ref] = true
		}
	}
	for ref := range a.mediaSeen {
		if !wanted[ref] {
			delete(a.mediaSeen, ref)
			delete(a.mediaAttempts, ref)
		}
	}
	a.mediaQueue = slices.DeleteFunc(a.mediaQueue, func(ref string) bool {
		if wanted[ref] {
			return false
		}
		delete(a.mediaLoading, ref)
		return true
	})
}

func (a *App) requestMedia(ref string, visible bool) {
	if a.closed || ref == "" || strings.HasPrefix(ref, "asset://") || strings.HasPrefix(ref, "data:") || hasMedia(ref) {
		return
	}
	if a.mediaLoading[ref] {
		if visible {
			if index := slices.Index(a.mediaQueue, ref); index > 0 {
				copy(a.mediaQueue[1:index+1], a.mediaQueue[:index])
				a.mediaQueue[0] = ref
			}
		}
		return
	}
	if _, ok := a.service.(contracts.ResourceService); !ok {
		return
	}
	if !visible && a.mediaSeen[ref] {
		return
	}
	if visible && time.Since(a.mediaAttempts[ref]) < time.Second {
		return
	}
	if len(a.mediaQueue) >= 64 {
		return
	}
	if a.mediaLoading == nil {
		a.mediaLoading = make(map[string]bool)
	}
	a.mediaLoading[ref] = true
	if visible {
		a.mediaQueue = append([]string{ref}, a.mediaQueue...)
	} else {
		a.mediaQueue = append(a.mediaQueue, ref)
	}
	a.startMediaWork()
}

func (a *App) startMediaWork() {
	reader, ok := a.service.(contracts.ResourceService)
	if !ok {
		return
	}
	for a.mediaActive < 4 && len(a.mediaQueue) > 0 {
		ref := a.mediaQueue[0]
		a.mediaQueue = a.mediaQueue[1:]
		if a.mediaSeen == nil {
			a.mediaSeen = make(map[string]bool)
			a.mediaAttempts = make(map[string]time.Time)
		}
		a.mediaSeen[ref] = true
		a.mediaAttempts[ref] = time.Now()
		a.mediaActive++
		window, ctx := a.win, a.ctx
		work := func() media {
			data, err := reader.ReadResource(ctx, ref)
			if err != nil {
				return media{}
			}
			prefix := bytes.TrimSpace(data)
			return decodeMedia(data, bytes.HasPrefix(prefix, []byte("<svg")) || bytes.HasPrefix(prefix, []byte("<?xml")))
		}
		commit := func(result media) {
			a.mediaActive--
			delete(a.mediaLoading, ref)
			if a.closed {
				return
			}
			storeMedia(ref, result)
			a.publishMediaUpdate()
			if ref == a.imageRef && a.imageOpen {
				a.refreshImageMedia()
			}
			a.startMediaWork()
		}
		if window == nil {
			commit(work())
		} else {
			go func() { result := work(); window.Update(func() { commit(result) }) }()
		}
	}
}

func (c *composerController) removeAttachment(id string) {
	items := &c.App.attachments
	refresh := c.refreshStagedComposer
	if c.side != nil {
		items, refresh = &c.side.Attachments, c.side.refreshStaged
	}
	for i, item := range *items {
		if item.ID == id {
			*items = slices.Delete(*items, i, i+1)
			refresh()
			c.releaseAttachments([]contracts.Attachment{item})
			return
		}
	}
}

// The UI retains ownership until the worker acknowledges the batch. A full
// command channel delays cleanup until the next completion frees a slot.
type attachmentReleases struct {
	pending map[string]bool
	active  releaseBatch
}

type releaseBatch []string

func (ids releaseBatch) Freeze() contracts.Operation { return slices.Clone(ids) }

func (ids releaseBatch) Apply(ctx context.Context, service contracts.Mutations) error {
	var result error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return errors.Join(result, err)
		}
		if err := service.ReleaseAttachment(ctx, contracts.ReleaseAttachment{ID: id}); err != nil {
			result = errors.Join(result, err)
		}
	}
	return result
}

func (a *App) releaseAttachments(items []contracts.Attachment) {
	q := &a.attachmentReleases
	for _, item := range items {
		if item.ID == "" || q.pending[item.ID] || slices.Contains(q.active, item.ID) || a.attachmentInDraft(item.ID) {
			continue
		}
		if q.pending == nil {
			q.pending = make(map[string]bool)
		}
		q.pending[item.ID] = true
	}
	a.dispatchAttachmentReleases()
}

func (a *App) takeAttachmentReleases() releaseBatch {
	q := &a.attachmentReleases
	ids := make(releaseBatch, 0, len(q.pending))
	for id := range q.pending {
		if !a.attachmentInDraft(id) {
			ids = append(ids, id)
		}
	}
	q.pending = nil
	return ids
}

func (a *App) dispatchAttachmentReleases() {
	q := &a.attachmentReleases
	if a.closed || len(q.pending) == 0 || len(q.active) != 0 || a.jobs != nil && len(a.jobs) == cap(a.jobs) {
		return
	}
	q.active = a.takeAttachmentReleases()
	if len(q.active) != 0 {
		a.dispatchWithResult(q.active, func(error) bool {
			q.active = nil
			return false
		})
	}
}

func (a *App) attachmentInDraft(id string) bool {
	contains := func(items []contracts.Attachment) bool {
		for _, item := range items {
			if item.ID == id {
				return true
			}
		}
		return false
	}
	if contains(a.attachments) {
		return true
	}
	for _, state := range a.sessionStates {
		if contains(state.Attachments) {
			return true
		}
	}
	for _, state := range a.sideComposers {
		if contains(state.Attachments) {
			return true
		}
	}
	for _, editor := range a.messageEditors {
		if editor.staged != nil && contains(editor.staged.Attachments) {
			return true
		}
	}
	for _, send := range a.localSends {
		if contains(send.command.Attachments) {
			return true
		}
	}
	return false
}
