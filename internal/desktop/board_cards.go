package desktop

import (
	"strconv"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	"gcode/internal/workbench"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var boardLanes = [...]struct {
	column contracts.BoardColumn
	title  string
	icon   string
}{
	{contracts.BoardTodo, "To do", "clock-circle"},
	{contracts.BoardDoing, "In progress", "action-play"},
	{contracts.BoardReview, "Awaiting review", "checklist"},
	{contracts.BoardDone, "Completed", "check"},
}

func (a *App) boardColumns(boardID string, size ui.Reader[ui.Size]) {
	state := &a.boardUI
	scroll := state.horizontal
	const inset = 8
	laneWidth := func() float32 {
		available := max(1, size.Get().Width-2*inset)
		count := min(len(boardLanes), max(1, int(available/232)))
		return available / float32(count)
	}
	type item struct {
		card  contracts.BoardCard
		agent string
		index int
	}
	grouped := ui.NewMemo(func() *[len(boardLanes)][]item {
		board := a.currentBoard()
		agents := a.boardAgentOptions()
		var groups [len(boardLanes)][]item
		for _, card := range board.Cards {
			for i, lane := range boardLanes {
				if card.Column == lane.column {
					agent := boardCardAgentName(agents, board.Agent, card)
					groups[i] = append(groups[i], item{card: card, agent: agent, index: len(groups[i])})
					break
				}
			}
		}
		return &groups
	})
	ui.Show(func() bool { return scroll.MaxX() > 0 }, func() {
		ui.Row().Key("board-column-navigation").Style(s.Width(s.Fill), s.Align(s.Center),
			s.Justify(s.SpaceBetween), s.Padding(0, 12)).Children(func() {
			iconButton("alt-arrow-left", tr("Previous column")).Key("board-prev").
				Disabled(func() bool { return scroll.X() <= 0 }).
				OnClick(func() { scroll.ScrollTo(max(0, scroll.X()-laneWidth()), 0) })
			ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
				ui.DynamicOn(func() int { return int(scroll.X()/laneWidth() + .5) }, func(first int) {
					for i, lane := range boardLanes {
						label := tr(lane.title)
						ui.DynamicOn(func() int { return len(grouped.Get()[i]) }, func(count int) {
							controlModeSegment(label, strconv.Itoa(count), lane.icon, i == first).
								Key("board-jump-" + string(lane.column)).Tooltip(label).OnClick(func() {
								scroll.ScrollTo(float32(i)*laneWidth(), 0)
							})
						})
					}
				})
			})
			iconButton("alt-arrow-right", tr("Next column")).Key("board-next").
				Disabled(func() bool { return scroll.X() >= scroll.MaxX() }).
				OnClick(func() { scroll.ScrollTo(min(scroll.MaxX(), scroll.X()+laneWidth()), 0) })
		})
	})
	ui.ScrollView().Key("board-columns").Label(tr("Boards")).TrackScroll(scroll).
		Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Direction(s.Horizontal),
			s.Overflow(s.ScrollX), s.Align(s.Stretch), s.Padding(0, inset, inset, inset)).Children(func() {
		for i, lane := range boardLanes {
			cards := func() []item { return grouped.Get()[i] }
			count := func() int { return len(cards()) }
			name := tr(lane.title)
			column := ui.Column().Key("board-column-"+string(lane.column)).Role(ui.RoleGroup).Label(name).
				Style(s.Width(laneWidth), s.NoShrink(true), s.MinHeight(0), s.Padding(0, 6))
			controlReorderTarget(column, func(drag boardCardDrag) bool {
				return drag.boardID == boardID && canMoveBoardCard(drag.column, lane.column)
			}, func(drag boardCardDrag, after bool) {
				at := 0
				if after {
					at = count()
					if lane.column == drag.column {
						at--
					}
				}
				a.moveBoardCard(drag, lane.column, at)
			})
			column.Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Padding(12, 4)).Children(func() {
					icon(lane.icon, 15)
					ui.Text(name).Style(s.FontWeight(600), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
					total := designsystem.Counter(func() string { return strconv.Itoa(count()) }).Style(s.TextColor(s.Palette.TextMuted))
					designsystem.PulseCount(total, count)
				})
				designsystem.ScrollViewport(state.columns[i]).Key("board-cards-"+string(lane.column)).Label(name).
					Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(8)).Children(func() {
					ui.Show(func() bool { return count() == 0 }, func() {
						ui.Text(tr("No cards")).Style(s.TextColor(s.Palette.TextMuted), s.Margin(8, 4))
					})
					ui.For(cards, func(row item) string { return row.card.ID }, func(row item) {
						a.boardCard(boardID, row.card, row.index, count, row.agent)
					})
				})
			})
		}
	})
}

type boardCardDrag struct {
	boardID, cardID string
	column          contracts.BoardColumn
	index           int
}

func (a *App) dropBoardCard(drag boardCardDrag, id string) {
	for _, board := range a.state.Boards {
		if board.ID != drag.boardID {
			continue
		}
		for _, card := range board.Cards {
			if card.ID != drag.cardID {
				continue
			}
			if id == "" {
				a.navigate("chat")
			} else {
				a.navigate("chat/" + id)
			}
			a.deliverQuote(id, nil, workbench.BoardQuote(board, card))
			return
		}
	}
}

func canMoveBoardCard(from, to contracts.BoardColumn) bool {
	if from == to {
		return true
	}
	switch from {
	case contracts.BoardTodo:
		return to == contracts.BoardDoing
	case contracts.BoardReview:
		return to == contracts.BoardTodo || to == contracts.BoardDoing || to == contracts.BoardDone
	case contracts.BoardDone:
		return to == contracts.BoardTodo || to == contracts.BoardReview
	}
	return false
}

func (a *App) moveBoardCard(drag boardCardDrag, to contracts.BoardColumn, index int) {
	if !canMoveBoardCard(drag.column, to) || drag.column == to && drag.index == index {
		return
	}
	edit := contracts.EditBoard{
		Action: contracts.MoveBoardCard, BoardID: drag.boardID, CardID: drag.cardID, Column: to,
	}
	if index >= 0 {
		edit.Index = &index
	}
	if drag.column == contracts.BoardReview && to == contracts.BoardTodo {
		edit.Action = contracts.RejectBoardCard
		a.showBoardDialog(edit)
		return
	}
	if to == contracts.BoardDone && drag.column != to {
		edit.Action = contracts.AcceptBoardCard
	}
	a.boardAction(edit)
}

func (a *App) openBoardConversation(sessionID string) {
	if !a.hasSession(sessionID) {
		message := a.t("task conversation was deleted")
		if a.boardUI.open.Peek() {
			a.boardUI.failure.Set(message)
		} else {
			a.notification(toastWarning, message)
		}
		return
	}
	a.boardUI.open.Set(false)
	a.openTaskConversation(sessionID)
}

func boardCardAgentName(agents []settingOption, boardAgent string, card contracts.BoardCard) string {
	id := card.Agent
	if card.Column != contracts.BoardTodo && (card.DispatchID != "" || card.SessionID != "") {
		id = card.AssignedAgent
	} else if id == "" {
		id = boardAgent
	}
	if id == "" {
		return ""
	}
	for _, option := range agents {
		if option.value == id {
			return option.label
		}
	}
	return id
}

func boardAgentText(name string) {
	if name == "" {
		name = tr("Default")
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(5), s.Align(s.Center), s.TextColor(s.Palette.TextMuted)).Children(func() {
		icon("bot", 14)
		ui.Text(name).Label(tr("Agent")+" "+name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
	})
}

func (a *App) boardCard(boardID string, card contracts.BoardCard, index int, count func() int, agent string) {
	drag := boardCardDrag{boardID: boardID, cardID: card.ID, column: card.Column, index: index}
	var tile ui.Element
	detail := func() {
		draft := card
		a.showBoardDialog(contracts.EditBoard{Action: contracts.SaveBoardCard, BoardID: boardID, Card: &draft})
		a.boardUI.source = tile.Bounds()
	}
	menu := func(m *ui.Menu) {
		designsystem.Menu(m)
		if card.Column != contracts.BoardDoing {
			m.Item(tr("Edit card")).OnClick(detail)
		}
		if count := count(); count > 1 {
			m.Item(tr("Move up")).Disabled(index == 0).OnClick(func() { a.moveBoardCard(drag, card.Column, index-1) })
			m.Item(tr("Move down")).Disabled(index == count-1).OnClick(func() { a.moveBoardCard(drag, card.Column, index+1) })
		}
		for _, lane := range boardLanes {
			if lane.column == card.Column || !canMoveBoardCard(card.Column, lane.column) {
				continue
			}
			m.Item(tr("Move to %s", tr(lane.title))).OnClick(func() { a.moveBoardCard(drag, lane.column, -1) })
		}
		if card.Column != contracts.BoardDoing {
			m.Separator()
			m.Item(tr("Delete card")).Danger().OnClick(func() {
				a.showBoardDialog(contracts.EditBoard{
					Action: contracts.DeleteBoardCard, BoardID: boardID, CardID: card.ID,
				})
			})
		}
	}
	tile = controlTileButton(false).Key("board-card-"+card.ID).Role(ui.RoleGroup).Label(card.Title).
		Style(designsystem.RowExit(), s.Width(s.Fill), s.NoShrink(true)).Disabled(a.boardUI.busy.Get).OnClick(detail)
	tile.ContextMenu(menu)
	controlReorderRow(tile, drag, false)
	controlReorderTarget(tile, func(source boardCardDrag) bool {
		return source.boardID == boardID && source.cardID != card.ID && canMoveBoardCard(source.column, card.Column)
	}, func(source boardCardDrag, after bool) {
		at := index
		if after {
			at++
		}
		if source.column == card.Column && source.index < index {
			at--
		}
		a.moveBoardCard(source, card.Column, at)
	})
	tile.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.Text(card.Title).Style(s.Grow(1), s.MinWidth(0), s.MaxLines(3), s.FontWeight(600)).TooltipTruncated()
				ui.Show(func() bool { return card.Column != contracts.BoardDoing || count() > 1 }, func() {
					iconButton("more-horizontal", tr("Card actions")).Key("board-actions-" + card.ID).
						PopoverMenuButton(menu)
				})
			})
			if agent != "" {
				boardAgentText(agent)
			}
			if card.NeedsYou {
				controlResourceBadge(tr("Needs your input"))
			}
			preview := card.Body
			if card.Column == contracts.BoardTodo && card.Feedback != "" {
				ui.Text(tr("Feedback")).Style(s.FontWeight(500))
				preview = card.Feedback
			} else if card.Result != "" {
				preview = card.Result
			}
			if preview != "" {
				ui.Text(preview).Style(s.Width(s.Fill), s.MaxLines(3), s.TextColor(s.Palette.TextMuted)).TooltipTruncated()
			}
			if card.Error != "" {
				message := a.t(card.Error)
				ui.Text(message).Role(ui.RoleAlert).Label(message).Style(s.Width(s.Fill), s.MaxLines(2),
					s.TextColor(a.palette.Readable(a.palette.Danger))).TooltipTruncated()
			}
			ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Align(s.Center), s.Wrap(true)).Children(func() {
				switch card.Column {
				case contracts.BoardTodo:
					secondaryButton(tr("Start task")).Key("board-start-" + card.ID).OnClick(func() {
						a.boardAction(contracts.EditBoard{
							Action: contracts.StartBoardCard, BoardID: boardID, CardID: card.ID,
						})
					})
				case contracts.BoardReview:
					primaryButton(tr("Accept")).Key("board-accept-" + card.ID).
						OnClick(func() { a.moveBoardCard(drag, contracts.BoardDone, -1) })
					compactTextButton(tr("Send back")).Key("board-reject-" + card.ID).
						OnClick(func() { a.moveBoardCard(drag, contracts.BoardTodo, -1) })
				case contracts.BoardDone:
					compactTextButton(tr("Reopen for review")).Key("board-reopen-" + card.ID).
						OnClick(func() { a.moveBoardCard(drag, contracts.BoardReview, -1) })
				}
				if card.SessionID != "" {
					ui.Spacer().Style(s.Grow(1))
					iconButton("chat-round-line", tr("Open conversation")).Key("board-session-" + card.ID).
						OnClick(func() { a.openBoardConversation(card.SessionID) })
				}
			})
		})
	})
}
