package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type historyItem struct {
	key           any
	row           transcriptRow
	position      transcriptPosition
	streamingText string
	working       conversationStatus
	history       historyView
	notice        string
	editTarget    messageEditTarget
}

type historyProjection struct {
	history historyView
	items   []historyItem
}

func (a *app) projectHistory(sessionID string) historyProjection {
	rows, status, history := a.link.transcriptViewState(sessionID, a.compactMode, a.language)
	if a.conversationFindOpen() && a.compactMode {
		a.find.revealCompactMatch(rows)
	}
	positions, streamingText := transcriptPositions(rows, status.activeRun.ID)
	items := make([]historyItem, 0, len(positions)+2)
	if len(rows) == 0 || history.loading || history.unavailable {
		items = append(items, historyItem{key: historyListStateKey, history: history})
	}
	runningHeader := false
	for _, position := range positions {
		row := rows[position.entry]
		// The entry index changes when earlier pages are inserted.
		position.entry = 0
		item := historyItem{key: row.ID, row: row, position: position}
		if position.block >= 0 {
			item.key = row.Layout[position.block].ID
		}
		if row.Streaming {
			item.streamingText = streamingText
		}
		if position.working {
			item.working = status
			runningHeader = true
		}
		items = append(items, item)
	}
	footer := historyItem{key: historyListFooterKey, notice: a.notice, editTarget: a.link.editableTurnTarget(sessionID)}
	if !runningHeader {
		footer.working = status
	}
	if footer.notice != "" || footer.working.Phase != "" || footer.editTarget.messageID != "" ||
		a.link.retryableConversationRun(sessionID) != "" || len(a.link.childConversations(sessionID)) != 0 {
		items = append(items, footer)
	}
	return historyProjection{history: history, items: items}
}

func (a *app) transcriptHistoryView(k tokens, navigation *conversationNavigation) {
	c := ui.Current()
	sessionID := a.openSession
	pane := ui.Column().Key(navigation).Style(s.Grow(1), s.Basis(0))
	if !a.wide() && !a.conversationFindOpen() {
		conversationSwipe(pane, func(direction int) { a.stepConversation(direction) })
	}
	projection := ui.NewMemoFunc(func() historyProjection {
		a.hostRevision.Get()
		return a.projectHistory(sessionID)
	}, nil)
	pane.Children(func() {
		ui.DynamicOn(func() bool {
			history := projection.Get().history
			return !history.loading && !history.unavailable
		}, func(ready bool) {
			scroll := ui.NewScrollState()
			if ready {
				scroll = navigation.historyScroll()
			}
			var list *ui.ListElement[historyItem, any]
			list = ui.List(func() []historyItem { return projection.Get().items }, func(item historyItem) any { return item.key }, func(item historyItem, row ui.ListRow) {
				switch item.key {
				case historyListStateKey:
					a.transcriptHistoryState(k, item.history)
				case historyListFooterKey:
					if item.notice != "" {
						ui.Text(item.notice).Style(s.FontSize(k.Caption), s.TextColor(k.Muted))
					}
					if working := a.workingDisplay(item.working); working.caption != "" {
						ui.Row().Style(s.Width(s.Fill), s.Gap(k.GapSmall), s.Align(s.Center)).Children(func() {
							drawWorkingContent(k, working, false)
						})
					}
					a.conversationRecovery(k)
					a.messageEditEntry(k, item.editTarget)
				default:
					a.drawTranscriptRow(k, item.row, item.position, item.streamingText, a.workingDisplay(item.working), func() {
						list.ScrollTo(row.Index(), s.Start)
					})
				}
			})
			list.Style(s.Grow(1), s.Basis(0), s.Padding(k.Gap, k.TranscriptInset, k.Gap, k.TranscriptInset), s.Gap(k.Gap))
			history := ui.Untrack(projection.Get).history
			if history.linked && ui.Untrack(func() bool { return scroll.MaxY()-scroll.Y() <= 1 }) {
				list.FollowEnd()
			}
			list.TrackScroll(scroll)
			if !ready {
				return
			}
			ui.Watch(func() bool {
				return projection.Get().history.canPage && scroll.Y() <= 1 && scroll.MaxY() > 1
			}, func(atTop, _ bool) {
				if atTop && a.openSession == sessionID && !a.conversationFindOpen() {
					a.link.revealEarlier(sessionID)
					a.hostProjectionChanged()
				}
			})
			ui.Watch(func() conversationFindMatch {
				projection.Get()
				return a.find.jump
			}, func(target, _ conversationFindMatch) {
				if !a.conversationFindOpen() || target.rowID == "" {
					return
				}
				cancel := c.After(0, func() {
					if !list.Valid() || a.find.jump != target {
						return
					}
					for i, item := range ui.Untrack(projection.Get).items {
						if item.key == target.rowID {
							list.ScrollTo(i, s.Center)
							a.find.jump = conversationFindMatch{}
							break
						}
					}
				})
				ui.OnCleanup(cancel)
			})
			ui.Show(func() bool { return !list.AtEnd() }, func() {
				barIconBase(k, "arrow-down", a.t("Back to latest"), false).
					Style(s.Position(s.Absolute), s.Right(k.TranscriptInset), s.Bottom(k.Gap)).OnClick(list.ScrollToEnd)
			})
		})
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
