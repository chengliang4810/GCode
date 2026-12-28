package desktop

import (
	"slices"
	"strconv"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) newBoard() {
	project, ok := a.footerGitProject()
	if !ok && len(a.state.Projects) > 0 {
		project = a.state.Projects[0]
	}
	a.showBoardDialog(contracts.EditBoard{
		Action: contracts.SaveBoard,
		Board:  &contracts.Board{ProjectID: project.ID, Parallel: 5, AutoRun: false},
	})
}

func (a *App) showBoardDialog(edit contracts.EditBoard) {
	state := &a.boardUI
	if state.busy.Peek() {
		return
	}
	state.source = ui.Rect{}
	state.draft = edit
	state.failure.Set("")
	state.open.Set(true)
}

func (state *boardPageState) dialogTitle() string {
	switch d := state.draft; d.Action {
	case contracts.SaveBoard:
		if d.Board.ID == "" {
			return tr("New board")
		}
		return tr("Edit board")
	case contracts.DeleteBoard:
		return tr("Delete board")
	case contracts.DeleteBoardCard:
		return tr("Delete card")
	case contracts.RejectBoardCard:
		return tr("Send back")
	case contracts.SaveBoardCard:
		if d.Card.ID == "" {
			return tr("New card")
		}
		if d.Card.Column != contracts.BoardDoing {
			return tr("Edit card")
		}
	}
	return tr("Card details")
}

func (a *App) boardDialog() {
	state := &a.boardUI
	started := ui.NewMemo(func() bool {
		card := state.draft.Card
		if !state.open.Get() || card == nil || card.ID == "" || card.Column == contracts.BoardDoing {
			return false
		}
		state.pageRevision.Get()
		for _, board := range a.state.Boards {
			if board.ID == state.draft.BoardID {
				return slices.ContainsFunc(board.Cards, func(c contracts.BoardCard) bool {
					return c.ID == card.ID && c.Column == contracts.BoardDoing
				})
			}
		}
		return false
	})
	failure := func() string {
		if started.Get() {
			return tr("stop the running session before changing its card")
		}
		return state.failure.Get()
	}
	a.drawSettingsDialogContent(
		"board-dialog", state.dialogTitle, state.open, 560, state.busy.Get, failure,
		func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(12)).
				Disabled(func() bool { return state.busy.Get() || started.Get() }).Children(a.boardForm)
		},
		func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Wrap(true)).
				Disabled(state.busy.Get).Children(func() { a.boardDialogActions(started.Get) })
		},
		&state.source,
	)
}

func (a *App) boardForm() {
	draft := &a.boardUI.draft
	if draft.Action == contracts.SaveBoard {
		a.boardSettingsForm(draft.Board)
		return
	}
	var board contracts.Board
	for _, b := range a.state.Boards {
		if b.ID == draft.BoardID {
			board = b
			break
		}
	}
	if draft.Action == contracts.SaveBoardCard {
		a.boardCardForm(board, draft.Card)
		return
	}
	if draft.Action == contracts.DeleteBoard {
		ui.Text(tr("Delete “%s” and all its cards? Conversations are kept.", board.Name)).Style(s.Width(s.Fill))
		return
	}
	title := ""
	for _, c := range board.Cards {
		if c.ID == draft.CardID {
			title = c.Title
			break
		}
	}
	if draft.Action == contracts.DeleteBoardCard {
		ui.Text(tr("Delete card “%s”? Conversations are kept.", title)).Style(s.Width(s.Fill))
		return
	}
	ui.Text(title).Style(s.Width(s.Fill), s.MaxLines(3), s.FontWeight(600)).TooltipTruncated()
	ui.Text(tr("What needs to change?")).Style(s.TextColor(s.Palette.TextMuted))
	feedback := designsystem.TextArea(&draft.Feedback).Element.Key("board-feedback").Label(tr("Feedback")).
		Style(s.Width(s.Fill), s.Height(130)).AutoFocus()
	retainDialogFocus(feedback, a.boardUI.busy.Get)
}

func (a *App) boardDialogActions(started func() bool) {
	state := &a.boardUI
	draft := &state.draft
	closeDialog := func() { state.open.Set(false) }
	if draft.Action == contracts.SaveBoardCard && draft.Card.Column == contracts.BoardDoing {
		textButton(tr("Close")).Key("board-close").OnClick(closeDialog)
		return
	}
	cancel := textButton(tr("Cancel")).Key("board-cancel").OnClick(closeDialog)
	switch draft.Action {
	case contracts.DeleteBoard, contracts.DeleteBoardCard:
		cancel.AutoFocus()
		dangerButton(tr("Confirm delete")).Key("board-confirm-delete").Disabled(state.busy.Get).OnClick(func() { a.boardAction(*draft) })
	case contracts.RejectBoardCard:
		primaryButton(tr("Send back")).Key("board-send-back").OnClick(func() { a.boardAction(*draft) })
	default:
		primaryButton(tr("Save")).Key("board-save").Disabled(started).OnClick(func() {
			switch {
			case draft.Board != nil && strings.TrimSpace(draft.Board.Name) == "":
				state.failure.Set(tr("Enter a board name."))
			case draft.Board != nil && !a.hasProject(draft.Board.ProjectID):
				state.failure.Set(tr("Select project"))
			case draft.Card != nil && strings.TrimSpace(draft.Card.Title) == "":
				state.failure.Set(tr("Enter a card title."))
			default:
				a.boardAction(*draft)
			}
		})
	}
}

func (a *App) boardSettingsForm(board *contracts.Board) {
	retainDialogFocus(resourceText("board-name", "Board name", &board.Name), a.boardUI.busy.Get)
	projects := make([]settingOption, 0, len(a.state.Projects))
	for _, project := range a.state.Projects {
		projects = append(projects, settingOption{value: project.ID, label: project.Path})
	}
	var projectID *ui.Signal[string]
	ui.Column().Style(s.Width(s.Fill)).Disabled(board.ID != "").Children(func() {
		projectID = a.automationSelect("board-project", "Project", &board.ProjectID, projects)
	})
	a.boardAgentAndModel(&board.Agent, func() {
		ui.DynamicOn(projectID.Get, func(id string) {
			choices := a.state.ChoicesFor(id)
			if board.ID == "" && contracts.ModelByID(choices.Models, board.ModelID).ID == "" {
				board.ModelID = ""
			}
			a.boardModelSelect(choices, &board.ModelID, "Default")
		})
	})
	limit := ui.NewSignal(board.Parallel)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
		ui.Text(tr("Parallel tasks")).Style(s.Grow(1), s.MinWidth(0))
		iconButton("minus", tr("Decrease parallel tasks")).Key("board-parallel-less").
			Disabled(func() bool { return limit.Get() <= 1 }).OnClick(func() {
			board.Parallel--
			limit.Set(board.Parallel)
		})
		number := designsystem.Counter(func() string { return strconv.Itoa(limit.Get()) }).Key("board-parallel").
			Style(s.MinWidth(24), s.TextAlign(s.Center))
		designsystem.PulseCount(number, limit.Get)
		iconButton("plus", tr("Increase parallel tasks")).Key("board-parallel-more").
			Disabled(func() bool { return limit.Get() >= contracts.BoardMaxParallel }).OnClick(func() {
			board.Parallel++
			limit.Set(board.Parallel)
		})
	})
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(tr("Auto-run")).Style(s.Grow(1))
		a.controlSwitch(&board.AutoRun, tr("Auto-run"), false, nil).Key("board-draft-auto-run")
	})
	paused := tr("Pause auto-run (host time)")
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		ui.Text(paused).Style(s.TextColor(s.Palette.TextMuted))
		input := designsystem.TextInput(&board.Pause).Placeholder("22:00-08:00").Element.Key("board-pause").
			Style(s.Width(s.Fill)).Label(paused)
		retainDialogFocus(input, a.boardUI.busy.Get)
	})
}

func (a *App) boardAgentOptions() []settingOption {
	options := []settingOption{{label: tr("Default")}}
	for _, profile := range contracts.EffectiveSubagentProfiles(a.state.Settings.Subagents) {
		if profile.Disabled {
			continue
		}
		name := profile.Name
		if contracts.IsBuiltinSubagent(profile.ID) {
			name = tr(name)
		}
		options = append(options, settingOption{value: profile.ID, label: name})
	}
	return options
}

func (a *App) boardAgentAndModel(agent *string, drawModel func()) {
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(12)).Children(func() {
		ui.Column().Style(s.Basis(200), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Text(tr("Agent")).Style(s.TextColor(s.Palette.TextMuted))
			selected := ui.NewSignal(*agent)
			worktreeChoice("board-agent", "Agent", selected, a.boardAgentOptions(), a.boardUI.busy.Get)
			ui.Watch(selected.Get, func(id, _ string) { *agent = id })
		})
		automationField(200, drawModel)
	})
}

func (a *App) boardModelSelect(choices contracts.ModelChoices, id *string, inherit string) *ui.Signal[string] {
	options := []settingOption{{label: inherit}}
	for _, model := range choices.Models {
		if !slices.ContainsFunc(choices.Providers, func(p contracts.Provider) bool {
			return p.Enabled && p.ID == model.ProviderID
		}) {
			continue
		}
		options = append(options, settingOption{
			value: model.ID, label: modelProviderLabel(choices.Providers, model),
		})
	}
	return a.automationSelect("board-model", "Model", id, options)
}

func (a *App) boardCardForm(board contracts.Board, card *contracts.BoardCard) {
	if card.Column == contracts.BoardDoing {
		ui.Text(card.Title).Style(s.Width(s.Fill), s.FontWeight(600)).Selectable()
		boardAgentText(boardCardAgentName(a.boardAgentOptions(), board.Agent, *card))
		if card.Body != "" {
			ui.Text(card.Body).Style(s.Width(s.Fill)).Selectable()
		}
	} else {
		retainDialogFocus(resourceText("board-card-title", "Card title", &card.Title), a.boardUI.busy.Get)
		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			ui.Text(tr("Task description")).Style(s.TextColor(s.Palette.TextMuted))
			body := designsystem.TextArea(&card.Body).Element.Key("board-card-body").Label(tr("Task description")).
				Style(s.Width(s.Fill), s.Height(140))
			retainDialogFocus(body, a.boardUI.busy.Get)
		})
		choices := a.state.ChoicesFor(board.ProjectID)
		var picked *ui.Signal[string]
		a.boardAgentAndModel(&card.Agent, func() {
			picked = a.boardModelSelect(choices, &card.ModelID, "Use board model")
		})
		previous := card.ModelID
		ui.DynamicOn(picked.Get, func(id string) {
			changed := id != previous
			previous = id
			if id == "" {
				id = board.ModelID
			}
			if id == "" {
				id = choices.Preferred(a.state.Settings.ModelPicker).ModelID
			}
			levels := contracts.ModelByID(choices.Models, id).ReasoningLevels
			if changed && !slices.Contains(levels, card.ReasoningLevel) {
				card.ReasoningLevel = ""
			}
			if len(levels) > 0 {
				options := []settingOption{{label: "Default"}}
				for _, level := range levels {
					options = append(options, settingOption{value: level, label: level})
				}
				a.automationSelect("board-reasoning", "Reasoning effort", &card.ReasoningLevel, options)
			}
		})
	}
	if card.Error != "" {
		inlineError(a.palette, "board-card-error", a.t(card.Error), 120)
	}
	if card.Result != "" {
		ui.Text(tr("Result")).Style(s.TextColor(s.Palette.TextMuted))
		ui.Text(card.Result).Style(s.Width(s.Fill)).Selectable()
	}
	if card.Feedback != "" {
		ui.Text(tr("Feedback")).Style(s.TextColor(s.Palette.TextMuted))
		ui.Text(card.Feedback).Style(s.Width(s.Fill)).Selectable()
	}
	if card.SessionID != "" {
		textButton(tr("Open conversation")).Key("board-dialog-session").
			OnClick(func() { a.openBoardConversation(card.SessionID) })
	}
}
