package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) transcriptHistoryView(k tokens, navigation *conversationNavigation,
	rows []transcriptRow, status conversationStatus, history historyView,
) int {
	c := ui.Current()
	positions, streamingText := transcriptPositions(rows, status.activeRun.ID)
	working := a.workingDisplay(status)
	runningHeader := false
	for _, pos := range positions {
		runningHeader = runningHeader || pos.working
	}
	editTarget := a.link.editableTurnTarget(a.openSession)
	count := len(positions)
	if a.notice != "" || working.caption != "" && !runningHeader ||
		editTarget.messageID != "" || a.link.retryableConversationRun(a.openSession) != "" ||
		len(a.link.childConversations(a.openSession)) != 0 {
		count++
	}
	showHistoryState := len(rows) == 0 || history.loading || history.unavailable
	if showHistoryState {
		count++
	}

	pane := ui.Column().Key(navigation).Style(s.Grow(1), s.Basis(0))
	var swipe int
	if !a.wide() && !a.conversationFindOpen() {
		swipe = conversationSwipe(pane)
	}
	// Keep the saved viewport untouched while only a shell preview is present.
	ready := !history.loading && !history.unavailable
	list := &navigation.historyList
	if !ready {
		// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
		// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
		list = ui.Local(pane, ready, func() ui.ListState { return ui.ListState{} })
	}
	list.FollowEnd = history.linked
	list.Key = func(index int) any {
		if showHistoryState {
			if index == 0 {
				return historyListStateKey
			}
			index--
		}
		if index >= len(positions) {
			return historyListFooterKey
		}
		pos := positions[index]
		row := rows[pos.entry]
		if pos.block >= 0 {
			return row.Layout[pos.block].ID
		}
		return row.ID
	}
	if ready && a.conversationFindOpen() && a.find.jump.rowID != "" {
		for index := range count {
			if list.Key(index) == a.find.jump.rowID {
				list.ScrollTo(index, s.Center)
				a.find.jump = conversationFindMatch{}
				break
			}
		}
	}
	pane.Children(func() {
		// TODO(mygo 1.0): .PaddingX(k.TranscriptInset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .PaddingY(k.Gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(k.Gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		element := ui.List(list, count).Key(ready).
			Style(s.Grow(1), s.Basis(0), s.Padding(k.Gap, k.TranscriptInset, k.Gap, k.TranscriptInset), s.Gap(k.Gap))
		// TODO(mygo 1.0): .Rows is not in 1.0: see docs/ui/migration.md
		element.Rows(func(item ui.ListRow) {
			index := item.Index
			if showHistoryState {
				if index == 0 {
					a.transcriptHistoryState(k, history)
					return
				}
				index--
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if index == len(positions) {
				if a.notice != "" {
					// TODO(mygo 1.0): .FontSize(k.Caption) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(a.notice).Style(s.FontSize(k.Caption), s.TextColor(k.Muted))
				}
				if working.caption != "" && !runningHeader {
					// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(s.Width(s.Fill), s.Gap(k.GapSmall), s.Align(s.Center)).Children(func() {
						drawWorkingContent(k, working, false)
					})
				}
				a.conversationRecovery(k)
				a.messageEditEntry(k, editTarget)
				return
			}
			pos := positions[index]
			var groupStatus mobileWorkingDisplay
			if pos.working {
				groupStatus = working
			}
			a.drawTranscriptRow(k, rows[pos.entry], pos, streamingText, groupStatus, func() {
				list.ScrollTo(item.Index, s.Start)
			})
		})
		if ready && len(positions) > 0 {
			if history.canPage && !a.conversationFindOpen() && !list.AtEnd() {
				first, last := list.Visible()
				if first == 0 && last >= first {
					list.HoldPlace()
					a.link.revealEarlier(a.openSession)
					// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
					c.Invalidate()
				}
			}
			a.transcriptHistoryActions(k, list)
		}
	})
	return swipe
}

type historyListKey int

const (
	historyListStateKey historyListKey = iota
	historyListFooterKey
)

func (a *app) transcriptHistoryState(k tokens, history historyView) {
	label := "This conversation has no messages yet."
	switch {
	case history.loading, history.unavailable:
		label = "Loading conversation…"
	}
	// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(a.t(label)).Style(s.FontSize(k.Body), s.TextColor(k.Muted))
	if history.canRetry {
		// TODO(mygo 1.0): actionButton no longer takes a context: give the key to the element it makes with .Key
		actionButton(k, actionOptions{Label: a.t("Retry loading conversation")}).OnClick(func() {
			watch := a.link.prepareWatch(a.openSession, 0)
			go func() { _ = watch() }()
		})
	}
}

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
func (a *app) transcriptHistoryActions(k tokens, list *ui.ListState) {
	first, last := list.Visible()
	if last < first {
		return
	}
	if !list.AtEnd() {
		// TODO(mygo 1.0): barIconBase no longer takes a context: give the key to the element it makes with .Key
		// TODO(mygo 1.0): .Right(k.TranscriptInset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Right(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Bottom(k.Gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Bottom(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		barIconBase(k, "arrow-down", a.t("Back to latest"), false).
			Style(s.Position(s.Absolute), s.Right(k.TranscriptInset), s.Bottom(k.Gap)).OnClick(list.ScrollToEnd)
	}
}
