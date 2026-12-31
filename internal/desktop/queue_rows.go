package desktop

import (
	"errors"
	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// queueRowDrag identifies a queued row while it is being dragged. The session
// keeps a drag inside the queue it came from.
type queueRowDrag struct {
	SessionID string
	ID        string
}

// Runtime results are model inputs, not user-authored queue rows.
func isUserQueuedMessage(queued contracts.QueuedMessage) bool {
	return !queued.Internal()
}

func (a *App) composerQueueRows(sessionID string) []contracts.QueuedMessage {
	a.transcriptUpdates().Get()
	var rows []contracts.QueuedMessage
	for _, item := range a.state.Queue {
		if item.SessionID == sessionID && isUserQueuedMessage(item) && item.Delivery != contracts.DeliverySteer {
			rows = append(rows, item)
		}
	}
	return rows
}

func (a *App) queueRows(sessionID string) {
	ui.DynamicOn(func() string {
		a.transcriptUpdates().Get()
		if i := a.state.SessionIndex(sessionID); i >= 0 {
			return a.state.Sessions[i].QueuePauseID
		}
		return ""
	}, func(pauseID string) {
		if pauseID == "" {
			return
		}
		ui.Row().Key("queue-paused:"+sessionID).Style(s.Width(s.Fill), s.Padding(4, 16), s.Gap(8), s.Align(s.Center)).Children(func() {
			icon("action-pause", 14)
			textButton(tr("Resume queue")).Key("queue-resume:" + sessionID).Tooltip(tr("Queue paused")).Disabled(func() bool {
				a.transcriptUpdates().Get()
				return a.sessionRunInFlight(sessionID)
			}).OnClick(func() {
				a.dispatch(contracts.ResumeQueue{SessionID: sessionID, PauseID: pauseID})
			})
		})
	})
	ui.For(func() []contracts.QueuedMessage { return a.composerQueueRows(sessionID) },
		func(q contracts.QueuedMessage) string { return q.ID }, func(q contracts.QueuedMessage) {
			row := ui.Row().Key("queue-row:"+q.ID).Style(designsystem.RowExit(), s.Width(s.Fill), s.Padding(6, 16), s.Gap(8), s.Align(s.Center)).Children(func() {
				icon("queue-drag-handle", 14)
				ui.Text(func() string {
					for _, item := range a.composerQueueRows(sessionID) {
						if item.ID == q.ID {
							return queuedLabel(item)
						}
					}
					return queuedLabel(q)
				}).Style(s.Grow(1), s.SingleLine(true), s.TextColor(a.palette.Muted))
				ui.DynamicOn(func() string {
					a.transcriptUpdates().Get()
					return contracts.ActiveRunID(a.state, sessionID)
				}, func(runID string) {
					if runID != "" {
						iconButton("arrow-up", tr("Send as steering")).Key("queue-steer:" + q.ID).OnClick(func() {
							a.dispatch(contracts.SteerQueuedMessage{ID: q.ID, SessionID: sessionID, RunID: runID})
						})
						return
					}
					iconButton("action-play", tr("Run this message")).Key("queue-run:" + q.ID).Disabled(func() bool {
						a.transcriptUpdates().Get()
						return a.sessionRunInFlight(sessionID)
					}).OnClick(func() {
						a.dispatch(contracts.RunQueuedMessage{ID: q.ID, SessionID: sessionID})
					})
				})
				iconButton("pen", tr("Edit queued message")).Key("queue-edit:" + q.ID).OnClick(func() {
					for _, item := range a.composerQueueRows(sessionID) {
						if item.ID == q.ID {
							a.editQueueRow(item)
							return
						}
					}
				})
				iconButton("close", tr("Remove queued message")).Key("queue-remove:" + q.ID).OnClick(func() {
					a.dispatch(contracts.RemoveQueuedMessage{ID: q.ID, SessionID: sessionID})
				})
			})
			a.queueDragTarget(row, q.SessionID, q.ID)
		})
}

func queuedLabel(row contracts.QueuedMessage) string {
	if text := strings.TrimSpace(contracts.DisplayPrompt(row.Text)); text != "" {
		return text
	}
	if len(row.Attachments) > 0 {
		return row.Attachments[0].Name
	}
	return ""
}

type queuedMessageEditor struct {
	row            contracts.QueuedMessage
	open, busy     *ui.Signal[bool]
	draft, failure *ui.Signal[string]
	review         *ui.Signal[*string]
}

func (a *App) editQueueRow(row contracts.QueuedMessage) {
	state := &a.queueEditor
	if state.busy == nil || state.busy.Peek() {
		return
	}
	text := row.Text
	for i := len(row.Annotations) - 1; i >= 0; i-- {
		text = strings.TrimSuffix(text, "\n\n"+row.Annotations[i].Link())
	}
	state.row = row
	state.draft.Set(text)
	state.failure.Set("")
	state.review.Set(nil)
	state.open.Set(true)
}

func (a *App) queueEditorDialog() {
	state := &a.queueEditor
	if state.open == nil {
		state.open, state.busy = ui.NewSignal(false), ui.NewSignal(false)
		state.draft, state.failure = ui.NewSignal(""), ui.NewSignal("")
		state.review = ui.NewSignal[*string](nil)
	}
	ui.Watch(func() *string {
		if !state.open.Get() || state.failure.Get() == "" || state.review.Get() != nil {
			return nil
		}
		for _, current := range a.composerQueueRows(state.row.SessionID) {
			if current.ID == state.row.ID && current.Text != state.row.Text {
				return new(current.Text)
			}
		}
		return nil
	}, func(shown, _ *string) {
		if shown != nil {
			state.review.Set(shown)
		}
	})
	dismissReview := func() {
		state.failure.Set("")
		state.review.Set(nil)
	}
	blocked := func() bool {
		return state.busy.Get() || state.review.Get() != nil ||
			strings.TrimSpace(state.draft.Get()) == "" && len(state.row.Attachments) == 0 && len(state.row.Annotations) == 0
	}
	save := func() {
		if blocked() {
			return
		}
		state.failure.Set("")
		state.busy.Set(true)
		a.dispatchWithResult(contracts.EditQueuedMessage{
			SessionID: state.row.SessionID, ID: state.row.ID, ExpectedText: &state.row.Text, Text: state.draft.Peek(),
		}, func(err error) bool {
			if !errors.Is(err, contracts.ErrQueueChanged) {
				return false
			}
			state.busy.Set(false)
			state.failure.Set(a.t("Update failed"))
			return true
		})
	}
	feedback := func() string {
		if shown := state.review.Get(); shown != nil {
			text := *shown
			if text == "" {
				text = `""`
			}
			return a.t("Update failed") + " · " + a.t("Current version") + "\n" + text
		}
		return state.failure.Get()
	}
	a.drawSettingsDialogContent("queue-editor", func() string { return a.t("Edit queued message") }, state.open, 600, state.busy.Get, feedback, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).OnShortcut(ui.Cmd, ui.KeyS, save).Children(func() {
			input := designsystem.TextAreaSignal(state.draft).Element.Key("queue-editor-text").Label(tr("Message")).Style(s.Width(s.Fill), s.Height(160)).AutoFocus()
			retainDialogFocus(input, state.busy.Get)
			for _, attachment := range state.row.Attachments {
				ui.Text(attachment.Name).Style(s.MaxLines(1))
			}
		})
	}, func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Spacer().Style(s.Grow(1))
			ui.DynamicOn(state.review.Get, func(shown *string) {
				if shown != nil {
					textButton(tr("Cancel")).Key("queue-review-cancel").OnClick(dismissReview)
					primaryButton(tr("Continue")).Key("queue-review-continue").OnClick(func() {
						state.row.Text = *shown
						dismissReview()
					})
					return
				}
				textButton(tr("Cancel")).Key("queue-editor-cancel").Disabled(state.busy.Get).OnClick(func() { state.open.Set(false) })
				primaryButton(tr("Save")).Key("queue-editor-save").Disabled(blocked).OnClick(save)
			})
		})
	})
}

// queueDragTarget makes the whole row a drag source. Dropping it over another
// row of the same session moves it before or after that row.
func (a *App) queueDragTarget(row ui.Element, sessionID, id string) ui.Element {
	row = controlReorderRow(row, queueRowDrag{SessionID: sessionID, ID: id}, false)
	controlReorderTarget(row, func(value queueRowDrag) bool {
		return value.SessionID == sessionID && value.ID != id
	}, func(dragged queueRowDrag, after bool) {
		a.dispatch(contracts.MoveQueuedMessage{SessionID: sessionID, Reorder: &contracts.ReorderInput{
			SourceID: dragged.ID, TargetID: id, After: after,
		}})
	})
	return row
}
