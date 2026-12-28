package desktop

import (
	"cmp"
	"slices"
	"strings"

	"gcode/internal/contracts"
)

// An empty ProjectID is an explicit project opt-out, distinct from no bookmark.
type canvasTarget struct {
	ProjectID, DeviceID string
}

func (a *App) rememberCanvasTarget() {
	a.canvasTarget = &canvasTarget{ProjectID: a.projectID, DeviceID: a.deviceID}
}

func (a *App) restoreCanvasTarget() {
	if a.canvasTarget == nil {
		return
	}
	target := *a.canvasTarget
	a.canvasTarget = nil
	pickedDevice := target.DeviceID
	project, device, branch := "", pickedDevice, ""
	if target.ProjectID != "" {
		projects := slices.Clone(a.state.Projects)
		slices.SortFunc(projects, func(x, y contracts.Project) int {
			if order := cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)); order != 0 {
				return order
			}
			return cmp.Compare(x.ID, y.ID)
		})
		var picked *contracts.Project
		for i := range projects {
			if projects[i].ID == target.ProjectID {
				picked = &projects[i]
				break
			}
		}
		if picked == nil {
			for i := range projects {
				if projects[i].DeviceID == pickedDevice {
					picked = &projects[i]
					break
				}
			}
			if picked == nil && len(projects) > 0 {
				picked = &projects[0]
			}
		}
		if picked != nil {
			project, branch = picked.ID, picked.Branch
			device = picked.DeviceID
		}
	}
	// Returning to the canvas clears the conversation before the layout
	// switch: the conversation still selected belongs to the project being
	// left, and parking it in the target layout's active leaf would evict that
	// leaf's projection only to have the canvas replace it when the selection
	// settles.
	a.sessionID = ""
	// Returning to the canvas can name another project than the one on screen:
	// that is a project switch like the picker's, so the layout being left is
	// saved and the target project's own tree opens with the canvas in its
	// active leaf (section 9).
	if project != a.projectID {
		a.switchPaneLayout(project, false)
	}
	a.deviceID, a.branch = device, branch
}

type sessionViewState struct {
	Annotations   []contracts.Annotation
	Draft         string
	Attachments   []contracts.Attachment
	Files, Right  bool
	RightExpanded bool
	PanelOpened   [3]uint64
	Messages      *transcriptScroll
}

func (a *App) newConversation() {
	if a.deferProviderNavigation(a.newConversation) {
		return
	}
	discarded := a.draftContent("", nil).attachments
	a.draftEpoch++
	a.pendingNew = false
	a.pendingNewRequestID = ""
	delete(a.pendingSends, "")
	a.localSends = slices.DeleteFunc(a.localSends, func(send *localSend) bool {
		if send.message.SessionID != "" {
			return false
		}
		if a.messageDrafts != nil {
			a.messageDrafts.forget(send.command.RequestID)
		}
		if send.failure != "" {
			discarded = append(discarded, send.command.Attachments...)
		}
		return true
	})
	a.footerGit.Requested, a.footerGit.Branch = false, ""
	a.footerGit.PendingRef, a.footerGit.CursorRef = "", ""
	a.footerGit.setRefOpen(false)
	a.navigate("chat")
	a.replaceDraft("", nil, composerDraft{})
	delete(a.sessionStates, "")
	a.publishTranscriptUpdates()
	a.releaseAttachments(discarded)
	a.footerGit.refreshRefView()
}

func (a *App) newProjectConversation(projectID string) {
	if a.deferProviderNavigation(func() { a.newProjectConversation(projectID) }) {
		return
	}
	for _, project := range a.state.Projects {
		if project.ID != projectID {
			continue
		}
		// Opening the canvas can restore its previous project bookmark.
		// Apply this explicit destination after that navigation has finished.
		a.newConversation()
		a.switchPaneLayout(project.ID, false)
		a.deviceID, a.branch = project.DeviceID, project.Branch
		a.projectMenuSignal().Set(false)
		a.deviceMenuSignal().Set(false)
		a.branchMenu = false
		a.syncChatWorkspace()
		a.restoreModelSelection()
		a.normalizeReasoning()
		a.focusComposer = true
		a.footerGit.refreshRefView()
		a.publishTranscriptUpdates()
		return
	}
}

func (a *App) clearComposerProject() {
	if a.sessionID != "" || a.pendingNew {
		return
	}
	a.switchPaneLayout("", false)
	a.branch = ""
	a.projectMenuSignal().Set(false)
	a.branchMenu = false
	a.syncChatWorkspace()
	a.syncComposerFooterGit()
	a.footerGit.refreshRefView()
	a.restoreModelSelection()
	a.publishTranscriptUpdates()
}

// NewConversation opens an empty draft from the native application menu.
func (a *App) NewConversation() { a.newConversation() }

// storeSessionView keeps what the window shows for one conversation, so
// selecting it again finds the same draft, panels and reading position. The
// reading position is the scroll of the leaf holding it.
func (a *App) storeSessionView() {
	a.storeSessionDraft(a.sessionID, a.draft)
	view := a.sessionStates[a.sessionID]
	view.Attachments, view.Annotations = a.attachments, a.annotations
	view.Files, view.Right, view.RightExpanded, view.PanelOpened = a.files, a.right, a.rightExpanded, a.panelOpened
	// The reading position belongs to the conversation, not to the leaf that
	// held it: a selection that already left the leaf (it was closed first)
	// keeps the scroll the conversation remembered instead of erasing it with
	// nothing (section 10).
	if scroll := a.scrollOf(a.sessionID); scroll != nil {
		view.Messages = scroll
	}
	a.sessionStates[a.sessionID] = view
}
func (a *App) restoreSessionView(id string) {
	v, exists := a.sessionStates[id]
	v.Draft = a.sessionDraft(id)
	if exists {
		parked := v
		parked.Draft, parked.Attachments, parked.Annotations = "", nil, nil
		a.sessionStates[id] = parked
	}
	delete(a.drafts, id)
	a.replaceDraft(id, nil, composerDraft{v.Draft, v.Attachments, v.Annotations})
	a.prefetchMedia(attachmentMediaRefs(a.attachments))
	a.files = v.Files
	a.right = v.Right
	a.setWorkspaceExpanded(id != "" && v.Right && v.RightExpanded)
	a.panelOpened = v.PanelOpened
	if a.panelOpened == [3]uint64{} {
		a.panelOpened = [3]uint64{1, 2, 3}
	}
}
func (a *App) commandFinished(cmd contracts.Operation, err error) {
	if cmd, ok := cmd.(contracts.EditQueuedMessage); ok && a.queueEditor.row.ID == cmd.ID && a.queueEditor.row.SessionID == cmd.SessionID && a.queueEditor.busy != nil {
		d := &a.queueEditor
		d.busy.Set(false)
		if err != nil {
			d.failure.Set(a.serviceError(err))
		} else {
			d.open.Set(false)
		}
		return
	}
	send, isSend := cmd.(contracts.SendMessage)
	if isSend && a.messageDrafts != nil {
		defer a.messageDrafts.forget(send.RequestID)
	}
	if isSend && send.ReplaceMessageID != "" {
		if state := a.messageEditors[send.SessionID]; state != nil && state.requestID != "" && state.requestID == send.RequestID {
			state.requestID = ""
			if err == nil {
				delete(a.messageEditors, send.SessionID)
			} else {
				state.err = a.serviceError(err)
			}
			a.publishTranscriptUpdates()
		}
		return
	}
	a.localSendFinished(cmd, err)
	if a.questionCommandFinished(cmd, err) {
		return
	}
	if update, ok := cmd.(contracts.UpdateSettings); ok && a.fileSubagentSaveFinished(update.ID, err) {
		return
	}
	editorHandledError := a.capabilityCommandFinished(cmd, err)
	a.modelSettingsCommandFinished(cmd, err)
	a.settingsImportCommandFinished(cmd, err)
	a.providerImportCommandFinished(cmd, err)
	if a.branchCommandFinished(cmd, err) {
		return
	}
	primaryCurrent := false
	if isSend {
		if pending, ok := a.pendingSends[send.SessionID]; ok && pending.RequestID == send.RequestID {
			primaryCurrent = send.SessionID != "" || pending.DraftEpoch == a.draftEpoch
			delete(a.pendingSends, send.SessionID)
		}
	}
	if a.projectCommandFinished(cmd, err) {
		return
	}
	if cmd, ok := cmd.(contracts.UpdateSession); ok && err != nil && a.sidebarUI.revealID == cmd.ID {
		a.sidebarUI.revealID, a.sidebarUI.revealGroup = "", ""
	}
	if a.integrationCommandFinished(cmd, err) {
		return
	}
	if a.sideCommandFinished(cmd, err) {
		return
	}
	if isSend && (!primaryCurrent || send.SessionID != "" && !a.hasSession(send.SessionID)) {
		// A deleted conversation or discarded canvas no longer offers retry.
		if err != nil && a.localSendByRequest(send.RequestID) == nil {
			a.releaseAttachments(send.Attachments)
		}
		return
	}
	if _, ok := cmd.(contracts.AcknowledgeSession); ok {
		// Clearing a seen failure is bookkeeping the user never asked for: a
		// host that cannot settle it must not interrupt with an error.
		return
	}
	if err == nil || editorHandledError {
		return
	}
	if !isSend || a.localSendByRequest(send.RequestID) == nil {
		a.setError(a.serviceError(err))
	}
	if isSend {
		if send.SessionID == "" {
			a.pendingNew = false
			a.pendingNewRequestID = ""
			// The session was never minted: the composer returns to the
			// canvas along the same dock clock it left on.
			a.launchingNewSession = false
			if send.Checkout != nil && a.sessionID == "" && a.projectID == send.ProjectID {
				a.ensureComposerFooterRefs(true)
			}
		}
		a.restoreRejectedDraft(send, nil)
	}
}

func (a *App) selectedModel() contracts.Model {
	return a.centralControls().selectedModel()
}
func (a *App) modelChanged() {
	a.normalizeReasoning()
	a.refreshStagedComposer()
	if model := a.selectedModel(); model.ID != "" {
		if a.state.Settings.ModelPicker.Selections == nil {
			a.state.Settings.ModelPicker.Selections = make(map[string]contracts.ModelSelection)
		}
		a.state.Settings.ModelPicker.Selections[model.ProviderID] = contracts.ModelSelection{ModelID: model.ID, Reasoning: a.reasoning}
		a.state.Settings.ModelPicker.ProviderID = model.ProviderID
		a.saveSettings()
	}
	if a.sessionID != "" {
		model, reasoning := a.modelID, a.reasoning
		a.dispatch(contracts.UpdateSession{ID: a.sessionID, ModelID: &model, ReasoningLevel: &reasoning})
	}
}

func (a *App) normalizeReasoning() {
	a.centralControls().normalizeReasoning()
}
