package desktop

import (
	"errors"

	"gcode/internal/diagnostics"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const gcodeGitHubURL = "https://github.com/chengliang4810/GCode"

type performanceCaptureState struct {
	running bool
	result  string
}

func (a *App) performanceCaptureStatus() *ui.Signal[performanceCaptureState] {
	if a.performanceCapture == nil {
		a.performanceCapture = ui.NewSignal(performanceCaptureState{})
	}
	return a.performanceCapture
}

func (a *App) aboutSettings() {
	c := ui.Current()
	services := c
	a.aboutVersion()
	a.settingsCard(func() {
		a.settingsDataRow("GitHub", gcodeGitHubURL, func() {
			textButton(tr("View on GitHub")).Key("about-github").
				OnClick(func() { services.OpenURL(gcodeGitHubURL) })
		})
	})
	a.performanceSettings()
}

func (a *App) performanceSettings() {
	if a.capturePerformance == nil {
		return
	}
	status := a.performanceCaptureStatus()
	a.settingsCard(func() {
		a.settingsRow("Performance diagnostics", "Records local process resources every 10 seconds. Capturing takes 15 seconds and includes a garbage collection.", func() {})
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, 16, 12, 16), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
				textButton(tr("Open logs folder")).Key("performance-open-logs").OnClick(func() { a.openPerformanceDirectory(a.performanceLogDirectory) })
				ui.DynamicOn(func() bool { return status.Get().running }, func(running bool) {
					label := "Capture performance (15s)"
					if running {
						label = "Capturing performance…"
					}
					textButton(tr(label)).Key("performance-capture").Disabled(running).OnClick(a.startPerformanceCapture)
				})
			})
			result := func() string { return status.Get().result }
			ui.Show(func() bool { return result() != "" }, func() {
				ui.Text(result).Key("performance-result").Style(s.Width(s.Fill), s.TextColor(a.palette.Muted)).Selectable()
			})
		})
	})
}

func (a *App) openPerformanceDirectory(path string) {
	if a.win == nil || path == "" {
		return
	}
	window := a.win
	go func() {
		if err := mygo.Shell.OpenPath(path); err != nil {
			window.Update(func() {
				if !a.closed {
					a.setError(err.Error())
				}
			})
		}
	}()
}

func (a *App) startPerformanceCapture() {
	if a.capturePerformance == nil || a.win == nil || a.closed {
		return
	}
	status := a.performanceCaptureStatus()
	if status.Peek().running {
		return
	}
	status.Set(performanceCaptureState{running: true})
	done := make(chan struct{})
	a.performanceDone = done
	ctx, capture, window := a.ctx, a.capturePerformance, a.win
	go func() {
		defer close(done)
		directory, err := capture(ctx)
		window.Update(func() {
			if a.closed {
				return
			}
			if errors.Is(err, diagnostics.ErrLogSpace) {
				status.Set(performanceCaptureState{result: a.t("Performance capture paused. Check local disk space and try again.")})
				return
			}
			if err != nil {
				status.Set(performanceCaptureState{result: a.t("Performance capture failed") + ": " + err.Error()})
				return
			}
			status.Set(performanceCaptureState{result: a.t("Performance capture saved") + ": " + directory})
		})
	}()
}
