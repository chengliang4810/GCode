package desktop

import (
	"fmt"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/ui"
)

func (a *App) openConversationFind(c *ui.Context) {
	if a.route != "chat" || a.sessionID == "" {
		return
	}
	if a.expanded["conversation-find"] {
		a.findInput.SelectAll(c)
		return
	}
	a.expanded["conversation-find"] = true
}

func (a *App) closeConversationFind() {
	a.expanded["conversation-find"] = false
	a.focusComposer = true
}

func (a *App) conversationFindBar(c *ui.Context, messages []contracts.Message, rows []conversationRow) {
	matches := a.conversationMatches(&a.transcriptCache, messages, rows, a.conversationQuery)
	previous := func() { a.moveConversationFind(matches, -1) }
	next := func() { a.moveConversationFind(matches, 1) }
	ui.Row(c.Key("conversation-find-bar")).FillWidth().Padding(4, 12).Gap(6).AlignItems(ui.Center).Children(func() {
		label := tr(c, "Find in conversation")
		designsystem.TextInput(c.Key("conversation-find-query"), &a.conversationQuery).Bind(&a.findInput).
			Placeholder(label).Label(label).AutoFocus().Grow(1).MinWidth(0).
			OnChange(func() { a.findIndex = -1 }).OnSubmit(next).
			OnShortcut(ui.Shift, ui.KeyEnter, previous)
		countSize := design.TextSize(c, design.TextSmall)
		ui.Row(c.Key("conversation-find-count")).Width(10 * countSize).MinWidth(0).AlignItems(ui.Center).Children(func() {
			if a.conversationQuery == "" {
				return
			}
			count := fmt.Sprintf(tr(c, "%d matches"), len(matches))
			if a.findIndex >= 0 && a.findIndex < len(matches) {
				count = fmt.Sprintf(tr(c, "%d of %d matches"), a.findIndex+1, len(matches))
			}
			text := ui.Text(c, count).FillWidth().SingleLine().FontSize(countSize).TextColor(a.palette.Muted).FontFeatures("tnum")
			ui.TooltipWhenTruncated(text, text, count)
		})
		iconButton(c, "alt-arrow-up", tr(c, "Previous match")).Disabled(len(matches) == 0).OnClick(previous)
		iconButton(c, "alt-arrow-down", tr(c, "Next match")).Disabled(len(matches) == 0).OnClick(next)
		iconButton(c, "close", tr(c, "Close find")).OnClick(a.closeConversationFind)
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
