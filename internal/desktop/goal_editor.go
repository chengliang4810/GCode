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

type goalEditorState struct {
	viewRevision                     *ui.Signal[uint64]
	focusPending                     bool
	goalID, original, draft, failure string
	revision                         uint64
	busy                             bool
}

func (state *goalEditorState) refreshView() {
	state.viewRevision.Update(func(revision uint64) uint64 { return revision + 1 })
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
		state = &goalEditorState{viewRevision: ui.NewSignal(uint64(0))}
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
		state.refreshView()
		return
	}
	command := contracts.Command{Kind: "goal.edit", SessionID: sessionID, ID: state.goalID, GoalEdit: &edit}
	submitted := state.draft
	state.busy, state.failure = true, ""
	state.refreshView()
	scope, generation := a.captureSessionScope()
	a.backgroundTask(func() func() {
		err := a.service.Execute(a.ctx, command)
		snapshot, snapshotErr := a.service.Snapshot(a.ctx, scope...)
		return func() {
			defer state.refreshView()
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
	state := a.goalEditor(sessionID)
	goal := a.sessionGoal(sessionID)
	draft := ui.NewSignal(state.draft)
	ui.Watch(state.viewRevision.Get, func(_, _ uint64) { draft.Set(state.draft) })
	ui.Column().Key("goal-editor:"+sessionID).Style(s.Width(s.Fill), s.Height(s.Fill)).
		OnShortcut(ui.Cmd, ui.KeyS, func() {
			if a.sessionGoal(sessionID) != nil {
				a.saveGoalEditor(sessionID, state)
			}
		}).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(8), s.Justify(s.End), s.Align(s.Center)).Children(func() {
			textButton(tr("Reload goal")).Key("goal-editor-reload:" + sessionID).Disabled(func() bool {
				state.viewRevision.Get()
				return goal == nil || state.busy
			}).OnClick(func() {
				if current := a.sessionGoal(sessionID); current != nil {
					state.goalID, state.original, state.draft, state.failure = current.ID, current.Objective, current.Objective, ""
					state.revision = current.Revision
					state.refreshView()
				}
			})
			ui.DynamicOn(func() bool {
				state.viewRevision.Get()
				return state.busy
			}, func(busy bool) {
				saveLabel := "Save goal"
				if busy {
					saveLabel = "Saving…"
				}
				primaryButton(tr(saveLabel)).Key("goal-editor-save:" + sessionID).Label(tr("Save goal")).Disabled(func() bool {
					state.viewRevision.Get()
					return goal == nil || busy || draft.Get() == state.original
				}).OnClick(func() { a.saveGoalEditor(sessionID, state) })
			})
		})
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Padding(16)).Children(func() {
			input := designsystem.TextAreaSignal(draft).OnChange(func() { state.draft = draft.Peek() })
			input.Key("goal-editor-input:"+sessionID).Style(s.Width(s.Fill), s.Height(280)).Label(tr("Goal objective"))
			if state.focusPending {
				input.AutoFocus()
				state.focusPending = false
			}
			failure := func() string {
				state.viewRevision.Get()
				return state.failure
			}
			ui.Show(func() bool { return failure() != "" }, func() {
				ui.Text(failure).Style(s.Width(s.Fill), s.Margin(10, 0), s.TextColor(a.palette.Readable(a.palette.Danger)))
			})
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
