package desktop

import (
	"strconv"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	"gcode/internal/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type goalEditorState struct {
	open                    *ui.Signal[bool]
	failure                 *ui.Signal[string]
	goalID                  string
	revision                uint64
	original, initialBudget string
	draft, budget           string
}

func (state *goalEditorState) changed() bool {
	return strings.TrimSpace(state.draft) != state.original || strings.TrimSpace(state.budget) != state.initialBudget
}

func (state *goalEditorState) clearDraft() {
	state.goalID, state.revision = "", 0
	state.original, state.initialBudget = "", ""
	state.draft, state.budget = "", ""
	state.failure.Set("")
}

func (state *goalEditorState) load(goal *contracts.SessionGoal) {
	state.clearDraft()
	if goal == nil {
		return
	}
	state.goalID, state.revision, state.original = goal.ID, goal.Revision, goal.Objective
	if goal.TokenBudget != nil {
		state.initialBudget = strconv.FormatInt(*goal.TokenBudget, 10)
	}
	state.draft, state.budget = state.original, state.initialBudget
}

func (a *App) sessionGoal(sessionID string) *contracts.SessionGoal {
	for _, session := range a.state.Sessions {
		if session.ID == sessionID {
			return session.Goal
		}
	}
	return nil
}

func (a *App) goalEditor(sessionID string) *goalEditorState {
	if a.goalEditors == nil {
		a.goalEditors = make(map[string]*goalEditorState)
	}
	if a.goalEditors[sessionID] == nil {
		a.goalEditors[sessionID] = &goalEditorState{open: ui.NewSignal(false), failure: ui.NewSignal("")}
	}
	return a.goalEditors[sessionID]
}

func (a *App) openGoalEditor(sessionID string) {
	state := a.goalEditor(sessionID)
	current := a.sessionGoal(sessionID)
	if !state.changed() || current == nil && state.goalID != "" || current != nil && current.ID != state.goalID {
		state.load(current)
	}
	state.failure.Set("")
	state.open.Set(true)
}

func (a *App) saveGoalEditor(sessionID string, state *goalEditorState) {
	if !state.changed() || a.goalActions[sessionID] {
		return
	}
	limit, valid := contracts.ParseGoalBudget(state.budget)
	if !valid {
		state.failure.Set(a.t("Enter a positive token budget or leave it blank."))
		return
	}
	input := contracts.GoalInput{Objective: strings.TrimSpace(state.draft), TokenBudget: limit}
	if err := input.Validate(); err != nil {
		state.failure.Set(a.t("The goal must contain 1 to 4000 characters."))
		return
	}
	if (state.goalID == "" || a.sessionGoal(sessionID).ResumesOnEdit(limit)) && !a.state.HasSessionModel(sessionID) {
		return
	}
	state.failure.Set("")
	if state.goalID == "" {
		a.updateGoal(contracts.UpdateGoal{Action: contracts.GoalSet, SessionID: sessionID, Goal: &input}, state)
		return
	}
	edit := contracts.GoalEditInput{Objective: input.Objective, TokenBudget: input.TokenBudget, ExpectedRevision: state.revision}
	a.updateGoal(contracts.UpdateGoal{Action: contracts.GoalEdit, SessionID: sessionID, ID: state.goalID, GoalEdit: &edit}, state)
}

func (a *App) goalEditorView(sessionID string) {
	state := a.goalEditor(sessionID)
	busy := a.goalPending(sessionID)
	title := func() string {
		if state.goalID == "" {
			return a.t("Start a goal")
		}
		return a.t("Edit goal")
	}
	save := func() { a.saveGoalEditor(sessionID, state) }
	var draft, budget *ui.Signal[string]
	a.drawSettingsDialogContent("goal-editor:"+sessionID, title, state.open, 640, busy, state.failure.Get, func() {
		draft, budget = ui.NewSignal(state.draft), ui.NewSignal(state.budget)
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).OnShortcut(ui.Cmd, ui.KeyS, save).Children(func() {
			ui.Text(tr("Goal objective"))
			objective := designsystem.TextAreaSignal(draft).Element.Key("goal-editor-input:"+sessionID).Label(tr("Goal objective")).
				Style(s.Width(s.Fill), s.Height(180)).AutoFocus().OnChange(func() { state.draft = draft.Peek() })
			retainDialogFocus(objective, busy)
			ui.Text(tr("Token budget (optional)"))
			limit := designsystem.TextInputSignal(budget).Element.Key("goal-editor-budget:" + sessionID).Label(tr("Token budget (optional)")).
				Style(s.Width(s.Fill)).OnChange(func() { state.budget = budget.Peek() })
			retainDialogFocus(limit, busy)
		})
		ui.Dynamic(func() {
			a.transcriptUpdates().Get()
			goal := a.sessionGoal(sessionID)
			if goal == nil || goal.ID != state.goalID {
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(10)).Children(func() {
				icon(goalGlyph(goal.Status), 13)
				ui.Text(a.t(goalStatusLabel(goal)))
				ui.Text(a.goalUsageText(goal)).Key("goal-editor-usage:" + sessionID).Style(s.FontFeatures("tnum"))
				designsystem.Counter(liveDuration(goal.Running(), func(now time.Time) string {
					return i18n.Duration(a.state.Settings.General.Language, goalElapsed(goal, now))
				})).Key("goal-editor-duration:" + sessionID)
			})
			if goal.Reason != "" && goal.Reason != "Token budget reached." && goal.Reason != "Paused by the user." {
				ui.Text(a.t(goal.Reason)).Key("goal-reason:" + sessionID).Style(s.Width(s.Fill)).Selectable()
			}
		})
	}, func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			if state.goalID != "" {
				textButton(tr("Reload goal")).Key("goal-editor-reload:" + sessionID).Disabled(busy).OnClick(func() {
					current := a.sessionGoal(sessionID)
					if current == nil {
						state.failure.Set(a.t("This conversation no longer has a goal."))
						return
					}
					state.load(current)
					draft.Set(state.draft)
					budget.Set(state.budget)
				})
			}
			ui.Spacer().Style(s.Grow(1))
			textButton(tr("Cancel")).Key("goal-editor-cancel:" + sessionID).Disabled(busy).OnClick(func() { state.open.Set(false); state.clearDraft() })
			ui.DynamicOn(func() bool {
				a.transcriptUpdates().Get()
				limit, valid := contracts.ParseGoalBudget(budget.Get())
				return valid && a.sessionGoal(sessionID).ResumesOnEdit(limit)
			}, func(resumes bool) {
				create := state.goalID == ""
				label := "Save goal"
				if create {
					label = "Create goal"
				} else if resumes {
					label = "Save and resume"
				}
				primaryButton(tr(label)).Key("goal-editor-save:" + sessionID).Disabled(func() bool {
					objective := strings.TrimSpace(draft.Get())
					unchanged := objective == state.original && strings.TrimSpace(budget.Get()) == state.initialBudget
					return busy() || objective == "" || unchanged || (create || resumes) && !a.state.HasSessionModel(sessionID)
				}).OnClick(save)
			})
		})
	})
}
