package desktop

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type boardPageState struct {
	source       ui.Rect
	selectedID   string
	pageRevision *ui.Signal[uint64]
	busy, open   *ui.Signal[bool]
	failure      *ui.Signal[string]
	draft        contracts.EditBoard
	horizontal   *ui.ScrollState
	columns      [len(boardLanes)]*ui.ScrollState
}

func (state *boardPageState) refreshPage() {
	if state.pageRevision != nil {
		state.pageRevision.Update(func(n uint64) uint64 { return n + 1 })
	}
}

func (state *boardPageState) selectBoard(id string) {
	state.selectedID = id
	state.horizontal = ui.NewScrollState()
	for i := range state.columns {
		state.columns[i] = ui.NewScrollState()
	}
	state.refreshPage()
}

func (a *App) boardPage() {
	state := &a.boardUI
	if state.pageRevision == nil {
		state.selectBoard("")
		state.pageRevision = ui.NewSignal(uint64(0))
		state.busy, state.open = ui.NewSignal(false), ui.NewSignal(false)
		state.failure = ui.NewSignal("")
	}
	workspace := ui.Column().Key("board-workspace").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.MinWidth(0))
	size := workspace.Size()
	workspace.Children(func() {
		type selection struct {
			id     string
			scroll *ui.ScrollState
		}
		ui.DynamicOn(func() selection {
			return selection{a.currentBoard().ID, state.horizontal}
		}, func(selected selection) {
			if selected.id == "" {
				ui.Dynamic(a.emptyBoardWorkspace)
				return
			}
			ui.Dynamic(func() { a.boardHeader(a.currentBoard(), size) })
			ui.Divider()
			a.boardColumns(selected.id, size)
		})
	})
	a.boardDialog()
}

func (a *App) currentBoard() contracts.Board {
	a.boardUI.pageRevision.Get()
	boards := a.state.Boards
	if len(boards) == 0 {
		return contracts.Board{}
	}
	selected := slices.IndexFunc(boards, func(b contracts.Board) bool { return b.ID == a.boardUI.selectedID })
	return boards[max(0, selected)]
}

func (a *App) emptyBoardWorkspace() {
	state := &a.boardUI
	state.pageRevision.Get()
	ui.Column().Key("board-empty").Style(s.Width(s.Fill), s.Grow(1), s.Align(s.Center),
		s.Justify(s.Center), s.Padding(16), s.Gap(12)).Children(func() {
		icon("widget", 28)
		ui.Text(tr("No boards")).Style(s.TextColor(s.Palette.TextMuted))
		if len(a.state.Projects) == 0 {
			ui.Text(tr("Add a project to create a board."))
			buttonWithIcon(tr("Add project"), "plus", designsystem.ButtonPrimary).
				Key("board-add-project").OnClick(a.openNewProject)
			return
		}
		buttonWithIcon(tr("New board"), "plus", designsystem.ButtonPrimary).
			Key("board-new").Disabled(state.busy.Get).OnClick(a.newBoard)
	})
}

func (a *App) boardHeader(board contracts.Board, size ui.Reader[ui.Size]) {
	state := &a.boardUI
	ui.Column().Key("board-header").Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
			choice := ui.NewSignal(board.ID)
			picker := designsystem.SelectSignal(choice)
			picker.Trigger.Key("board-switch").Label(tr("Switch board")).Value(board.Name).
				Style(s.Grow(1), s.Basis(104), s.MinWidth(0), s.MaxWidth(360)).
				Disabled(state.busy.Get).OnChange(func() { state.selectBoard(choice.Peek()) }).Children(func() {
				ui.Text(board.Name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
				icon("alt-arrow-down", 13)
			})
			picker.Popup(func(panel ui.Element) {
				designsystem.SelectPopup(panel, picker.Trigger).Children(func() {
					designsystem.ScrollViewport(ui.NewScrollState()).Style(s.MaxHeight(260)).Children(func() {
						for _, item := range a.state.Boards {
							designsystem.SelectItem(picker.Item(item.ID)).Key("board-option-" + item.ID).
								Label(item.Name).Children(func() {
								ui.Text(item.Name).Style(s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
							})
						}
					})
				})
			})
			iconButton("tuning", tr("Edit board")).Key("board-edit").Disabled(state.busy.Get).OnClick(func() {
				draft := board
				draft.Cards = nil
				a.showBoardDialog(contracts.EditBoard{Action: contracts.SaveBoard, Board: &draft})
			})
			iconButton("trash-bin-minimalistic", tr("Delete board")).Key("board-delete").Disabled(state.busy.Get).
				OnClick(func() {
					a.showBoardDialog(contracts.EditBoard{Action: contracts.DeleteBoard, BoardID: board.ID})
				})
			iconButton("plus", tr("New board")).Key("board-new").Disabled(state.busy.Get).OnClick(a.newBoard)
			ui.Spacer().Style(s.Grow(1))
			buttonWithIcon(tr("New card"), "plus", designsystem.ButtonPrimary).
				Key("board-card-new").Disabled(state.busy.Get).OnClick(func() {
				a.showBoardDialog(contracts.EditBoard{
					Action: contracts.SaveBoardCard, BoardID: board.ID, Card: &contracts.BoardCard{},
				})
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			project, path := tr("No project"), ""
			for _, p := range a.state.Projects {
				if p.ID == board.ProjectID {
					project, path = p.Name, p.Path
					if project == "" {
						project = path
					}
					break
				}
			}
			ui.Row().Style(s.Grow(1), s.Basis(120), s.MinWidth(0), s.Gap(6), s.Align(s.Center)).Children(func() {
				icon("folder", 14)
				ui.Text(project).Key("board-project-path").Style(s.Grow(1), s.MinWidth(0),
					s.TextColor(s.Palette.TextMuted), s.SingleLine(true)).Tooltip(path)
			})
			if board.AutoRun && board.Pause != "" {
				pause := tr("Paused during %s", board.Pause)
				ui.Show(func() bool { return size.Get().Width >= 520 }, func() {
					ui.Text(pause).Style(s.MaxWidth(s.Percent(40)),
						s.SingleLine(true), s.TextColor(s.Palette.TextMuted)).TooltipTruncated()
				}, func() {
					ui.Box().Label(pause).Tooltip(pause).Children(func() { icon("clock-circle", 14) })
				})
			}
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(tr("Auto-run")).Style(s.TextColor(s.Palette.TextMuted))
				ui.Text("×" + strconv.Itoa(board.Parallel)).Style(s.FontFeatures("tnum")).Tooltip(tr("Parallel tasks"))
				auto := board.AutoRun
				a.controlSwitch(&auto, tr("Auto-run"), false, func(enabled bool) {
					a.boardAction(contracts.EditBoard{Action: contracts.SetBoardAutoRun, BoardID: board.ID, AutoRun: &enabled})
				}).Key("board-auto-run").Disabled(state.busy.Get)
			})
		})
	})
}

func (a *App) boardAction(edit contracts.EditBoard) {
	state := &a.boardUI
	if state.busy.Peek() {
		return
	}
	state.busy.Set(true)
	state.failure.Set("")
	if edit.Action == contracts.SaveBoardCard {
		card := edit.Card
		edit.Card = &contracts.BoardCard{
			ID: card.ID, Title: card.Title, Body: card.Body, Agent: card.Agent,
			ModelID: card.ModelID, ReasoningLevel: card.ReasoningLevel,
		}
	}
	command := edit.Freeze()
	scope, generation := a.captureSessionScope()
	previous := a.state.Boards
	ctx, service := a.ctx, a.service
	a.backgroundTask(func() func() {
		err := command.Apply(ctx, service)
		snapshot, refreshErr := service.Snapshot(ctx, scope...)
		return func() {
			state.busy.Set(false)
			if refreshErr == nil && a.sessionGenerationCurrent(generation, scope) {
				a.apply(snapshot)
			}
			if err != nil {
				if state.open.Peek() {
					state.failure.Set(a.t(a.serviceError(err)))
				} else {
					a.notification(toastError, a.serviceError(err))
					state.refreshPage()
				}
				return
			}
			state.open.Set(false)
			if refreshErr != nil {
				a.notification(toastError, a.serviceError(refreshErr))
				return
			}
			if edit.Action == contracts.SaveBoard && edit.Board.ID == "" {
				for _, b := range snapshot.Boards {
					if b.ProjectID == edit.Board.ProjectID && b.Name == strings.TrimSpace(edit.Board.Name) &&
						!slices.ContainsFunc(previous, func(old contracts.Board) bool { return old.ID == b.ID }) {
						state.selectBoard(b.ID)
						break
					}
				}
			}
			if edit.Action == contracts.DeleteBoard {
				state.selectBoard("")
			}
			if edit.Action == contracts.SaveBoardCard && edit.Card.ID == "" {
				state.horizontal.ScrollTo(0, 0)
				state.columns[0].ScrollTo(0, math.MaxFloat32)
			}
		}
	})
}
