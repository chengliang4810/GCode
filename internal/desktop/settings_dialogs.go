package desktop

import (
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type settingsRemovalState struct {
	Open   *ui.Signal[bool]
	Name   string
	remove func()
}

func (a *App) settingsDialog(key, title string, open *bool, width float32, draw func()) {
	a.settingsDialogWithFooter(key, title, open, width, draw, nil)
}

func (a *App) settingsDialogWithFooter(key, title string, open *bool, width float32, draw, footer func()) {
	a.drawSettingsDialog(key, title, open, width, false, "", draw, footer)
}

func (a *App) drawSettingsDialog(key, title string, open *bool, width float32, busy bool, errorText string, draw, footer func()) {
	visible := ui.NewSignal(*open)
	ui.Watch(visible.Get, func(shown, _ bool) {
		if !shown && busy {
			visible.Set(true)
			return
		}
		*open = shown
	})
	a.drawSettingsDialogSignal(key, title, visible, width, busy, errorText, draw, footer)
}

func (a *App) drawSettingsDialogSignal(key, title string, visible *ui.Signal[bool], width float32, busy bool, errorText string, draw, footer func()) {
	a.drawSettingsDialogContent(key, func() string { return tr(title) }, visible, width,
		func() bool { return busy }, func() string { return errorText }, draw, footer)
}

func (a *App) drawSettingsDialogContent(key string, title func() string, visible *ui.Signal[bool], width float32, busy func() bool, errorText func() string, draw, footer func()) {
	viewport := ui.Current().Size()
	ui.DialogBase(visible, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, .45)))
		panel.Key(key).Label(title).Style(
			s.Width(func() float32 { return max(1, min(width, viewport.Get().Width-40)) }),
			s.MaxHeight(func() float32 { return max(1, viewport.Get().Height-40) }),
			s.Padding(20), s.Gap(16), s.Radius(12),
			s.Background(design.FloatingSurface(a.palette, "opaque", false)), s.BorderWidth(1), s.BorderColor(a.palette.Border),
		)
		a.animateDialogEntry(panel)
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Text(title).Style(s.Grow(1), s.MinWidth(0), s.FontSize(design.TextSize(design.TextXL)), s.FontWeight(600))
			iconButton("close", tr("Close dialog")).Key("dialog-close").Disabled(busy).OnClick(func() { visible.Set(false) })
		})
		reserve := float32(160)
		if footer != nil {
			reserve += 48
		}
		errorLimit := func() float32 { return min(144, viewport.Get().Height/4) }
		ui.ScrollView().Key("dialog-content").Style(s.Width(s.Fill), s.MaxHeight(func() float32 {
			used := reserve
			if errorText() != "" {
				used += errorLimit() + 16
			}
			return max(1, viewport.Get().Height-used)
		}), s.Gap(12)).
			Children(draw)
		ui.Dynamic(func() {
			if message := errorText(); message != "" {
				a.settingsInlineError(key+"-error", message, max(1, errorLimit()-18))
			}
		})
		if footer != nil {
			footer()
		}
	})
}

func (a *App) settingsInlineError(key, message string, maxHeight float32) {
	c := ui.Current()
	theme := c.Theme()
	// TODO(mygo 1.0): .Background(s.Palette.Danger.Alpha(.08).Over(theme.Surface)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(s.Palette.Danger.Alpha(.4).Over(theme.Border)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key(key).Role(ui.RoleAlert).Label(message).Style(s.Width(s.Fill), s.Padding(8, 12), s.Radius(8), s.Background(s.Palette.
		Danger.Alpha(.08).Over(theme.Surface)), s.BorderWidth(1), s.BorderColor(s.Palette.
		Danger.Alpha(.4).Over(theme.Border))).Children(func() {
		ui.ScrollView().Key(key+"-content").Style(s.Width(s.Fill), s.MaxHeight(maxHeight)).
			Focusable().Label(tr("Error details")).Children(func() {
			// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(message).Style(s.Width(s.Fill), s.TextColor(a.palette.Readable(a.palette.Danger))).Selectable()
		})
	})
}

func (state *settingsRemovalState) visibility() *ui.Signal[bool] {
	if state.Open == nil {
		state.Open = ui.NewSignal(false)
	}
	return state.Open
}

func (a *App) confirmSettingsRemoval(name string, remove func()) {
	state := &a.settingsRemoval
	state.Name, state.remove = name, remove
	state.visibility().Set(true)
}

func (a *App) confirmProviderRemoval(id, name string) {
	version := a.modelsUI.inlineVersion
	a.confirmSettingsRemoval(name, func() { a.dispatch(contracts.DeleteProvider{ID: id, Version: version}) })
}

func (a *App) confirmMCPRemoval(id, name string) {
	command := a.mcpAction(contracts.DeleteMCP, id, a.capabilityUI.mcpScope)
	a.confirmSettingsRemoval(name, func() { a.dispatch(command) })
}

func (a *App) confirmSubagentRemoval(id, name string) {
	a.confirmSettingsRemoval(name, func() {
		a.state.Settings.Subagents = slices.DeleteFunc(contracts.CloneSubagentProfiles(a.state.Settings.Subagents),
			func(profile contracts.SubagentProfile) bool { return profile.ID == id })
		if !contracts.IsBuiltinSubagent(id) {
			a.startSubagentSave(id, true)
			return
		}
		a.saveSettings()
	})
}

func (a *App) confirmHookRemoval(id, name string) {
	a.confirmSettingsRemoval(name, func() {
		a.state.Settings.Hooks = slices.DeleteFunc(contracts.CloneHookRules(a.state.Settings.Hooks),
			func(rule contracts.HookRule) bool { return rule.ID == id })
		a.saveSettings()
	})
}

func (a *App) settingsRemovalDialog() {
	state := &a.settingsRemoval
	a.drawSettingsDialogSignal("settings-remove-confirm", "Confirm removal", state.visibility(), 440, false, "", func() {
		ui.Textf(tr("Remove “%s”?"), state.Name).Style(s.Width(s.Fill))
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			textButton(tr("Cancel")).Key("settings-remove-cancel").OnClick(func() {
				state.remove = nil
				state.visibility().Set(false)
			})
			textButton(tr("Remove")).Key("settings-remove-confirm-action").Label(tr("Confirm delete")).OnClick(func() {
				state.visibility().Set(false)
				remove := state.remove
				state.remove = nil
				if remove != nil {
					remove()
				}
			})
		})
	}, nil)
}

func (a *App) selectSettingsSection(section string) {
	section = a.canonicalSettingsSection(section)
	if a.section == "Model settings" && section != a.section && a.modelsUI.inlineID != "" {
		if a.modelsUI.inlineSaving {
			a.modelsUI.nextSection = section
			return
		}
		if a.modelsUI.inlineDirty {
			a.modelsUI.nextSection = section
			if !a.saveInlineProvider() {
				a.modelsUI.nextSection = ""
			}
			return
		}
	}
	if section != a.section {
		a.flushSettingsEdits()
	}
	a.runtimeUI.subagentVisibility().Set(false)
	a.runtimeUI.key, a.runtimeUI.provider.ID, a.runtimeUI.subagent.ID = "", "", ""
	a.dismissModelFetch()
	a.dismissProviderLogo()
	a.modelsUI.metadataVisibility().Set(false)
	a.cancelModelMetadataLookup()
	a.modelsUI.pendingKey, a.modelsUI.pendingCommand = "", ""
	a.modelsUI.inlineID, a.modelsUI.inlineError = "", ""
	a.modelsUI.inlineDirty, a.modelsUI.inlineConflict = false, false
	a.modelsUI.resetKeyReveal()
	a.modelsUI.refreshProviders()
	state := &a.capabilityUI
	resourceEditorVisibility(&state.mcpOpen).Set(false)
	resourceEditorVisibility(&state.directoryOpen).Set(false)
	resourceEditorVisibility(&state.hookOpen).Set(false)
	state.mcpEnv, state.mcpHeaders, state.mcpJSON = "", "", ""
	state.pendingHookSave = nil
	a.settingsRemoval.remove = nil
	a.settingsRemoval.visibility().Set(false)
	a.closeSettingsImport()
	a.dismissProviderImport()
	a.dismissProviderExport()
	a.section = section
	if section == "Personalization" {
		a.loadGlobalAgentsDraft()
	}
	if section == "Usage statistics" {
		a.refreshAppUsage()
	}
	if a.settingsSection != nil {
		a.settingsSection.Set(section)
	}
}

func (a *App) settingsEditorDialog(key, title string, open *bool, busy bool, width float32, errorText string, draw, footer func()) {
	actions := func() { ui.Column().Style(s.Width(s.Fill)).Disabled(busy).Children(footer) }
	a.drawSettingsDialog(key, title, open, width, busy, errorText, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Disabled(busy).Children(draw)
	}, actions)
}
