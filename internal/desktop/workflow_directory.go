package desktop

import (
	"fmt"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// workflowRunDirectoryView draws one conversation's workflow run directory:
// the runs still moving, then the ones that ended, each opening its own detail.
// It is a list, not a second stage line, so it says nothing about what happened
// inside a run.
func (a *App) workflowRunDirectoryView(sessionID string) {
	directory := a.workflowDirectory(sessionID)
	title := a.workflowDirectoryTitle(sessionID)
	ui.Column().Key("workflow-runs:"+sessionID).Label(title).Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(10), s.Padding(16)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			icon("checklist", design.Controls().IconSize)
			ui.Text(title).Style(s.Grow(1), s.MinWidth(0), s.FontSize(design.TextSize(design.TextLarge)), s.FontWeight(600), s.SingleLine(true))
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Textf(tr("%d runs"), directory.Count()).
				Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted), s.FontFeatures("tnum"))
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if directory.Empty() {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("This conversation has not run a workflow")).Style(s.Width(s.Fill), s.TextColor(a.palette.Muted))
			return
		}
		ui.ScrollView().Key("workflow-runs-scroll:"+sessionID).Style(s.Width(s.Fill), s.Grow(1), s.Gap(8)).Children(func() {
			a.workflowDirectoryGroup(sessionID, tr("Running"), directory.Running)
			a.workflowDirectoryGroup(sessionID, tr("Ended"), directory.Ended)
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if directory.Truncated {
				// 取满一页就说后面可能还有，不拿过滤后的行数假装「就这些」。
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("Older runs are not listed here.")).Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			}
		})
	})
}

// workflowDirectoryGroup draws one group of rows under its heading.
func (a *App) workflowDirectoryGroup(sessionID, heading string, rows []workflow.RunDirectoryRow) {
	c := ui.Current()
	if len(rows) == 0 {
		return
	}
	ui.Column().Key("workflow-runs-group:"+sessionID+":"+heading).Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		ui.Text(heading).Style(s.FontWeight(600))
		for _, row := range rows {
			row := row
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			designsystem.RowButton(c.Key("workflow-runs-row:" + row.RunID)).FillWidth().
				Label(tr("Open run details")).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
					// 没有名字的运行用状态词作标题：运行编号不是名字。
					status := a.workflowDirectoryStatusWord(row)
					name := row.Name
					unnamed := strings.TrimSpace(name) == ""
					if unnamed {
						name = status
					}
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						label := ui.Text(name).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"))
						// TODO(mygo 1.0): ui.TooltipWhenTruncated is not in 1.0: see docs/ui/migration.md
						ui.TooltipWhenTruncated(label, label, name)
						if unnamed {
							// 状态词已经做了标题，不再重复一行。
							return
						}
						// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.workflowRunStatusColor(workflow.RunView{Status: row.Status}))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(status).Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Readable(a.workflowRunStatusColor(workflow.RunView{Status: row.Status}))))
					})
					if !row.UpdatedAt.IsZero() {
						// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(relativeAge(row.UpdatedAt, time.Now(), a.state.Settings.General.Language)).
							Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted), s.FontFeatures("tnum"), s.SingleLine(true))
					}
					icon("alt-arrow-right", design.Controls().IconSize)
				})
			}).OnClick(func() { a.openWorkflowRun(row.RunID) })
		}
	})
}

// workflowDirectoryStatusWord names one row's state. A stopped run says why
// instead of hiding it behind the word stopped.
func (a *App) workflowDirectoryStatusWord(row workflow.RunDirectoryRow) string {
	if row.StopReason == contracts.WorkflowStopSuperseded {
		return tr("Workflow superseded")
	}
	switch row.Status {
	case contracts.WorkflowStatusPending:
		return tr("Pending")
	case contracts.WorkflowStatusRunning:
		return tr("Running")
	case contracts.WorkflowStatusCompleted:
		return tr("Completed")
	case contracts.WorkflowStatusErrored:
		return tr("Failed")
	case contracts.WorkflowStatusStopped:
		return tr("Stopped")
	}
	return tr("Workflow ended")
}

// workflowDirectoryTitle names the directory after the conversation it lists.
// It is also used from a click handler, so it takes no build context.
func (a *App) workflowDirectoryTitle(sessionID string) string {
	for _, session := range a.state.Sessions {
		if session.ID != sessionID {
			continue
		}
		if session.Title != "" {
			return fmt.Sprintf(a.t("Runs of %s"), session.Title)
		}
		break
	}
	return a.t("Workflow runs")
}

// openWorkflowRuns opens one conversation's run directory beside it.
func (a *App) openWorkflowRuns(sessionID string) {
	if sessionID == "" {
		return
	}
	a.workspace.OpenWorkflowRuns(sessionID, a.workflowDirectoryTitle(sessionID))
}
