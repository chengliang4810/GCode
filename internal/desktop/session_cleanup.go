package desktop

import (
	"maps"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/linkui"
	"github.com/egoist/mygo/ui"
)

// Session identities remain in scoped snapshots even when their bodies are
// unloaded. Only an accepted authoritative snapshot may remove UI state.
func (a *App) pruneSessionUIState() {
	exists := make(map[string]bool, len(a.state.Sessions)+1)
	exists[""] = true // The new-conversation canvas owns its own draft.
	for _, session := range a.state.Sessions {
		exists[session.ID] = true
	}
	if a.workspace != nil {
		a.workspace.PruneSessions(exists)
	}
	if a.messageDrafts != nil {
		a.messageDrafts.prune(exists)
	}
	var discarded []contracts.Attachment
	for id, view := range a.sessionStates {
		if !exists[id] {
			discarded = append(discarded, view.Attachments...)
			delete(a.sessionStates, id)
		}
	}
	for id, side := range a.sideComposers {
		if !exists[id] {
			discarded = append(discarded, side.Attachments...)
			delete(a.sideComposers, id)
		}
	}
	for id, editor := range a.messageEditors {
		if !exists[id] {
			if editor.staged != nil {
				discarded = append(discarded, editor.staged.Attachments...)
			}
			delete(a.messageEditors, id)
		}
	}
	pruneSessionMap(a.acknowledgedFailures, exists)
	pruneSessionMap(a.drafts, exists)
	pruneSessionMap(a.pendingSends, exists)
	pruneSessionMap(a.goalEditors, exists)
	pruneSessionMap(a.goalActions, exists)
	pruneSessionMap(a.loadingSince, exists)
	pruneSessionMap(a.sideTranscripts, exists)
	pruneSessionMap(a.transcriptStreams, exists)
	pruneSessionMap(a.messageProjections, exists)
	streaming := make(map[string]bool)
	for id, messages := range a.state.Messages {
		for _, message := range messages {
			if message.Streaming {
				streaming[id] = true
				break
			}
		}
	}
	now := time.Now()
	for key, owner := range a.activityRevealOwners {
		if !exists[owner] || !streaming[owner] && now.Sub(a.activityReveals[key]) > activityRevealSettleBuffer {
			delete(a.activityReveals, key)
			delete(a.activityRevealOwners, key)
		}
	}
	absentScope := func(key string) bool {
		scope, id, found := strings.Cut(key, ":")
		if found && (scope == "main" || scope == "side") {
			return !exists[id]
		}
		return !exists[key]
	}
	maps.DeleteFunc(a.questionForms, func(key string, _ *questionFormState) bool { return absentScope(key) })
	maps.DeleteFunc(a.todoPanels, func(key string, _ *todoPanelState) bool { return absentScope(key) })
	maps.DeleteFunc(a.transcriptSelections, func(key string, _ *linkui.Selection) bool { return absentScope(key) })
	maps.DeleteFunc(a.transcriptHover, func(key string, _ *ui.Signal[string]) bool { return absentScope(key) })
	a.releaseAttachments(discarded)
}

func pruneSessionMap[V any](items map[string]V, exists map[string]bool) {
	maps.DeleteFunc(items, func(id string, _ V) bool { return !exists[id] })
}
