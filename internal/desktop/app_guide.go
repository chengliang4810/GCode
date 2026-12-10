package desktop

import (
	"errors"
	"fmt"
	"os"
	"runtime"

	"gcode/internal/design"
	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/ui"
)

type appGuide struct {
	path         string
	open, saving bool
	step         int
	permissions  map[permissionflow.Permission]permissionflow.Status
}

func (g *appGuide) load(path string) error {
	g.path = path
	if path == "" {
		return nil
	}
	_, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		g.open = true
		return nil
	}
	return err
}

func (a *App) startAppGuide() {
	a.guide = appGuide{path: a.guide.path, open: true}
}

func (a *App) finishAppGuide() {
	g := &a.guide
	if g.saving {
		return
	}
	if g.path == "" {
		g.open = false
		return
	}
	g.saving = true
	path := g.path
	a.backgroundTask(func() func() {
		err := os.WriteFile(path, []byte("1\n"), 0600)
		return func() {
			g.saving = false
			if err != nil {
				a.notification(toastError, a.t("Could not save the App guide preference.")+" "+err.Error())
			}
			g.open = err != nil
		}
	})
}

var guidePermissions = []permissionflow.Permission{permissionflow.FullDiskAccess, permissionflow.Accessibility, permissionflow.ScreenRecording}

func (a *App) checkGuidePermissions() {
	a.backgroundTask(func() func() {
		status := make(map[permissionflow.Permission]permissionflow.Status)
		for _, p := range guidePermissions {
			status[p], _ = permissionflow.Check(p)
		}
		return func() { a.guide.permissions = status }
	})
}

func (a *App) guidePermissionStep(c *ui.Context) {
	ui.Text(c, tr(c, "Permissions are optional and can be changed later.")).FillWidth().Wrap()
	for _, p := range guidePermissions {
		a.settingsRow(c, p.Title(), "", func() {
			if status, ok := a.guide.permissions[p]; ok {
				label := "Not granted"
				if status == permissionflow.Granted {
					label = "Granted"
				} else if status == permissionflow.Unknown {
					label = "Unknown"
				}
				ui.Text(c, tr(c, label))
			}
			textButton(c.Key("open-"+string(p)), tr(c, "Open System Settings")).OnClick(func() {
				if err := permissionflow.OpenSettings(p); err != nil {
					a.notification(toastError, err.Error())
				}
			})
		})
	}
	services := c.Services()
	a.settingsRow(c, "Notifications", "", func() {
		textButton(c.Key("open-notifications"), tr(c, "Open System Settings")).OnClick(func() { services.OpenURL("x-apple.systempreferences:com.apple.preference.notifications") })
	})
	textButton(c.Key("refresh-permission-status"), tr(c, "Check again")).OnClick(a.checkGuidePermissions)
}

func (a *App) appGuideDialog(c *ui.Context) {
	g := &a.guide
	if !g.open {
		return
	}
	last := 1
	if runtime.GOOS == "darwin" {
		last = 2
	}
	open := true
	a.drawSettingsDialog(c, "app-guide-dialog", "App guide", &open, 620, g.saving, "", func() {
		ui.Text(c, fmt.Sprintf(a.t("Step %d of %d"), g.step+1, last+1)).TextColor(a.palette.Muted)
		switch g.step {
		case 0:
			sectionTitle(c, tr(c, "Language and appearance"))
			a.settingsRow(c, "Language", "", func() { a.languageChoice(c) })
			p := &a.state.Settings.Appearance
			a.settingsRow(c, "Color scheme", "", func() {
				a.settingsChoice(c, "Color scheme", &p.Mode, []settingOption{{"system", "System"}, {"light", "Light"}, {"dark", "Dark"}}, func() { p.ThemeID = "" })
			})
			a.themeChoiceRow(c, false)
			a.themeChoiceRow(c, true)
		case last:
			sectionTitle(c, tr(c, "Welcome to GCode"))
			for _, item := range []struct{ glyph, text string }{
				{"chat-round-line", "Select a model in the message box to start your first conversation."},
				{"magic-stick-3", "Type @ in a draft to choose a skill."},
				{"clock-circle", "Open Automations in the sidebar to schedule a recurring task."},
			} {
				ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
					icon(c, item.glyph, 18)
					ui.Text(c, tr(c, item.text)).Grow(1).MinWidth(0).Wrap()
				})
			}
		default:
			a.guidePermissionStep(c)
		}
	}, func() {
		ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
			textButton(c.Key("guide-skip"), tr(c, "Skip")).Disabled(g.saving).OnClick(a.finishAppGuide)
			ui.Spacer(c).Grow(1)
			if g.step > 0 {
				textButton(c.Key("guide-back"), tr(c, "Back")).Disabled(g.saving).OnClick(func() { g.step-- })
			}
			if g.step == last {
				primaryButton(c.Key("guide-finish"), tr(c, "Get started")).Disabled(g.saving).OnClick(a.finishAppGuide)
			} else {
				primaryButton(c.Key("guide-next"), tr(c, "Next")).Disabled(g.saving).OnClick(func() {
					g.step++
					if g.step < last {
						a.checkGuidePermissions()
					}
				})
			}
		})
	})
	if !open {
		a.finishAppGuide()
	}
}

func (a *App) languageChoice(c *ui.Context) {
	a.settingsChoice(c, "Language", &a.state.Settings.General.Language, []settingOption{{"zh-CN", "简体中文"}, {"en", "English"}}, nil)
}

func (a *App) themeChoiceRow(c *ui.Context, dark bool) {
	p := &a.state.Settings.Appearance
	title, value := "Light theme", &p.LightThemeID
	if dark {
		title, value = "Dark theme", &p.DarkThemeID
	}
	a.settingsRow(c, title, "", func() {
		var opts []settingOption
		for _, theme := range design.Themes() {
			if (theme.Appearance == "dark") == dark {
				opts = append(opts, settingOption{theme.ID, theme.Name})
			}
		}
		a.settingsChoice(c, title, value, opts, func() { p.ThemeID = "" })
	})
}
