package desktop

import (
	"gcode/internal/design"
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
	// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
	services := c
	a.aboutVersion()
	a.settingsCard(func() {
		ui.Column().Key("about-introduction").Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(16)).Label(tr("About GCode")).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Text("GCode").Style(s.FontSize(design.TextSize(design.TextTitle)), s.FontWeight(600))
				ui.Text(tr("GCode means “Go Code” — an invitation to start coding — and also stands for Go, the language it is built with.")).
					Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(s.Palette.TextMuted))
			})
			// Capabilities stay one line each: the about page states what the
			// build is, and the settings pages themselves explain how it works.
			ui.Column().Key("about-features").Style(s.Width(s.Fill), s.Gap(4)).Label(tr("GCode capabilities")).Children(func() {
				for _, key := range []string{
					"Three model protocols: OpenAI Chat Completions, OpenAI Responses and Anthropic Messages, with providers you configure yourself.",
					"Native desktop UI over the same Go core: chat, files, terminal, Git and subagents.",
					"Local conversations by default; the core also runs headless on a server you own.",
				} {
					ui.Text(tr(key)).Key("about-capability-"+key[:12]).
						Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.5))
				}
			})
		})
	})
	a.settingsCard(func() {
		a.settingsDataRow("GitHub", gcodeGitHubURL, func() {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("View on GitHub")).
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
				// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
				textButton(tr("Open logs folder")).OnClick(func() { a.openPerformanceDirectory(a.performanceLogDirectory) })
				ui.DynamicOn(func() bool { return status.Get().running }, func(running bool) {
					label := "Capture performance (15s)"
					if running {
						label = "Capturing performance…"
					}
					textButton(tr(label)).Disabled(running).OnClick(a.startPerformanceCapture)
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
			if err != nil {
				status.Set(performanceCaptureState{result: a.t("Performance capture failed") + ": " + err.Error()})
				return
			}
			status.Set(performanceCaptureState{result: a.t("Performance capture saved") + ": " + directory})
		})
	}()
}
