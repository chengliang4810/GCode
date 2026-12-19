package main

import (
	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

// Navigation memory belongs to this window and is keyed by the paired
// endpoint. It contains no copies of transcripts, file contents or credentials.
type deviceNavigation struct {
	outbox        []outgoing
	outboxBusy    bool
	conversations map[string]*conversationNavigation
	resumeSession string
	resumeDraft   bool
	newChat       newConversationDraft
	fileProject   string
	fileDir       string
}

type conversationNavigation struct {
	draft              *ui.Signal[string]
	composerRevision   *ui.Signal[uint64]
	historyViewport    *ui.ScrollState
	attachments        []contracts.Attachment
	pickingAttachments bool
	sendingAttachments bool
}

// historyScroll keeps the transcript row and its inset across mounts.
func (n *conversationNavigation) historyScroll() *ui.ScrollState {
	if n.historyViewport == nil {
		n.historyViewport = ui.NewScrollState()
	}
	return n.historyViewport
}

func (n *conversationNavigation) draftSignal() *ui.Signal[string] {
	if n.draft == nil {
		n.draft = ui.NewSignal("")
	}
	return n.draft
}

func (n *conversationNavigation) composerChanges() *ui.Signal[uint64] {
	if n.composerRevision == nil {
		n.composerRevision = ui.NewSignal(uint64(0))
	}
	return n.composerRevision
}

func (n *conversationNavigation) composerChanged() {
	n.composerChanges().Update(func(revision uint64) uint64 { return revision + 1 })
}

func (n *conversationNavigation) clearComposer() {
	n.attachments = nil
	n.pickingAttachments = false
	n.sendingAttachments = false
	n.draftSignal().Set("")
	n.composerChanged()
}

func (a *app) deviceNavigation() *deviceNavigation {
	if a.navigation == nil {
		a.navigation = make(map[string]*deviceNavigation)
	}
	navigation := a.navigation[a.deviceAddress]
	if navigation == nil {
		navigation = &deviceNavigation{conversations: make(map[string]*conversationNavigation)}
		a.navigation[a.deviceAddress] = navigation
	}
	return navigation
}

func (a *app) conversationNavigation(sessionID string) *conversationNavigation {
	return a.deviceNavigation().conversationNavigation(sessionID)
}

func (n *deviceNavigation) conversationNavigation(sessionID string) *conversationNavigation {
	conversations := n.conversations
	view := conversations[sessionID]
	if view == nil {
		view = &conversationNavigation{}
		conversations[sessionID] = view
	}
	return view
}

func (a *app) restoreDeviceView() {
	switch a.screen {
	case screenFiles:
		a.restoreFileDirectory()
	case screenSessions:
		a.resumeConversation()
	}
}

// Request the last visited directory when Files is visible. The host checks
// that the project still exists, even before its streamed list is available.
func (a *app) restoreFileDirectory() {
	if a.fileProjectID != "" || !a.link.connected() {
		return
	}
	navigation := a.deviceNavigation()
	if navigation.fileProject == "" {
		return
	}
	a.fileProjectID = navigation.fileProject
	a.openFileDir(navigation.fileDir)
}
