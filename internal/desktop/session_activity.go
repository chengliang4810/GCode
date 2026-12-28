package desktop

import (
	"slices"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/i18n"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) sessionActivitySection(label string, body func()) {
	ui.Box().Style(s.AlignSelf(s.Stretch), s.Height(design.Controls().BorderWidth), s.NoShrink(true), s.Margin(0, design.Controls().OptionPaddingX), s.Background(a.palette.Border))
	ui.Column().Style(s.Width(s.Fill), s.Padding(10, 0)).Children(func() {
		ui.Text(tr(label)).Style(s.FontSize(design.TextSize(design.TextSmall)), s.FontWeight(500), s.TextColor(a.palette.Muted), s.Padding(0, 12, 4, 12))
		body()
	})
}

func (a *App) sessionActivityRow(key, id, title, status string, duration func() string, open, stop func()) {
	row := func() {
		a.controlSessionActivity(title, status, duration).Key(key).OnClick(open)
	}
	if stop == nil {
		row()
		return
	}
	ui.Row().Key(key+":active").Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.MinWidth(0), s.Grow(1)).Children(row)
		a.sessionTaskStopButton(id, title, stop)
	})
}

func everySecond(c *ui.Context, update func(time.Time)) {
	var cancel func()
	var tick func()
	tick = func() {
		update(c.Now())
		cancel = c.After(time.Second, tick)
	}
	cancel = c.After(time.Second, tick)
	ui.OnCleanup(func() { cancel() })
}

func liveDuration(active bool, format func(time.Time) string) func() string {
	c := ui.Current()
	value := format(c.Now())
	if !active {
		return func() string { return value }
	}
	display := ui.NewSignal(value)
	everySecond(c, func(now time.Time) { display.Set(format(now)) })
	return display.Get
}

func (a *App) sessionActivityDuration(start, finish time.Time) func() string {
	return liveDuration(!start.IsZero() && finish.IsZero(), func(now time.Time) string {
		if start.IsZero() {
			return metricDuration(0, false)
		}
		end := finish
		if end.IsZero() {
			end = now
		}
		return i18n.Duration(a.state.Settings.General.Language, max(end.Sub(start), 0).Milliseconds())
	})
}

func backgroundTasks(tasks []contracts.BackgroundTask, sessionID string) (running, ended []contracts.BackgroundTask) {
	for _, task := range tasks {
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

func (a *App) sessionBackgroundTasks(sessionID string) {
	running, ended := backgroundTasks(a.state.BackgroundTasks, sessionID)
	if len(running)+len(ended) == 0 {
		return
	}
	a.sessionActivitySection("Background tasks", func() {
		if len(running) > 0 {
			designsystem.ScrollViewport(ui.NewScrollState()).Key("session-background-tasks:"+sessionID).Style(s.Width(s.Fill), s.MaxHeight(180)).Children(func() {
				for _, task := range running {
					a.sessionActivityRow("background-task:"+task.ID, task.ID, task.Title,
						"Running", a.backgroundTaskDuration(task), func() { a.openBackgroundTask(task) },
						func() { a.stopBackgroundTask(task) })
				}
			})
		}
		if len(ended) > 0 {
			a.controlSessionActivityGroup("Completed", len(ended)).Key("session-background-tasks-ended:" + sessionID).
				OnClick(func() { a.workspace.OpenBackgroundTasks(sessionID) })
		}
	})
}

func (a *App) stopBackgroundTask(task contracts.BackgroundTask) {
	a.dispatch(contracts.StopTask{SessionID: task.SessionID, ID: task.ID})
}

func (a *App) openBackgroundTask(task contracts.BackgroundTask) {
	a.workspace.OpenBackgroundTask(task.ID, task.Title)
}

func (a *App) backgroundTaskDuration(task contracts.BackgroundTask) func() string {
	if task.Status != "running" && task.FinishedAt.IsZero() {
		return func() string { return metricDuration(0, false) }
	}
	return a.sessionActivityDuration(task.StartedAt, task.FinishedAt)
}

func taskStatusLabel(status string) string {
	switch status {
	case "running", "working":
		return "Running"
	case "completed":
		return "Completed"
	case "failed", "errored":
		return "Failed"
	case "killed", "interrupted", "cancelled":
		return "Stopped"
	default:
		return "Ended"
	}
}

func (a *App) backgroundTaskDirectoryView(sessionID string) {
	tasks := ui.NewMemoFunc(func() []contracts.BackgroundTask {
		a.sessionInfoChanged.Get()
		return a.state.BackgroundTasks
	}, slices.Equal[[]contracts.BackgroundTask])
	designsystem.ScrollViewport(ui.NewScrollState()).Key("background-task-directory:"+sessionID).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
		ui.Text(tr("Background tasks")).Style(s.FontSize(design.TextSize(design.TextLarge)), s.FontWeight(600))
		ui.Dynamic(func() {
			running, ended := backgroundTasks(tasks.Get(), sessionID)
			a.backgroundTaskDirectoryGroup("Running", running)
			a.backgroundTaskDirectoryGroup("Ended", ended)
			if len(running)+len(ended) == 0 {
				ui.Text(tr("No background tasks"))
			}
		})
	})
}

func (a *App) backgroundTaskDirectoryGroup(title string, tasks []contracts.BackgroundTask) {
	if len(tasks) == 0 {
		return
	}
	ui.Text(tr(title)).Style(s.FontWeight(600))
	for _, task := range tasks {
		a.controlSessionActivity(
			task.Title, taskStatusLabel(task.Status), a.backgroundTaskDuration(task)).
			OnClick(func() { a.openBackgroundTask(task) })
	}
}

func (a *App) backgroundTaskDetailView(taskID string) {
	designsystem.ScrollViewport(ui.NewScrollState()).Key("background-task-detail:"+taskID).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
		ui.DynamicOn(func() contracts.BackgroundTask {
			a.sessionInfoChanged.Get()
			for _, t := range a.state.BackgroundTasks {
				if t.ID == taskID {
					return t
				}
			}
			return contracts.BackgroundTask{}
		}, func(task contracts.BackgroundTask) {
			if task.ID == "" {
				ui.Text(tr("Background task is no longer available"))
				return
			}
			ui.Text(task.Title).Style(s.FontSize(design.TextSize(design.TextLarge)), s.FontWeight(600))
			ui.Text(task.ID).Style(s.TextColor(a.palette.Muted))
			ui.Text(tr("Status") + ": " + tr(taskStatusLabel(task.Status)))
			duration := a.backgroundTaskDuration(task)
			designsystem.Counter(func() string { return tr("Duration") + ": " + duration() })
			if task.Command != "" {
				ui.Text(tr("Command")).Style(s.FontWeight(600))
				ui.Text(task.Command)
			}
			if task.Status == "running" {
				a.controlStopButton(tr("Stop task")).Key("background-task-detail-stop:" + taskID).Style(s.AlignSelf(s.Start)).
					OnClick(func() { a.stopBackgroundTask(task) })
			} else {
				ui.Text(tr("Exit code: %d", task.ExitCode))
			}
			if task.Error != "" {
				ui.Text(tr("Error") + ": " + task.Error)
			}
		})
	})
}
