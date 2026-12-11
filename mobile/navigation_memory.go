package main

import (
	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

// Navigation memory belongs to this window and is keyed by the paired
// endpoint. It contains no copies of transcripts, file contents or credentials.
type deviceNavigation struct {
	conversations map[string]*conversationNavigation
	resumeSession string
	resumeDraft   bool
	newChat       newConversationDraft
	fileProject   string
	fileDir       string
}

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
type conversationNavigation struct {
	draft              *ui.Signal[string]
	historyList        ui.ListState // Keeps the visible row and its inset across mounts.
	attachments        []contracts.Attachment
	pickingAttachments bool
	sendingAttachments bool
}

func (n *conversationNavigation) draftSignal() *ui.Signal[string] {
	if n.draft == nil {
		n.draft = ui.NewSignal("")
	}
	return n.draft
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
	conversations := a.deviceNavigation().conversations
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
