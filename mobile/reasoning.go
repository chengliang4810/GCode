package main

import (
	"maps"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func composerModelLabel(id string, catalogModel contracts.Model) string {
	if catalogModel.Label != "" {
		return catalogModel.Label
	}
	// Provider-local model IDs omit the prefix the host uses for routing.
	if _, local, ok := strings.Cut(id, "/"); ok && local != "" {
		return local
	}
	return id
}

// matchComposerEffort returns the host catalog's spelling of the selection.
func matchComposerEffort(levels []string, current string) string {
	id := model.EffortID(current)
	for _, level := range levels {
		if model.EffortID(level) == id {
			return level
		}
	}
	return ""
}

func defaultComposerEffort(entry contracts.Model, current string) string {
	if level := matchComposerEffort(entry.ReasoningLevels, current); level != "" {
		return level
	}
	if len(entry.ReasoningLevels) != 0 {
		return entry.ReasoningLevels[0]
	}
	return ""
}

func (a *app) composerEffortLabel(level string) string {
	id := model.EffortID(level)
	if label := model.ReasoningLabel(id); label != id {
		return a.t(label)
	}
	return a.t(level)
}

func findComposerModel(models []contracts.Model, id string) contracts.Model {
	if n := slices.IndexFunc(models, func(entry contracts.Model) bool { return entry.ID == id }); n >= 0 {
		return models[n]
	}
	return contracts.Model{}
}

func (a *app) isDraftComposer() bool {
	return a.openSession == "" && a.drafting
}

func (a *app) currentComposerMetadata() composerMetadata {
	if !a.isDraftComposer() {
		return a.link.composerMetadata(a.openSession)
	}
	draft := &a.deviceNavigation().newChat
	return a.link.draftComposerMetadata(draft, a.phone.prefs.ComposerModels[a.deviceAddress])
}

func draftComposerModelID(models []contracts.Model, explicit, remembered string) string {
	if explicit != "" {
		return explicit
	}
	if entry := findComposerModel(models, remembered); entry.ID != "" {
		return entry.ID
	}
	if len(models) != 0 {
		return models[0].ID
	}
	return ""
}

func (a *app) rememberComposerModel(host, id string) {
	if host == "" || id == "" || a.phone.prefs.ComposerModels[host] == id {
		return
	}
	// Saves run in the background and may still be reading the previous map.
	models := make(map[string]string, len(a.phone.prefs.ComposerModels)+1)
	maps.Copy(models, a.phone.prefs.ComposerModels)
	models[host] = id
	a.phone.prefs.ComposerModels = models
	a.savePhonePreferences()
}

func (l *link) draftComposerMetadata(draft *newConversationDraft, remembered string) composerMetadata {
	l.mu.Lock()
	defer l.mu.Unlock()
	models := l.mirror.state.Models
	id := draftComposerModelID(models, draft.modelID, remembered)
	entry := findComposerModel(models, id)
	missingRoute := contracts.IsVirtualModel(id) && entry.ID == "" && len(models) != 0
	label := composerModelLabel(id, entry)
	if missingRoute {
		label = ""
	}
	return composerMetadata{
		model:         label,
		selectedModel: entry,
		effort:        defaultComposerEffort(entry, draft.reasoningLevel),
		canPickModel:  l.phase == phaseLive && len(models) != 0 && !draft.submitting,
		missingRoute:  missingRoute,
	}
}

func (a *app) composerEffortTrigger(k tokens, metadata composerMetadata) {
	if len(metadata.selectedModel.ReasoningLevels) == 0 {
		return
	}
	label := a.composerEffortLabel(metadata.effort)
	if metadata.effort == "" {
		label = a.t("Reasoning effort")
	}
	// TODO(mygo 1.0): composerFooterAction no longer takes a context: give the key to the element it makes with .Key
	composerFooterAction(k, a.t("Select reasoning effort")).
		Value(label).Style(s.MinWidth(0)).Disabled(!metadata.canPickModel).
		OnClick(func() { a.openComposerPicker(conversationReasoning) }).Children(func() {
		// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(label).Style(s.MinWidth(0), s.FontSize(k.Body), s.TextColor(k.Muted), s.SingleLine(true), s.Ellipsis("…"))
	})
}

func (a *app) openComposerPicker(kind conversationPanel) {
	if !a.currentComposerMetadata().canPickModel {
		return
	}
	if !a.isDraftComposer() {
		a.openConversationPanel(kind)
		return
	}
	a.chatPanel = conversationPanelState{
		kind: kind, owner: a.link, panelID: a.chatPanel.panelID + 1,
	}
	a.refreshConversationPanel()
	a.chatPanelOpen.Set(true)
}

func (a *app) composerPickerRows(k tokens) {
	metadata := a.currentComposerMetadata()
	if a.chatPanel.kind == conversationModel {
		for _, entry := range a.link.composerModels() {
			// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
			cardRow(k, cardRowOptions{
				Label: composerModelLabel(entry.ID, entry), Radio: true,
				Chosen: entry.ID == metadata.selectedModel.ID, Disabled: !metadata.canPickModel,
				OnClick: func() { a.pickComposerModel(entry.ID) },
			})
		}
		return
	}
	entry := metadata.selectedModel
	selected := matchComposerEffort(entry.ReasoningLevels, metadata.effort)
	for _, level := range entry.ReasoningLevels {
		// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
		cardRow(k, cardRowOptions{
			Label: a.composerEffortLabel(level), Radio: true, Chosen: level == selected,
			Disabled: !metadata.canPickModel,
			OnClick:  func() { a.pickComposerEffort(entry.ID, level) },
		})
	}
}

func (a *app) pickComposerModel(id string) {
	metadata := a.currentComposerMetadata()
	if !metadata.canPickModel {
		return
	}
	entry := findComposerModel(a.link.composerModels(), id)
	if entry.ID == "" {
		return
	}
	if metadata.selectedModel.ID == id {
		a.chatPanelOpen.Set(false)
		return
	}
	if a.isDraftComposer() {
		draft := &a.deviceNavigation().newChat
		draft.modelID = id
		a.rememberComposerModel(a.deviceAddress, id)
		draft.reasoningLevel = defaultComposerEffort(entry, "")
		draft.position.composerChanged()
		a.chatPanelOpen.Set(false)
		return
	}
	// The host resets the previous effort and selects the new model's default.
	a.sendConversationAction(contracts.Command{
		Kind: "session.update", Session: &contracts.SessionUpdate{ID: a.openSession, ModelID: &id},
	})
}

func (a *app) pickComposerEffort(modelID, level string) {
	metadata := a.currentComposerMetadata()
	entry := metadata.selectedModel
	if !metadata.canPickModel || entry.ID != modelID || !slices.Contains(entry.ReasoningLevels, level) {
		return
	}
	if matchComposerEffort(entry.ReasoningLevels, metadata.effort) == level {
		a.chatPanelOpen.Set(false)
		return
	}
	if a.isDraftComposer() {
		draft := &a.deviceNavigation().newChat
		draft.modelID, draft.reasoningLevel = modelID, level
		draft.position.composerChanged()
		a.chatPanelOpen.Set(false)
		return
	}
	a.sendConversationAction(contracts.Command{
		Kind: "session.update", Session: &contracts.SessionUpdate{ID: a.openSession, ReasoningLevel: &level},
	})
}
