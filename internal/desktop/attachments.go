package desktop

import (
	"bytes"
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

func (a *App) chooseAttachments() { a.attachmentWork(contracts.AttachmentImportRequest{}, true) }

func (a *App) attachmentScope() string {
	if a.sessionID != "" {
		return "session:" + a.sessionID
	}
	return "draft:" + strconv.FormatUint(a.draftEpoch, 10)
}
func (a *App) importAttachments(request contracts.AttachmentImportRequest) {
	a.attachmentWork(request, false)
}

func (a *App) attachmentWork(request contracts.AttachmentImportRequest, pick bool) {
	importer, ok := a.service.(contracts.AttachmentImporter)
	if !ok {
		a.setError("Attachments are unavailable")
		return
	}
	request = request.Clone()
	request.SessionID = a.sessionID
	request.ReferenceFiles = true
	if pick && a.attachmentOpen {
		return
	}
	a.attachmentOpen = pick
	scope, epoch := a.attachmentScope(), a.draftEpoch
	sessionScope, sessionGeneration := a.captureSessionScope()
	if a.attachmentImports == nil {
		a.attachmentImports = make(map[string]int)
	}
	a.attachmentImports[scope]++
	a.refreshStagedComposer()
	origin, window, ctx, picker := a.sessionID, a.win, a.ctx, a.pickAttachmentFiles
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
			a.attachmentOpen = false
			a.attachmentImports[scope]--
			defer a.refreshStagedComposer()
			if a.attachmentImports[scope] == 0 {
				delete(a.attachmentImports, scope)
			}
			if origin == "" && epoch != a.draftEpoch {
				a.releaseAttachments(items)
				return
			}
			if err != nil {
				a.setError(err.Error())
				return
			}
			if snapshotErr == nil && a.sessionGenerationCurrent(sessionGeneration, sessionScope) {
				a.apply(snapshot)
			}
			if origin != "" && !a.hasSession(origin) {
				a.releaseAttachments(items)
				return
			}
			if origin == a.sessionID {
				a.attachments = append(a.attachments, items...)
				a.prefetchMedia(attachmentMediaRefs(items))
				a.focusComposer = len(items) > 0
			} else {
				if a.sessionStates == nil {
					a.sessionStates = make(map[string]sessionViewState)
				}
				view := a.sessionStates[origin]
				view.Attachments = append(view.Attachments, items...)
				a.sessionStates[origin] = view
			}
		}
	}
	if window == nil {
		work()()
		return
	}
	go func() { commit := work(); window.Update(commit) }()
}

func (a *App) pasteAttachments(services ui.Clipboard) bool {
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
					a.importAttachments(contracts.AttachmentImportRequest{Paths: paths})
					return true
				}
			} else if bytes, err := data.Read(transfer.PNG); err == nil && len(bytes) > 0 {
				a.importAttachments(contracts.AttachmentImportRequest{Clipboard: &contracts.ClipboardAttachment{Name: "Image.png", MIME: "image/png", Data: bytes}})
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

func (a *App) releaseAttachments(items []contracts.Attachment) {
	for _, item := range items {
		if item.ID != "" && !a.attachmentInDraft(item.ID) {
			a.dispatch(contracts.Command{Kind: "attachment.release", ID: item.ID})
		}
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
	for _, send := range a.localSends {
		if send.command.Send != nil && contains(send.command.Send.Attachments) {
			return true
		}
	}
	return false
}
