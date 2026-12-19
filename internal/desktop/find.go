package desktop

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) findVisibility() *ui.Signal[bool] {
	if a.findOpen == nil {
		a.findOpen = ui.NewSignal(false)
		a.findSelect = ui.NewSignal(uint64(0))
	}
	return a.findOpen
}

func (a *App) openConversationFind() {
	if a.route != "chat" || a.sessionID == "" {
		return
	}
	if open := a.findVisibility(); !open.Peek() {
		open.Set(true)
		return
	}
	a.findSelect.Update(func(request uint64) uint64 { return request + 1 })
}

func (a *App) closeConversationFind() {
	a.findVisibility().Set(false)
	a.composer.requestFocus()
}

func (a *App) conversationFindBar(projection func() conversationProjection) {
	query := ui.NewSignal(a.conversationQuery)
	matches := ui.NewMemoFunc(func() []int {
		current := projection()
		return a.conversationMatches(a.activePaneTranscript(), current.messages, current.rows, query.Get())
	}, slices.Equal[[]int])
	selected := ui.NewSignal(a.findIndex)
	ui.Watch(query.Get, func(value, _ string) {
		a.conversationQuery = value
		a.findIndex = -1
		selected.Set(-1)
	})
	move := func(delta int) {
		a.moveConversationFind(matches.Peek(), delta)
		selected.Set(a.findIndex)
	}
	previous := func() { move(-1) }
	next := func() { move(1) }
	ui.Row().Key("conversation-find-bar").Style(s.Width(s.Fill), s.Padding(4, 12), s.Gap(6), s.Align(s.Center)).
		OnShortcut(0, ui.KeyEscape, func() {
			if !a.cancelPaneDrag(ui.Current()) {
				a.closeConversationFind()
			}
		}).Children(func() {
		label := tr("Find in conversation")
		input := designsystem.TextInputSignal(query).Placeholder(label).OnSubmit(next)
		input.Key("conversation-find-query").Label(label).AutoFocus().Style(s.Grow(1), s.MinWidth(0)).
			OnShortcut(ui.Shift, ui.KeyEnter, previous)
		ui.Watch(a.findSelect.Get, func(request, previous uint64) {
			if request != previous {
				input.Focus()
				input.SetTextSelection(0, math.MaxInt)
			}
		})
		countSize := design.TextSize(design.TextSmall)
		ui.Row().Key("conversation-find-count").Style(s.Width(10*countSize), s.MinWidth(0), s.Align(s.Center)).Children(func() {
			count := func() string {
				if query.Get() == "" {
					return ""
				}
				total, index := len(matches.Get()), selected.Get()
				if index >= 0 && index < total {
					return fmt.Sprintf(tr("%d of %d matches"), index+1, total)
				}
				return fmt.Sprintf(tr("%d matches"), total)
			}
			ui.Text(count).Style(s.Width(s.Fill), s.SingleLine(true), s.FontSize(countSize), s.TextColor(a.palette.Muted), s.FontFeatures("tnum")).TooltipTruncated()
		})
		empty := func() bool { return len(matches.Get()) == 0 }
		iconButton("alt-arrow-up", tr("Previous match")).Disabled(empty).OnClick(previous)
		iconButton("alt-arrow-down", tr("Next match")).Disabled(empty).OnClick(next)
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
	a.activePaneScroll().jump(matches[a.findIndex], 0, false)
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
	return block.Kind != "reasoning" && strings.Contains(strings.ToLower(block.Text), query)
}
