package desktop

import (
	"gcode/internal/contracts"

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
	return queued.Source != "subagent" && queued.Source != "hook" && queued.Source != contracts.WorkflowResultSource
}

// queueRows draws the queued messages above the composer. A row can be
// dragged before or after another row of the same session; Send now stops the
// live run and sends the row at once. Editing takes the row back into the
// composer. A steering row is absent here on purpose: it is already the user's
// message and the conversation shows it, waiting for its step boundary.
func (a *App) composerQueueRows(sessionID string) []contracts.QueuedMessage {
	a.transcriptUpdates().Get()
	var rows []contracts.QueuedMessage
	for _, item := range a.state.Queue {
		if item.SessionID == sessionID && isUserQueuedMessage(item) && item.Delivery != "steer" {
			rows = append(rows, item)
		}
	}
	return rows
}

func (a *App) queueRows(sessionID string) {
	real := a.state.Runtime != nil
	ui.For(func() []contracts.QueuedMessage { return a.composerQueueRows(sessionID) },
		func(q contracts.QueuedMessage) string { return q.ID }, func(q contracts.QueuedMessage) {
			row := ui.Row().Style(s.Padding(6, 24), s.Gap(10), s.Align(s.Center)).Children(func() {
				icon("queue-drag-handle", 14)
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(q.Text).Style(s.Grow(1), s.SingleLine(true), s.TextColor(a.palette.Muted))
				if real {
					iconButton("queue-send", tr("Send now (interrupt)")).OnClick(func() {
						a.dispatch(contracts.Command{Kind: "queue.send", ID: q.ID})
					})
					iconButton("arrow-up", tr("Send as steering")).OnClick(func() {
						a.dispatch(contracts.Command{Kind: "queue.steer", ID: q.ID})
					})
				}
				iconButton("pen", tr("Edit queued message")).OnClick(func() {
					a.draft = q.Text
					a.syncPrompt(&a.composerControls.prompt, q.Text)
					a.attachments = append([]contracts.Attachment(nil), q.Attachments...)
					a.annotations = append([]contracts.Annotation(nil), q.Annotations...)
					a.refreshStagedComposer()
					if q.ModelID != "" {
						a.modelID = q.ModelID
					}
					if q.ReasoningLevel != "" {
						a.reasoning = q.ReasoningLevel
					}
					if q.DeviceID != "" {
						a.deviceID = q.DeviceID
					}
					if q.Branch != "" {
						a.branch = q.Branch
					}
					if q.WorktreeID != "" {
						a.checkout = "New worktree"
					} else {
						a.checkout = "Current checkout"
					}
					a.normalizeReasoning()
					a.dispatch(contracts.Command{Kind: "queue.remove", ID: q.ID})
				})
				iconButton("close", tr("Remove queued message")).OnClick(func() {
					a.dispatch(contracts.Command{Kind: "queue.remove", ID: q.ID})
				})
			})
			a.queueDragTarget(row, q.SessionID, q.ID)
		})
}

// queueDragTarget makes the whole row a drag source. Dropping it over another
// row of the same session moves it before or after that row.
func (a *App) queueDragTarget(row ui.Element, sessionID, id string) ui.Element {
	real := a.state.Runtime != nil
	row = controlReorderRow(row, queueRowDrag{SessionID: sessionID, ID: id}, !real)
	controlReorderTarget(row, func(value queueRowDrag) bool {
		return real && value.SessionID == sessionID && value.ID != id
	}, func(dragged queueRowDrag, after bool) {
		a.dispatch(contracts.Command{Kind: "queue.move", Reorder: &contracts.ReorderInput{
			SourceID: dragged.ID, TargetID: id, After: after,
		}})
	})
	return row
}
