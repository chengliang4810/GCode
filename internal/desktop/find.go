package desktop

import (
	"fmt"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) openConversationFind() {
	if a.route != "chat" || a.sessionID == "" {
		return
	}
	if a.expanded["conversation-find"] {
		a.findInput.SelectAll()
		return
	}
	a.expanded["conversation-find"] = true
}

func (a *App) closeConversationFind() {
	a.expanded["conversation-find"] = false
	a.focusComposer = true
}

func (a *App) conversationFindBar(messages []contracts.Message, rows []conversationRow) {
	c := ui.Current()
	matches := a.conversationMatches(&a.transcriptCache, messages, rows, a.conversationQuery)
	previous := func() { a.moveConversationFind(matches, -1) }
	next := func() { a.moveConversationFind(matches, 1) }
	ui.Row().Key("conversation-find-bar").Style(s.Width(s.Fill), s.Padding(4, 12), s.Gap(6), s.Align(s.Center)).Children(func() {
		label := tr("Find in conversation")
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		designsystem.TextInput(c.Key("conversation-find-query"), &a.conversationQuery).Bind(&a.findInput).
			Placeholder(label).Label(label).AutoFocus().Grow(1).MinWidth(0).
			OnChange(func() { a.findIndex = -1 }).OnSubmit(next).
			OnShortcut(ui.Shift, ui.KeyEnter, previous)
		countSize := design.TextSize(design.TextSmall)
		ui.Row().Key("conversation-find-count").Style(s.Width(10*countSize), s.MinWidth(0), s.Align(s.Center)).Children(func() {
			if a.conversationQuery == "" {
				return
			}
			count := fmt.Sprintf(tr("%d matches"), len(matches))
			if a.findIndex >= 0 && a.findIndex < len(matches) {
				count = fmt.Sprintf(tr("%d of %d matches"), a.findIndex+1, len(matches))
			}
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			text := ui.Text(count).Style(s.Width(s.Fill), s.SingleLine(true), s.FontSize(countSize), s.TextColor(a.palette.Muted), s.FontFeatures("tnum"))
			// TODO(mygo 1.0): ui.TooltipWhenTruncated is not in 1.0: see docs/ui/migration.md
			ui.TooltipWhenTruncated(text, text, count)
		})
		iconButton("alt-arrow-up", tr("Previous match")).Disabled(len(matches) == 0).OnClick(previous)
		iconButton("alt-arrow-down", tr("Next match")).Disabled(len(matches) == 0).OnClick(next)
		iconButton("close", tr("Close find")).OnClick(a.closeConversationFind)
	})
}

func (a *App) moveConversationFind(matches []int, delta int) {
	if len(matches) == 0 {
		return
	}
	if a.findIndex < 0 || a.findIndex >= len(matches) {
		a.findIndex = 0
		if delta < 0 {
			a.findIndex = len(matches) - 1
		}
	} else {
		a.findIndex = (a.findIndex + delta + len(matches)) % len(matches)
	}
	a.messages.ScrollIntoView(matches[a.findIndex])
}

// conversationMatches returns the rows whose text holds the query, as the list
// indices the transcript scrolls to. Rows are blocks, so a hit names the block
// it is in rather than the message around it.
func (a *App) conversationMatches(cache *transcriptCache, entries []contracts.Message, rows []conversationRow, query string) []int {
	if query == "" {
		return nil
	}
	query = strings.ToLower(query)
	var result []int
	for index, row := range rows {
		if row.Message < 0 {
			continue
		}
		message := entries[row.Message]
		switch {
		case row.User, row.Bare:
			if messageMatches(message.Blocks, query) {
				result = append(result, index)
			}
		default:
			projected := a.transcriptRowAt(cache, message, row.Block)
			if (projected.Block != nil && blockMatches(*projected.Block, query)) || messageMatches(projected.Activity, query) {
				result = append(result, index)
			}
		}
	}
	return result
}

func messageMatches(blocks []contracts.Block, query string) bool {
	for _, block := range blocks {
		if blockMatches(block, query) {
			return true
		}
	}
	return false
}

func blockMatches(block contracts.Block, query string) bool {
	return strings.Contains(strings.ToLower(block.Text), query)
}
