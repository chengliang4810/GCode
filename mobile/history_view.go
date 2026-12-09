package main

import "github.com/egoist/mygo/ui"

func (a *app) transcriptHistoryView(c *ui.Context, k tokens, navigation *conversationNavigation,
	rows []transcriptRow, status conversationStatus, history historyView,
) int {
	positions, streamingText := transcriptPositions(rows, status.activeRun.ID)
	working := a.workingDisplay(c, status)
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

	pane := ui.Column(c.Key(navigation)).Grow(1).Basis(0)
	var swipe int
	if !a.wide(c) && !a.conversationFindOpen() {
		swipe = conversationSwipe(pane)
	}
	// Keep the saved viewport untouched while only a shell preview is present.
	ready := !history.loading && !history.unavailable
	list := &navigation.historyList
	if !ready {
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
				list.ScrollTo(index, ui.Center)
				a.find.jump = conversationFindMatch{}
				break
			}
		}
	}
	pane.Children(func() {
		element := ui.List(c.Key(ready), list, count).
			Grow(1).Basis(0).PaddingX(k.TranscriptInset).PaddingY(k.Gap).Gap(k.Gap)
		element.Rows(func(item ui.ListRow) {
			index := item.Index
			if showHistoryState {
				if index == 0 {
					a.transcriptHistoryState(c, k, history)
					return
				}
				index--
			}
			if index == len(positions) {
				if a.notice != "" {
					ui.Text(c, a.notice).FontSize(k.Caption).TextColor(k.Muted)
				}
				if working.caption != "" && !runningHeader {
					ui.Row(c).FillWidth().Gap(k.GapSmall).AlignItems(ui.Center).Children(func() {
						drawWorkingContent(c, k, working, false)
					})
				}
				a.conversationRecovery(c, k)
				a.messageEditEntry(c, k, editTarget)
				return
			}
			pos := positions[index]
			var groupStatus mobileWorkingDisplay
			if pos.working {
				groupStatus = working
			}
			a.drawTranscriptRow(c, k, rows[pos.entry], pos, streamingText, groupStatus, func() {
				list.ScrollTo(item.Index, ui.Start)
			})
		})
		if ready && len(positions) > 0 {
			a.transcriptHistoryActions(c, k, list, history)
		}
	})
	return swipe
}

type historyListKey int

const (
	historyListStateKey historyListKey = iota
	historyListFooterKey
)

func (a *app) transcriptHistoryState(c *ui.Context, k tokens, history historyView) {
	label := "This conversation has no messages yet."
	switch {
	case history.loading:
		label = "Loading conversation…"
	case history.unavailable:
		label = "Conversation data is unavailable"
	}
	ui.Text(c, a.t(label)).FontSize(k.Body).TextColor(k.Muted)
	if history.canRetry {
		actionButton(c.Key("history-retry"), k, actionOptions{Label: a.t("Retry loading conversation")}).OnClick(func() {
			watch := a.link.prepareWatch(a.openSession, 0)
			go func() { _ = watch() }()
		})
	}
}

func (a *app) transcriptHistoryActions(c *ui.Context, k tokens, list *ui.ListState, history historyView) {
	first, last := list.Visible()
	if last < first {
		return
	}
	if history.canPage && first < 5 {
		actionButton(c.Key("history-earlier"), k, actionOptions{Label: a.t("Earlier")}).
			Absolute().Left(k.TranscriptInset).Bottom(k.Gap).OnClick(func() {
			list.HoldPlace()
			a.link.revealEarlier(a.openSession)
		})
	}
	if !list.AtEnd() {
		barIconBase(c.Key("history-latest"), k, "arrow-down", a.t("Back to latest"), false).
			Absolute().Right(k.TranscriptInset).Bottom(k.Gap).OnClick(list.ScrollToEnd)
	}
}
