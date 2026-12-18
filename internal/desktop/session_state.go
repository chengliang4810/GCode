package desktop

import (
	"cmp"
	"errors"
	"slices"
	"strings"

	"gcode/internal/contracts"
)

// An empty ProjectID is an explicit project opt-out, distinct from no bookmark.
type canvasTarget struct {
	ProjectID, DeviceID, ProjectDeviceID string
}

func (a *App) rememberCanvasTarget() {
	a.canvasTarget = &canvasTarget{ProjectID: a.projectID, DeviceID: a.deviceID}
	for _, project := range a.state.Projects {
		if project.ID == a.projectID {
			a.canvasTarget.ProjectDeviceID = project.DeviceID
			return
		}
	}
}

func (a *App) invalidateCanvasCloudTarget(session contracts.Session) {
	target := a.canvasTarget
	if target == nil || !footerCloudDevice(target.DeviceID) {
		return
	}
	if !footerCloudDevice(target.ProjectDeviceID) && (session.ProjectID != target.ProjectID || session.DeviceID != target.ProjectDeviceID) {
		// The source forgets its synthetic Cloud checkout on a project
		// or effective-host change; it cannot silently return afterward.
		target.DeviceID = target.ProjectDeviceID
	}
}

func (a *App) restoreCanvasTarget() {
	if a.canvasTarget == nil {
		return
	}
	target := *a.canvasTarget
	a.canvasTarget = nil
	pickedDevice := target.DeviceID
	syntheticCloud := footerCloudDevice(target.DeviceID) && target.ProjectDeviceID != "" && !footerCloudDevice(target.ProjectDeviceID)
	if syntheticCloud {
		pickedDevice = target.ProjectDeviceID
	}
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
			// Effective device follows the chosen project's host. Only the same
			// project/host may retain its synthetic Cloud checkout display.
			device = picked.DeviceID
			if syntheticCloud && picked.ID == target.ProjectID && picked.DeviceID == target.ProjectDeviceID {
				device = target.DeviceID
			}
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

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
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
	discarded := a.sessionStates[""].Attachments
	if a.sessionID == "" {
		discarded = append(discarded, a.attachments...)
	}
	a.draftEpoch++
	a.pendingNew = false
	a.pendingNewRequestID = ""
	delete(a.pendingSends, "")
	a.localSends = slices.DeleteFunc(a.localSends, func(send *localSend) bool { return send.message.SessionID == "" })
	a.footerGit.Requested, a.footerGit.Branch = false, ""
	a.footerGit.PendingRef, a.footerGit.CursorRef = "", ""
	a.footerGit.setRefOpen(false)
	a.navigate("chat")
	a.draft = ""
	a.attachments = nil
	a.annotations = nil
	a.refreshStagedComposer()
	a.workspace.ResetAnnotations()
	a.drafts[""] = ""
	if a.messageDrafts != nil {
		a.messageDrafts.set("", "")
	}
	delete(a.sessionStates, "")
	a.releaseAttachments(discarded)
	a.footerGit.refreshRefView()
}

func (a *App) newProjectConversation(projectID string) {
	for _, project := range a.state.Projects {
		if project.ID != projectID {
			continue
		}
		// Opening the canvas can restore its previous project bookmark.
		// Apply this explicit destination after that navigation has finished.
		a.newConversation()
		a.projectID, a.deviceID, a.branch = project.ID, project.DeviceID, project.Branch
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
	project, _ := a.footerGitProject()
	a.projectID, a.branch = "", ""
	a.projectMenuSignal().Set(false)
	a.branchMenu = false
	// A synthetic Cloud destination requires a project repository. Keep its
	// underlying host when removing that repository from the blank canvas.
	if footerCloudDevice(a.deviceID) {
		a.deviceID = project.DeviceID
		if a.deviceID == "" {
			a.deviceID = "local"
		}
	}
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
	if a.sessionStates == nil {
		a.sessionStates = make(map[string]sessionViewState)
	}
	a.drafts[a.sessionID] = a.draft
	a.saveMessageDraft(a.sessionID, a.draft)
	view := sessionViewState{Draft: a.draft, Attachments: append([]contracts.Attachment(nil), a.attachments...), Annotations: append([]contracts.Annotation(nil), a.annotations...), Files: a.files, Right: a.right, RightExpanded: a.rightExpanded, PanelOpened: a.panelOpened}
	// The reading position belongs to the conversation, not to the leaf that
	// held it: a selection that already left the leaf (it was closed first)
	// keeps the scroll the conversation remembered instead of erasing it with
	// nothing (section 10).
	if scroll := a.scrollOf(a.sessionID); scroll != nil {
		view.Messages = scroll
	} else if previous, ok := a.sessionStates[a.sessionID]; ok {
		view.Messages = previous.Messages
	}
	a.sessionStates[a.sessionID] = view
}
func (a *App) restoreSessionView(id string) {
	v, exists := a.sessionStates[id]
	if !exists && a.localMessageDraft(id) {
		v.Draft = a.messageDrafts.get(id)
	}
	a.draft = v.Draft
	a.attachments = append([]contracts.Attachment(nil), v.Attachments...)
	a.prefetchMedia(attachmentMediaRefs(a.attachments))
	a.annotations = append([]contracts.Annotation(nil), v.Annotations...)
	a.refreshStagedComposer()
	indices := make([]uint32, 0, len(a.annotations))
	for _, annotation := range a.annotations {
		indices = append(indices, annotation.Index)
	}
	a.workspace.ReserveAnnotationIndices(indices)
	a.workspace.KeepAnnotations(indices)
	a.files = v.Files
	a.right = v.Right
	a.setWorkspaceExpanded(id != "" && v.Right && v.RightExpanded)
	a.panelOpened = v.PanelOpened
	if a.panelOpened == [3]uint64{} {
		a.panelOpened = [3]uint64{1, 2, 3}
	}
}
func (a *App) commandFinished(cmd contracts.Command, err error) {
	if cmd.Kind == "resource.skill.preview" {
		if p := &a.capabilityUI.skillPreview; err != nil && p.requestID == cmd.ID {
			p.requestID, p.err = "", err.Error()
			a.capabilityUI.refreshSkillImport()
		}
		return
	}
	if cmd.Send != nil && cmd.Send.ReplaceMessageID != "" {
		if state := &a.messageEditor; state.requestID == cmd.Send.RequestID {
			state.requestID = ""
			if err == nil {
				*state = messageEditorState{}
			} else {
				state.err = err.Error()
			}
			a.publishTranscriptUpdates()
		}
		return
	}
	a.localSendFinished(cmd, err)
	if a.questionCommandFinished(cmd, err) {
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
	if cmd.Kind == "message.send" && cmd.Send != nil {
		if pending, ok := a.pendingSends[cmd.Send.SessionID]; ok && pending.RequestID == cmd.Send.RequestID {
			primaryCurrent = cmd.Send.SessionID != "" || pending.DraftEpoch == a.draftEpoch
			delete(a.pendingSends, cmd.Send.SessionID)
		}
	}
	if a.projectCommandFinished(cmd, err) {
		return
	}
	if err != nil && cmd.Kind == "session.update" && cmd.Session != nil && a.sidebarUI.revealID == cmd.Session.ID {
		a.sidebarUI.revealID, a.sidebarUI.revealGroup = "", ""
	}
	if a.composerFooterGitCommandFinished(cmd, err) || a.footerUsageCommandFinished(cmd, err) {
		return
	}
	if a.integrationCommandFinished(cmd, err) {
		return
	}
	if a.sideCommandFinished(cmd, err) {
		return
	}
	if cmd.Kind == "message.send" && cmd.Send != nil && (!primaryCurrent || cmd.Send.SessionID != "" && !a.hasSession(cmd.Send.SessionID)) {
		return
	}
	if cmd.Kind == "settings.update" {
		if a.settingsPending > 0 {
			a.settingsPending--
		}
		if a.settingsPending == 0 {
			a.desiredSettings = nil
			a.state.Settings = copySettings(a.authoritativeSettings)
			a.syncNativeAppearance()
			a.syncNativeLanguage()
			a.refreshBackground()
		}
	}
	if cmd.Kind == "session.acknowledge" {
		// Clearing a seen failure is bookkeeping the user never asked for: a
		// host that cannot settle it must not interrupt with an error.
		return
	}
	if err == nil || editorHandledError {
		return
	}
	if errors.Is(err, contracts.ErrSettingsChanged) {
		a.setError(a.t("Settings changed elsewhere. Review the latest settings and try again."))
		return
	}
	if cmd.Send == nil || a.localSendByRequest(cmd.Send.RequestID) == nil {
		a.setError(err.Error())
	}
	if cmd.Kind == "message.send" && cmd.Send != nil {
		req := cmd.Send
		text := req.Text
		for i := len(req.Annotations) - 1; i >= 0; i-- {
			text = strings.TrimSuffix(text, "\n\n"+req.Annotations[i].Link())
		}
		if req.SessionID == "" {
			a.pendingNew = false
			a.pendingNewRequestID = ""
			// The session was never minted: the composer returns to the
			// canvas along the same dock clock it left on.
			a.launchingNewSession = false
			projectID := req.ProjectID
			if projectID == "" {
				projectID = cmd.ProjectID
			}
			if req.Checkout != nil && a.sessionID == "" && a.projectID == projectID {
				a.ensureComposerFooterRefs(true)
			}
		}
		if a.sessionID == req.SessionID {
			if a.draft == "" && len(a.attachments) == 0 && len(a.annotations) == 0 {
				a.draft = text
				a.saveMessageDraft(req.SessionID, text)
				a.attachments = append([]contracts.Attachment(nil), req.Attachments...)
				a.annotations = append([]contracts.Annotation(nil), req.Annotations...)
				a.refreshStagedComposer()
			}
		} else {
			if a.sessionStates == nil {
				a.sessionStates = make(map[string]sessionViewState)
			}
			v := a.sessionStates[req.SessionID]
			if v.Draft == "" && len(v.Attachments) == 0 && len(v.Annotations) == 0 {
				v.Draft = text
				v.Attachments = append([]contracts.Attachment(nil), req.Attachments...)
				v.Annotations = append([]contracts.Annotation(nil), req.Annotations...)
				a.sessionStates[req.SessionID] = v
				a.drafts[req.SessionID] = text
				a.saveMessageDraft(req.SessionID, text)
			}
		}
	}
}

func (a *App) selectedModel() contracts.Model {
	for _, m := range a.state.Models {
		if m.ID == a.modelID {
			return m
		}
	}
	return contracts.Model{}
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
		a.dispatch(contracts.Command{Kind: "session.update", Session: &contracts.SessionUpdate{ID: a.sessionID, ModelID: &model, ReasoningLevel: &reasoning}})
	}
}

func (a *App) normalizeReasoning() {
	a.centralControls().normalizeReasoning()
}
