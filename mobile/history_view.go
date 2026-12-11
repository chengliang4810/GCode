package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) transcriptHistoryView(k tokens, navigation *conversationNavigation,
	rows []transcriptRow, status conversationStatus, history historyView,
) {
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
	if !a.wide() && !a.conversationFindOpen() {
		conversationSwipe(pane, func(direction int) { a.stepConversation(direction) })
	}
	// Keep the saved viewport untouched while only a shell preview is present.
	ready := !history.loading && !history.unavailable
	scroll := ui.NewScrollState()
	if ready {
		scroll = navigation.historyScroll()
	}
	key := func(index int) any {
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
	items := make([]int, count)
	for i := range items {
		items[i] = i
	}
	pane.Children(func() {
		var list *ui.ListElement[int, any]
		list = ui.List(items, key, func(index int, item ui.ListRow) {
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
				list.ScrollTo(item.Index(), s.Start)
			})
		})
		list.Key(ready).Style(s.Grow(1), s.Basis(0), s.Padding(k.Gap, k.TranscriptInset, k.Gap, k.TranscriptInset), s.Gap(k.Gap))
		list.TrackScroll(scroll)
		if history.linked && ui.Untrack(func() bool { return scroll.MaxY()-scroll.Y() <= 1 }) {
			list.FollowEnd()
		}
		if ready && a.conversationFindOpen() && a.find.jump.rowID != "" {
			for _, i := range items {
				if key(i) == a.find.jump.rowID {
					target := a.find.jump
					cancel := c.After(0, func() {
						if list.Valid() && a.find.jump == target {
							list.ScrollTo(i, s.Center)
							a.find.jump = conversationFindMatch{}
						}
					})
					ui.OnCleanup(cancel)
					break
				}
			}
		}
		if ready && len(positions) != 0 {
			if history.canPage {
				sid := a.openSession
				ui.Watch(func() bool { return scroll.Y() <= 1 && scroll.MaxY() > 1 }, func(atTop, _ bool) {
					if atTop && a.openSession == sid && !a.conversationFindOpen() {
						a.link.revealEarlier(sid)
						a.repaint()
					}
				})
			}
			a.transcriptHistoryActions(k, list)
		}
	})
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

func (a *app) transcriptHistoryActions(k tokens, list *ui.ListElement[int, any]) {
	ui.Show(func() bool { return !list.AtEnd() }, func() {
		barIconBase(k, "arrow-down", a.t("Back to latest"), false).
			Style(s.Position(s.Absolute), s.Right(k.TranscriptInset), s.Bottom(k.Gap)).OnClick(list.ScrollToEnd)
	})
}
