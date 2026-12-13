package desktop

import (
	"errors"
	"os"
	"runtime"

	"gcode/internal/design"
	"github.com/egoist/mygo/plugins/permissionflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type appGuide struct {
	path        string
	open        *ui.Signal[bool]
	saving      bool
	permissions *ui.Signal[map[permissionflow.Permission]permissionflow.Status]
}

func (g *appGuide) load(path string) error {
	g.path = path
	g.open = ui.NewSignal(false)
	g.permissions = ui.NewSignalFunc(map[permissionflow.Permission]permissionflow.Status(nil), nil)
	if path == "" {
		return nil
	}
	_, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		g.open.Set(true)
		return nil
	}
	return err
}

func (a *App) startAppGuide() {
	a.guide.open.Set(true)
}

func (a *App) saveGuideCompletion() {
	g := &a.guide
	if g.saving || g.path == "" {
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
				g.open.Set(true)
			}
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
		return func() { a.guide.permissions.Set(status) }
	})
}

func (a *App) guidePermissionStep() {
	c := ui.Current()
	ui.Text(tr("Permissions are optional and can be changed later.")).Style(s.Width(s.Fill))
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for _, p := range guidePermissions {
		a.settingsRow(p.Title(), "", func() {
			ui.Dynamic(func() {
				status, ok := a.guide.permissions.Get()[p]
				if !ok {
					return
				}
				label := "Not granted"
				if status == permissionflow.Granted {
					label = "Granted"
				} else if status == permissionflow.Unknown {
					label = "Unknown"
				}
				ui.Text(tr(label))
			})
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Open System Settings")).OnClick(func() {
				if err := permissionflow.OpenSettings(p); err != nil {
					a.notification(toastError, err.Error())
				}
			})
		})
	}
	// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
	services := c
	a.settingsRow("Notifications", "", func() {
		// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
		textButton(tr("Open System Settings")).OnClick(func() { services.OpenURL("x-apple.systempreferences:com.apple.preference.notifications") })
	})
	// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
	textButton(tr("Check again")).OnClick(a.checkGuidePermissions)
}

func (a *App) appGuideDialog() {
	g := &a.guide
	step := ui.NewSignal(0)
	ui.Watch(g.open.Get, func(open, _ bool) {
		if !open {
			step.Set(0)
			a.saveGuideCompletion()
		}
	})
	last := 1
	if runtime.GOOS == "darwin" {
		last = 2
	}
	closeGuide := func() { g.open.Set(false) }
	a.drawSettingsDialogSignal("app-guide-dialog", "App guide", g.open, 620, false, "", func() {
		ui.DynamicOn(step.Get, func(page int) {
			ui.Textf(a.t("Step %d of %d"), page+1, last+1).Style(s.TextColor(a.palette.Muted))
			switch page {
			case 0:
				sectionTitle(tr("Language and appearance"))
				a.settingsRow("Language", "", func() { a.languageChoice() })
				p := &a.state.Settings.Appearance
				a.settingsRow("Color scheme", "", func() {
					a.settingsChoice("Color scheme", &p.Mode, []settingOption{{"system", "System"}, {"light", "Light"}, {"dark", "Dark"}}, func() { p.ThemeID = "" })
				})
				a.themeChoiceRow(false)
				a.themeChoiceRow(true)
			case last:
				sectionTitle(tr("Welcome to GCode"))
				for _, item := range []struct{ glyph, text string }{
					{"chat-round-line", "Select a model in the message box to start your first conversation."},
					{"magic-stick-3", "Type @ in a draft to choose a skill."},
					{"clock-circle", "Open Automations in the sidebar to schedule a recurring task."},
				} {
					ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
						icon(item.glyph, 18)
						ui.Text(tr(item.text)).Style(s.Grow(1), s.MinWidth(0))
					})
				}
			default:
				a.guidePermissionStep()
			}
		})
	}, func() {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8)).Children(func() {
			textButton(tr("Skip")).Key("guide-skip").OnClick(closeGuide)
			ui.Spacer().Style(s.Grow(1))
			ui.DynamicOn(step.Get, func(page int) {
				if page > 0 {
					textButton(tr("Back")).Key("guide-back").OnClick(func() { step.Set(page - 1) })
				}
				if page == last {
					primaryButton(tr("Get started")).Key("guide-finish").OnClick(closeGuide)
					return
				}
				primaryButton(tr("Next")).Key("guide-next").OnClick(func() {
					step.Set(page + 1)
					if page+1 < last {
						a.checkGuidePermissions()
					}
				})
			})
		})
	})
}

func (a *App) languageChoice() {
	a.settingsChoice("Language", &a.state.Settings.General.Language, []settingOption{{"zh-CN", "简体中文"}, {"en", "English"}}, nil)
}

func (a *App) themeChoiceRow(dark bool) {
	p := &a.state.Settings.Appearance
	title, value := "Light theme", &p.LightThemeID
	if dark {
		title, value = "Dark theme", &p.DarkThemeID
	}
	a.settingsRow(title, "", func() {
		var opts []settingOption
		for _, theme := range design.Themes() {
			if (theme.Appearance == "dark") == dark {
				opts = append(opts, settingOption{theme.ID, theme.Name})
			}
		}
		a.settingsChoice(title, value, opts, func() { p.ThemeID = "" })
	})
}
