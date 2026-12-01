package desktop

import (
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/i18n"
	"gcode/internal/workflow"

	"github.com/egoist/mygo/ui"
)

func (a *App) sessionActivitySection(c *ui.Context, label string, body func()) {
	ui.Box(c).AlignSelf(ui.Stretch).Height(design.Controls().BorderWidth).Shrink(0).
		Margin(0, design.Controls().OptionPaddingX).Background(a.palette.Border)
	ui.Column(c).FillWidth().Padding(10, 0).Children(func() {
		ui.Text(c, tr(c, label)).FontSize(design.TextSize(c, design.TextSmall)).
			FontWeight(500).TextColor(a.palette.Muted).Padding(0, 12, 4, 12)
		body()
	})
}

func (a *App) sessionActivityRow(c *ui.Context, key, id, title, status, duration string, open, stop func()) {
	row := func() {
		a.controlSessionActivity(c.Key(key), title, status, duration).OnClick(open)
	}
	if stop == nil {
		row()
		return
	}
	ui.Row(c.Key(key + ":active")).FillWidth().AlignItems(ui.Center).Children(func() {
		ui.Column(c).MinWidth(0).Grow(1).Children(row)
		a.sessionTaskStopButton(c, id, title, stop)
	})
}

func (a *App) sessionWorkflowRuns(c *ui.Context, sessionID string) {
	var running []contracts.WorkflowRun
	ended := 0
	for i := len(a.state.WorkflowRuns) - 1; i >= 0; i-- {
		run := a.state.WorkflowRuns[i]
		if run.SessionID != sessionID {
			continue
		}
		if workflow.IsActive(run.Status) {
			running = append(running, run)
		} else {
			ended++
		}
	}
	if len(running)+ended == 0 {
		return
	}
	a.sessionActivitySection(c, "Workflows", func() {
		if len(running) > 0 {
			ui.Scroll(c.Key("session-workflows:" + sessionID)).FillWidth().MaxHeight(180).Children(func() {
				for _, run := range running {
					status := "Running"
					if run.Status == contracts.WorkflowStatusPending {
						status = "Pending"
					}
					duration := a.sessionActivityDuration(c, run.StartedAt, time.Time{})
					a.sessionActivityRow(c, "session-workflow:"+run.ID, run.ID, run.Name, status, duration,
						func() { a.openWorkflowRun(run.ID) },
						func() {
							a.dispatch(contracts.Command{Kind: "workflow.stop", Workflow: &contracts.WorkflowCommand{RunID: run.ID}})
						})
				}
			})
		}
		if ended > 0 {
			a.controlSessionActivityGroup(c.Key("session-workflows-ended:"+sessionID), "Ended", ended, nil).
				OnClick(func() { a.openWorkflowRuns(sessionID) })
		}
	})
}

func (a *App) sessionActivityDuration(c *ui.Context, start, finish time.Time) string {
	if start.IsZero() {
		return metricDuration(0, false)
	}
	if finish.IsZero() {
		c.After(time.Second)
		finish = a.metricsNow()
	}
	return i18n.Duration(a.state.Settings.General.Language, max(finish.Sub(start), 0).Milliseconds())
}

func (a *App) backgroundTasks(sessionID string) (running, ended []contracts.BackgroundTask) {
	for _, task := range a.state.BackgroundTasks {
		if task.SessionID != sessionID {
			continue
		}
		if task.Status == "running" {
			running = append(running, task)
		} else {
			ended = append(ended, task)
		}
	}
	return running, ended
}

func (a *App) sessionBackgroundTasks(c *ui.Context, sessionID string) {
	running, ended := a.backgroundTasks(sessionID)
	if len(running)+len(ended) == 0 {
		return
	}
	a.sessionActivitySection(c, "Background tasks", func() {
		if len(running) > 0 {
			ui.Scroll(c.Key("session-background-tasks:" + sessionID)).FillWidth().MaxHeight(180).Children(func() {
				for _, task := range running {
					a.sessionActivityRow(c, "background-task:"+task.ID, task.ID, task.Title,
						"Running", a.backgroundTaskDuration(c, task), func() { a.openBackgroundTask(task) },
						func() { a.stopBackgroundTask(task) })
				}
			})
		}
		if len(ended) > 0 {
			a.controlSessionActivityGroup(c.Key("session-background-tasks-ended:"+sessionID), "Completed", len(ended), nil).
				OnClick(func() { a.workspace.OpenBackgroundTasks(sessionID) })
		}
	})
}

func (a *App) stopBackgroundTask(task contracts.BackgroundTask) {
	a.dispatch(contracts.Command{Kind: "task.stop", SessionID: task.SessionID, ID: task.ID})
}

func (a *App) openBackgroundTask(task contracts.BackgroundTask) {
	a.workspace.OpenBackgroundTask(task.ID, task.Title)
}

func (a *App) backgroundTaskDuration(c *ui.Context, task contracts.BackgroundTask) string {
	if task.Status != "running" && task.FinishedAt.IsZero() {
		return metricDuration(0, false)
	}
	return a.sessionActivityDuration(c, task.StartedAt, task.FinishedAt)
}

func backgroundTaskStatus(status string) string {
	switch status {
	case "running":
		return "Running"
	case "completed":
		return "Completed"
	case "failed":
		return "Failed"
	case "killed":
		return "Stopped"
	default:
		return "Ended"
	}
}

func (a *App) backgroundTaskDirectoryView(c *ui.Context, sessionID string) {
	running, ended := a.backgroundTasks(sessionID)
	ui.Scroll(c.Key("background-task-directory:" + sessionID)).Fill().Padding(16).Gap(8).Children(func() {
		ui.Text(c, tr(c, "Background tasks")).FontSize(design.TextSize(c, design.TextLarge)).FontWeight(600)
		a.backgroundTaskDirectoryGroup(c, "Running", running)
		a.backgroundTaskDirectoryGroup(c, "Ended", ended)
		if len(running)+len(ended) == 0 {
			ui.Text(c, tr(c, "No background tasks")).Wrap()
		}
	})
}

func (a *App) backgroundTaskDirectoryGroup(c *ui.Context, title string, tasks []contracts.BackgroundTask) {
	if len(tasks) == 0 {
		return
	}
	ui.Text(c, tr(c, title)).FontWeight(600)
	for _, task := range tasks {
		a.controlSessionActivity(c.Key("background-task-directory-row:"+task.ID),
			task.Title, backgroundTaskStatus(task.Status), a.backgroundTaskDuration(c, task)).
			OnClick(func() { a.openBackgroundTask(task) })
	}
}

func (a *App) backgroundTaskDetailView(c *ui.Context, taskID string) {
	for _, task := range a.state.BackgroundTasks {
		if task.ID != taskID {
			continue
		}
		ui.Scroll(c.Key("background-task-detail:" + taskID)).Fill().Padding(16).Gap(8).Children(func() {
			ui.Text(c, task.Title).FontSize(design.TextSize(c, design.TextLarge)).FontWeight(600).Wrap()
			ui.Text(c, task.ID).TextColor(a.palette.Muted).Wrap()
			ui.Text(c, tr(c, "Status")+": "+tr(c, backgroundTaskStatus(task.Status))).Wrap()
			ui.Text(c, tr(c, "Duration")+": "+a.backgroundTaskDuration(c, task)).FontFeatures("tnum").Wrap()
			if task.Command != "" {
				ui.Text(c, tr(c, "Command")).FontWeight(600)
				ui.Text(c, task.Command).Wrap()
			}
			if task.Status == "running" {
				a.controlStopButton(c.Key("background-task-detail-stop:"+taskID), tr(c, "Stop task")).AlignSelf(ui.Start).
					OnClick(func() { a.stopBackgroundTask(task) })
			} else {
				ui.Text(c, tr(c, "Exit code: %d", task.ExitCode)).Wrap()
			}
			if task.Error != "" {
				ui.Text(c, tr(c, "Error")+": "+task.Error).Wrap()
			}
		})
		return
	}
	ui.Text(c, tr(c, "Background task is no longer available")).Wrap()
}
