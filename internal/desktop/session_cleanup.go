package desktop

import (
	"maps"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/linkui"
	"github.com/egoist/mygo/ui/markdown"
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
	if a.bottom != nil {
		a.bottom.PruneSessions(exists)
	}
	pruneSessionMap(a.sessionStates, exists)
	pruneSessionMap(a.acknowledgedFailures, exists)
	pruneSessionMap(a.drafts, exists)
	pruneSessionMap(a.pendingSends, exists)
	pruneSessionMap(a.sideComposers, exists)
	pruneSessionMap(a.goalEditors, exists)
	pruneSessionMap(a.goalActions, exists)
	pruneSessionMap(a.trajectoryViews, exists)
	pruneSessionMap(a.sessionDetailsLoading, exists)
	pruneSessionMap(a.sideTranscripts, exists)
	pruneSessionMap(a.streamText, exists)
	pruneSessionMap(a.messageProjections, exists)
	maps.DeleteFunc(a.teamUI.drafts, func(id string, _ *teamWorkspaceDraft) bool {
		_, found := a.teamRun(id)
		return !found
	})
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
	if a.now != nil {
		now = a.now()
	}
	for key, owner := range a.activityRevealOwners {
		if !exists[owner] || !streaming[owner] && now.Sub(a.activityReveals[key]) > activityRevealSettleBuffer {
			delete(a.activityReveals, key)
			delete(a.activityRevealOwners, key)
		}
	}
	latestRuns := make(map[string]contracts.Run)
	for _, run := range a.state.Runs {
		if previous, ok := latestRuns[run.SessionID]; !ok || !run.StartedAt.Before(previous.StartedAt) {
			latestRuns[run.SessionID] = run
		}
	}
	retainedTokens := make(map[string]bool, len(latestRuns))
	for id, run := range latestRuns {
		if exists[id] {
			retainedTokens[run.ID] = true
		}
	}
	maps.DeleteFunc(a.island.Dismissed, func(token string, _ bool) bool { return !retainedTokens[token] })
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
	maps.DeleteFunc(a.transcriptHover, func(key, _ string) bool { return absentScope(key) })
	maps.DeleteFunc(a.linkOptions, func(key string, _ *markdown.Options) bool {
		at := strings.LastIndexByte(key, ':')
		return at >= 0 && !exists[key[:at]]
	})
}

func pruneSessionMap[V any](items map[string]V, exists map[string]bool) {
	maps.DeleteFunc(items, func(id string, _ V) bool { return !exists[id] })
}
