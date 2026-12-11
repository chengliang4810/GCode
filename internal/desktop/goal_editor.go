package desktop

import (
	"fmt"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
type goalEditorState struct {
	input                            ui.Handle
	focusPending                     bool
	goalID, original, draft, failure string
	revision                         uint64
	busy                             bool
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
	state := a.goalEditors[sessionID]
	if state == nil {
		state = &goalEditorState{}
		a.goalEditors[sessionID] = state
	}
	if goal := a.sessionGoal(sessionID); goal != nil && !state.busy && state.draft == state.original {
		state.goalID, state.original, state.draft = goal.ID, goal.Objective, goal.Objective
		state.revision = goal.Revision
	}
	return state
}

func (a *App) openGoalEditor(sessionID string) {
	if a.sessionGoal(sessionID) == nil {
		return
	}
	a.goalEditor(sessionID).focusPending = true
	for _, session := range a.state.Sessions {
		if session.ID == sessionID {
			a.workspace.OpenGoal(sessionID, session.Title)
			return
		}
	}
}

func (a *App) saveGoalEditor(sessionID string, state *goalEditorState) {
	if state.busy || state.draft == state.original {
		return
	}
	edit := contracts.GoalEditInput{Objective: strings.TrimSpace(state.draft), ExpectedRevision: state.revision}
	if err := edit.Validate(); err != nil {
		state.failure = a.t("The goal must contain 1 to 4000 characters.")
		return
	}
	command := contracts.Command{Kind: "goal.edit", SessionID: sessionID, ID: state.goalID, GoalEdit: &edit}
	submitted := state.draft
	state.busy, state.failure = true, ""
	scope, generation := a.captureSessionScope()
	a.backgroundTask(func() func() {
		err := a.service.Execute(a.ctx, command)
		snapshot, snapshotErr := a.service.Snapshot(a.ctx, scope...)
		return func() {
			state.busy = false
			if err != nil {
				state.failure = err.Error()
				return
			}
			if snapshotErr != nil {
				state.failure = snapshotErr.Error()
				return
			}
			state.original = edit.Objective
			state.revision = edit.ExpectedRevision + 1
			if state.draft == submitted {
				state.draft = edit.Objective
			}
			if a.sessionGenerationCurrent(generation, scope) {
				a.apply(snapshot)
			}
		}
	})
}

func (a *App) goalEditorView(sessionID string) {
	c := ui.Current()
	state := a.goalEditor(sessionID)
	goal := a.sessionGoal(sessionID)
	// TODO(mygo 1.0): c.OnShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown; for the keys while the focus is inside an element, el.OnShortcut(mods, key, fn)
	c.OnShortcut(ui.Cmd, ui.KeyS, func() {
		if goal != nil {
			a.saveGoalEditor(sessionID, state)
		}
	})
	ui.Column().Key("goal-editor:"+sessionID).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(8), s.Justify(s.End), s.Align(s.Center)).Children(func() {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Reload goal")).Disabled(goal == nil || state.busy).OnClick(func() {
				if current := a.sessionGoal(sessionID); current != nil {
					state.goalID, state.original, state.draft, state.failure = current.ID, current.Objective, current.Objective, ""
					state.revision = current.Revision
				}
			})
			saveLabel := "Save goal"
			if state.busy {
				saveLabel = "Saving…"
			}
			// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
			primaryButton(tr(saveLabel)).Label(tr("Save goal")).
				Disabled(goal == nil || state.busy || state.draft == state.original).
				OnClick(func() { a.saveGoalEditor(sessionID, state) })
		})
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Padding(16)).Children(func() {
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			designsystem.TextArea(c.Key("goal-editor-input:"+sessionID), &state.draft).Bind(&state.input).FillWidth().Height(280).Label(tr("Goal objective"))
			if state.focusPending {
				state.input.Focus()
				state.focusPending = false
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if state.failure != "" {
				// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(state.failure).Style(s.Width(s.Fill), s.Margin(10, 0), s.TextColor(a.palette.Readable(a.palette.Danger)))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if goal == nil {
				ui.Text(tr("This conversation no longer has a goal.")).Style(s.Margin(10, 0))
				return
			}
			// Keep the existing usage and verification information available
			// without adding it to the reference's compact attached header.
			ui.Column().Style(s.Width(s.Fill), s.Margin(16, 0), s.Gap(8)).Children(func() {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr(goalStatusLabel(goal))+", "+fmt.Sprintf(tr("Round %d"), goal.Iteration)).
					Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(a.goalUsageText(goal)).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
				progress, retry := i18n.GoalTiming(a.state.Settings.General.Language, goal, a.now())
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if retry != "" {
					ui.Text(retry).Key("goal-next-retry:" + sessionID).Style(s.Width(s.Fill))
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if progress != "" {
					ui.Text(progress).Key("goal-last-progress:" + sessionID).Style(s.Width(s.Fill))
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if goal.LastProgress != "" {
					ui.Text(goal.LastProgress).Style(s.Width(s.Fill))
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if goal.Reason != "" {
					ui.Text(goal.Reason).Style(s.Width(s.Fill))
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if goal.NextAction != "" {
					ui.Text(a.t("Next: ") + goal.NextAction).Style(s.Width(s.Fill))
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if len(goal.Verifications) > 0 {
					last := goal.Verifications[len(goal.Verifications)-1]
					result := "Needs more work"
					if last.Passed {
						result = "Passed"
					}
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Textf(tr("Verification, round %d: %s"), last.Iteration, tr(result)).Style(s.TextColor(a.palette.Muted))
					if last.Reason != "" && last.Reason != goal.Reason {
						ui.Text(last.Reason).Style(s.Width(s.Fill))
					}
					if last.NextAction != "" && last.NextAction != goal.NextAction {
						ui.Text(a.t("Next: ") + last.NextAction).Style(s.Width(s.Fill))
					}
				}
			})
		})
	})
}
