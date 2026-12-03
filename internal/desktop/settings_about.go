package desktop

import (
	"gcode/internal/design"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const gcodeGitHubURL = "https://github.com/chengliang4810/GCode"

func (a *App) aboutSettings(c *ui.Context) {
	services := c.Services()
	a.aboutVersion(c)
	a.settingsCard(c, func() {
		ui.Column(c.Key("about-introduction")).FillWidth().Label(tr(c, "About GCode")).Padding(12, 16).Gap(16).Children(func() {
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				ui.Text(c, "GCode").FontSize(design.TextSize(c, design.TextTitle)).FontWeight(600)
				ui.Text(c, tr(c, "GCode means “Go Code” — an invitation to start coding — and also stands for Go, the language it is built with.")).
					FontSize(design.TextSize(c, design.TextBase)).TextColor(c.Theme().TextMuted)
			})
			// Capabilities stay one line each: the about page states what the
			// build is, and the settings pages themselves explain how it works.
			ui.Column(c.Key("about-features")).FillWidth().Label(tr(c, "GCode capabilities")).Gap(4).Children(func() {
				for _, key := range []string{
					"Three model protocols: OpenAI Chat Completions, OpenAI Responses and Anthropic Messages, with providers you configure yourself.",
					"Native desktop UI over the same Go core: chat, files, terminal, Git and subagents.",
					"Local conversations by default; the core also runs headless on a server you own.",
				} {
					ui.Text(c.Key("about-capability-"+key[:12]), tr(c, key)).
						FontSize(design.TextSize(c, design.TextBase)).TextColor(c.Theme().TextMuted).LineHeight(1.5)
				}
			})
		})
	})
	a.settingsCard(c, func() {
		a.settingsDataRow(c, "GitHub", gcodeGitHubURL, func() {
			textButton(c.Key("about-github"), tr(c, "View on GitHub")).
				OnClick(func() { services.OpenURL(gcodeGitHubURL) })
		})
	})
	a.performanceSettings(c)
}

func (a *App) performanceSettings(c *ui.Context) {
	if a.capturePerformance == nil {
		return
	}
	a.settingsCard(c, func() {
		a.settingsRow(c, "Performance diagnostics", "Records local process resources every 10 seconds. Capturing takes 15 seconds and includes a garbage collection.", func() {})
		ui.Column(c).FillWidth().Padding(0, 16, 12, 16).Gap(8).Children(func() {
			ui.Row(c).Wrap().Gap(8).Children(func() {
				textButton(c.Key("performance-open-logs"), tr(c, "Open logs folder")).OnClick(func() { a.openPerformanceDirectory(a.performanceLogDirectory) })
				label := "Capture performance (15s)"
				if a.performanceCapturing {
					label = "Capturing performance…"
				}
				textButton(c.Key("performance-capture"), tr(c, label)).Disabled(a.performanceCapturing).OnClick(a.startPerformanceCapture)
			})
			if a.performanceResult != "" {
				ui.Text(c.Key("performance-result"), a.performanceResult).FillWidth().Selectable().TextColor(a.palette.Muted)
			}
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
					a.errorText = err.Error()
				}
			})
		}
	}()
}

func (a *App) startPerformanceCapture() {
	if a.capturePerformance == nil || a.performanceCapturing || a.win == nil || a.closed {
		return
	}
	a.performanceCapturing, a.performanceResult = true, ""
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
			a.performanceCapturing = false
			if err != nil {
				a.performanceResult = a.t("Performance capture failed") + ": " + err.Error()
				return
			}
			a.performanceResult = a.t("Performance capture saved") + ": " + directory
		})
	}()
}
