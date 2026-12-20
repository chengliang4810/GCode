package desktop

import (
	"slices"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/i18n"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) sessionActivitySection(label string, body func()) {
	// TODO(mygo 1.0): .Height(design.Controls().BorderWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Margin(design.Controls().OptionPaddingX) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(s.AlignSelf(s.Stretch), s.Height(design.Controls().BorderWidth), s.NoShrink(true), s.Margin(0, design.Controls().OptionPaddingX), s.Background(a.palette.Border))
	ui.Column().Style(s.Width(s.Fill), s.Padding(10, 0)).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr(label)).Style(s.FontSize(design.TextSize(design.TextSmall)), s.FontWeight(500), s.TextColor(a.palette.Muted), s.Padding(0, 12, 4, 12))
		body()
	})
}

func (a *App) sessionActivityRow(key, id, title, status string, duration func() string, open, stop func()) {
	row := func() {
		// TODO(mygo 1.0): controlSessionActivity no longer takes a context: give the key to the element it makes with .Key
		a.controlSessionActivity(title, status, duration).OnClick(open)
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

func liveDuration(active bool, format func() string) func() string {
	if !active {
		value := format()
		return func() string { return value }
	}
	c := ui.Current()
	display := ui.NewSignal(format())
	var cancel func()
	var tick func()
	tick = func() {
		display.Set(format())
		cancel = c.After(time.Second, tick)
	}
	cancel = c.After(time.Second, tick)
	ui.OnCleanup(func() { cancel() })
	return display.Get
}

func (a *App) sessionActivityDuration(start, finish time.Time) func() string {
	return liveDuration(!start.IsZero() && finish.IsZero(), func() string {
		if start.IsZero() {
			return metricDuration(0, false)
		}
		end := finish
		if end.IsZero() {
			end = a.metricsNow()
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
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(running) > 0 {
			ui.ScrollView().Key("session-background-tasks:"+sessionID).Style(s.Width(s.Fill), s.MaxHeight(180)).Children(func() {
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

func (a *App) backgroundTaskDirectoryView(sessionID string) {
	tasks := ui.NewMemoFunc(func() []contracts.BackgroundTask {
		a.sessionInfoChanged.Get()
		return a.state.BackgroundTasks
	}, slices.Equal[[]contracts.BackgroundTask])
	ui.ScrollView().Key("background-task-directory:"+sessionID).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
		ui.Text(tr("Background tasks")).Style(s.FontSize(design.TextSize(design.TextLarge)), s.FontWeight(600))
		ui.Dynamic(func() {
			running, ended := backgroundTasks(tasks.Get(), sessionID)
			a.backgroundTaskDirectoryGroup("Running", running)
			a.backgroundTaskDirectoryGroup("Ended", ended)
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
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
		// TODO(mygo 1.0): controlSessionActivity no longer takes a context: give the key to the element it makes with .Key
		a.controlSessionActivity(
			task.Title, backgroundTaskStatus(task.Status), a.backgroundTaskDuration(task)).
			OnClick(func() { a.openBackgroundTask(task) })
	}
}

func (a *App) backgroundTaskDetailView(taskID string) {
	ui.ScrollView().Key("background-task-detail:"+taskID).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Gap(8)).Children(func() {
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
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(task.ID).Style(s.TextColor(a.palette.Muted))
			ui.Text(tr("Status") + ": " + tr(backgroundTaskStatus(task.Status)))
			duration := a.backgroundTaskDuration(task)
			ui.Text(func() string { return tr("Duration") + ": " + duration() }).Style(s.FontFeatures("tnum"))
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
