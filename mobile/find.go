package main

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/transcript"
)

type conversationFindState struct {
	owner     *link
	sessionID string
	query     string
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
		a.find = conversationFindState{owner: a.link, sessionID: a.openSession}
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

func (a *app) conversationFindBar(c *ui.Context, k tokens) {
	find := &a.find
	label := a.t("Find in conversation")
	ui.Column(c.Key("conversation-find-bar")).FillWidth().Shrink(0).Children(func() {
		var status string
		ui.Row(c).FillWidth().PaddingX(k.BarEdgeInset).Gap(k.GapSmall).AlignItems(ui.Center).Children(func() {
			field := ui.TextInput(c.Key("conversation-find-query"), &find.query).
				Label(label).Placeholder(label).Search().Grow(1).Basis(0).MinWidth(0)
			if find.focus {
				field.Focus()
				find.focus = false
			}
			messages, history := a.link.findHistory(a.openSession)
			previous := func() { a.moveConversationFind(-1) }
			next := func() { a.moveConversationFind(1) }
			switch {
			case history.loading:
				find.refresh(nil, "")
				status = a.t("Loading conversation…")
			case history.unavailable:
				find.refresh(nil, "")
				status = a.t("Conversation data is unavailable")
			default:
				find.refresh(messages, strings.ToLower(strings.TrimSpace(find.query)))
				if index := slices.Index(find.matches, find.selected); index >= 0 {
					status = a.t("%d of %d matches", index+1, len(find.matches))
				} else if find.searched != "" {
					status = a.t("%d matches", len(find.matches))
				}
			}
			disabled := len(find.matches) == 0
			field.OnShortcut(ui.Shift, ui.KeyEnter, previous).OnSubmit(next)
			composerAction(c.Key("conversation-find-previous"), k, a.t("Previous match"), "arrow-up", composerActionOptions{disabled: disabled, action: previous})
			composerAction(c.Key("conversation-find-next"), k, a.t("Next match"), "alt-arrow-down", composerActionOptions{disabled: disabled, action: next})
			composerAction(c.Key("conversation-find-close"), k, a.t("Close find"), "close", composerActionOptions{action: a.closeConversationFind})
		})
		if status != "" {
			cardNote(c.Key("conversation-find-status"), k, status, k.Muted).Role(ui.RoleStatus).Label(status)
		}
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
	}
}
