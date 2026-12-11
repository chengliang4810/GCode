package main

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/transcript"
)

type conversationFindState struct {
	owner     *link
	sessionID string
	query     *ui.Signal[string]
	searched  string
	messages  []contracts.Message
	matches   []conversationFindMatch
	selected  conversationFindMatch
	jump      conversationFindMatch
	focus     bool
}

type conversationFindMatch struct {
	entryID string
	rowID   string
}

// openConversationFind is the entry point for the conversation actions menu.
func (a *app) openConversationFind() {
	if a.screen != screenTranscript || a.drafting || a.openSession == "" {
		return
	}
	if !a.conversationFindOpen() {
		a.find = conversationFindState{owner: a.link, sessionID: a.openSession, query: ui.NewSignal("")}
	}
	a.find.focus = true
	a.repaint()
}

func (a *app) conversationFindOpen() bool {
	return a.find.owner != nil && a.find.owner == a.link && a.find.sessionID == a.openSession &&
		a.screen == screenTranscript && !a.drafting
}

func (a *app) closeConversationFind() {
	a.find = conversationFindState{}
	a.repaint()
}

func (a *app) conversationFindBar(k tokens) {
	find := &a.find
	query := find.query
	label := a.t("Find in conversation")
	type searchInput struct {
		revision uint64
		query    string
	}
	status := ui.NewSignal("")
	canNavigate := ui.NewSignal(false)
	ui.Watch(func() searchInput {
		return searchInput{a.hostRevision.Get(), strings.ToLower(strings.TrimSpace(query.Get()))}
	}, func(input, _ searchInput) {
		messages, history := a.link.findHistory(find.sessionID)
		if history.loading || history.unavailable {
			find.refresh(nil, "")
			status.Set(a.t("Loading conversation…"))
			canNavigate.Set(false)
			return
		}
		find.refresh(messages, input.query)
		canNavigate.Set(len(find.matches) != 0)
		switch index := slices.Index(find.matches, find.selected); {
		case index >= 0:
			status.Set(a.t("%d of %d matches", index+1, len(find.matches)))
		case find.searched != "":
			status.Set(a.t("%d matches", len(find.matches)))
		default:
			status.Set("")
		}
	})
	previous := func() { a.moveConversationFind(-1) }
	next := func() { a.moveConversationFind(1) }
	ui.Column().Key("conversation-find-bar").Style(s.Width(s.Fill), s.NoShrink(true)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, k.BarEdgeInset, 0, k.BarEdgeInset), s.Gap(k.GapSmall), s.Align(s.Center)).Children(func() {
			field := ui.TextInput(query).Placeholder(label).Search().OnSubmit(next)
			field.Key("conversation-find-query").Label(label).
				Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).
				OnShortcut(ui.Shift, ui.KeyEnter, previous)
			if find.focus {
				field.AutoFocus()
				find.focus = false
			}
			ui.DynamicOn(canNavigate.Get, func(enabled bool) {
				composerAction(k, a.t("Previous match"), "arrow-up", composerActionOptions{disabled: !enabled, action: previous})
				composerAction(k, a.t("Next match"), "alt-arrow-down", composerActionOptions{disabled: !enabled, action: next})
			})
			composerAction(k, a.t("Close find"), "close", composerActionOptions{action: a.closeConversationFind})
		})
		ui.DynamicOn(status.Get, func(text string) {
			if text != "" {
				cardNote(k, text, k.Muted).Role(ui.RoleStatus).Label(text)
			}
		})
	})
}

func (find *conversationFindState) refresh(messages []contracts.Message, query string) {
	// Mirror snapshots replace the message array on edits and streamed deltas.
	// Unrelated frames and scroll events can reuse the previous search.
	sameMessages := len(messages) == len(find.messages) && (len(messages) == 0 || &messages[0] == &find.messages[0])
	if query == find.searched && sameMessages {
		return
	}
	if query != find.searched {
		find.selected, find.jump = conversationFindMatch{}, conversationFindMatch{}
	}
	find.searched, find.messages = query, messages
	find.matches = findConversationBody(messages, query)
	if !slices.Contains(find.matches, find.selected) {
		find.selected, find.jump = conversationFindMatch{}, conversationFindMatch{}
	}
}

// findConversationBody returns one hit per rendered text row, in transcript
// order. An assistant continuation uses the joined entry's ID, which also
// anchors history expansion. Use the full layout to include folded narration.
func findConversationBody(messages []contracts.Message, query string) []conversationFindMatch {
	if query == "" {
		return nil
	}
	matchesText := func(block contracts.Block) bool {
		return block.Kind == "text" && strings.Contains(strings.ToLower(block.Text), query)
	}
	var matches []conversationFindMatch
	for _, entry := range transcript.Entries(messages) {
		if !slices.ContainsFunc(entry.Blocks, matchesText) {
			continue
		}
		if entry.Role == "user" {
			matches = append(matches, conversationFindMatch{entry.ID, entry.ID})
			continue
		}
		for _, row := range transcript.LayoutRows(entry, false) {
			if row.Block != nil && matchesText(*row.Block) {
				matches = append(matches, conversationFindMatch{entry.ID, row.ID})
			}
		}
	}
	return matches
}

// Keep the compact layout everywhere except the selected entry if the matched
// narration is folded into a work group. The preference itself is unchanged.
func (find *conversationFindState) revealCompactMatch(rows []transcriptRow) {
	match := find.selected
	if match.entryID == match.rowID {
		return
	}
	for i := range rows {
		if rows[i].ID == match.entryID {
			if !slices.ContainsFunc(rows[i].Layout, func(row transcript.LayoutRow) bool { return row.ID == match.rowID }) {
				rows[i].Layout = transcript.LayoutRows(rows[i].Message, false)
			}
			return
		}
	}
}

func (a *app) moveConversationFind(delta int) {
	find := &a.find
	if !a.conversationFindOpen() || len(find.matches) == 0 {
		return
	}
	n := len(find.matches)
	index := slices.Index(find.matches, find.selected)
	if index < 0 {
		index = 0
		if delta < 0 {
			index = n - 1
		}
	} else {
		index = (index + delta + n) % n
	}
	match := find.matches[index]
	if a.link.revealHistoryEntry(find.sessionID, match.entryID) {
		find.selected, find.jump = match, match
		a.hostProjectionChanged()
	}
}
