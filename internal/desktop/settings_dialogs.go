package desktop

import (
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type settingsRemovalState struct {
	Open   *ui.Signal[bool]
	Name   string
	remove func()
}

func (a *App) drawSettingsDialogSignal(key, title string, visible *ui.Signal[bool], width float32, draw, footer func()) {
	a.drawSettingsDialogContent(key, func() string { return tr(title) }, visible, width,
		func() bool { return false }, nil, draw, footer)
}

func (a *App) drawSettingsDialogContent(key string, title func() string, visible *ui.Signal[bool], width float32, busy func() bool, errorText func() string, draw, footer func(), source ...*ui.Rect) {
	a.drawSettingsDialogFrame(key, title, visible, width, busy, errorText, func(limit func() float32) {
		designsystem.ScrollViewport(ui.NewScrollState()).Key("dialog-content").Disabled(busy).Style(s.Width(s.Fill), s.MaxHeight(limit), s.Padding(4, 12, 4, 4), s.Gap(12)).Children(draw)
	}, footer, source...)
}

func (a *App) drawSettingsDialogFrame(key string, title func() string, visible *ui.Signal[bool], width float32, busy func() bool, errorText func() string, draw func(func() float32), footer func(), source ...*ui.Rect) {
	viewport := ui.Current().Size()
	ui.Watch(visible.Get, func(open, wasOpen bool) {
		if wasOpen && !open && busy() {
			visible.Set(true)
		}
	})
	designsystem.Dialog(visible, a.palette, func(panel ui.Element) {
		panel.Key(key).Label(title).Style(
			s.Width(func() float32 { return max(1, min(width, viewport.Get().Width-40)) }),
			s.MaxHeight(func() float32 { return max(1, viewport.Get().Height-40) }),
			s.Padding(20),
		)
		ui.Row().Style(s.Width(s.Fill), s.Margin(0, 0, 16, 0), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Text(title).Style(s.Grow(1), s.MinWidth(0), s.FontSize(design.TextSize(design.TextXL)), s.FontWeight(600))
			iconButton("close", tr("Close dialog")).Key("dialog-close").KeepFocus().Disabled(busy).OnClick(func() { visible.Set(false) })
		})
		detailsHeight := design.TextSize(design.TextBase) * 3
		var feedbackHeight float32
		if errorText != nil {
			feedbackHeight = detailsHeight + 18
		} else if footer != nil {
			feedbackHeight = 16
		}
		reserve := 128 + feedbackHeight
		if footer != nil {
			reserve += 48
		}
		draw(func() float32 { return max(1, viewport.Get().Height-reserve) })
		if errorText != nil {
			ui.Column().Key(key+"-feedback").Style(s.Width(s.Fill), s.Height(feedbackHeight), s.Justify(s.Center)).Children(func() {
				ui.Show(func() bool { return errorText() != "" }, func() {
					inlineError(a.palette, key+"-error", errorText, detailsHeight)
				})
			})
		} else if footer != nil {
			ui.Box().Style(s.Height(feedbackHeight))
		}
		if footer != nil {
			ui.Column().Style(s.Width(s.Fill)).KeepFocus().Disabled(busy).Children(footer)
		}
	}, source...)
}

// Disabling a form releases keyboard focus. Remember it only for the lifetime
// of the mounted field so a failed submission can resume at the same input.
func retainDialogFocus(field ui.Element, busy func() bool) {
	var restore bool
	ui.Watch(field.Focused, func(focused, _ bool) {
		if !busy() {
			restore = focused
		}
	})
	ui.Watch(busy, func(saving, wasSaving bool) {
		if wasSaving && !saving && restore {
			field.Focus(ui.FocusOptions{PreventScroll: true})
		}
	})
}

func inlineError[V ui.StringValue](palette design.Tokens, key string, message V, maxHeight float32) {
	theme := ui.Current().Theme()
	background := palette.Danger.Alpha(.08).Over(theme.Surface)
	ui.Column().Key(key).Role(ui.RoleAlert).Label(message).Style(s.Width(s.Fill), s.Padding(4, 12), s.Radius(8),
		s.Background(background), s.BorderWidth(1), s.BorderColor(palette.Danger.Alpha(.4).Over(theme.Border))).Children(func() {
		designsystem.ScrollViewport(ui.NewScrollState()).Key(key+"-content").Style(s.Width(s.Fill), s.Padding(0, 12, 0, 0), s.MaxHeight(maxHeight)).
			Focusable().Label(tr("Error details")).Children(func() {
			ui.Text(message).Style(s.Width(s.Fill), s.TextColor(palette.Readable(palette.Danger))).Selectable()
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
	a.drawSettingsDialogSignal("settings-remove-confirm", "Confirm removal", state.visibility(), 440, func() {
		ui.Textf(tr("Remove “%s”?"), state.Name).Style(s.Width(s.Fill))
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			textButton(tr("Cancel")).Key("settings-remove-cancel").OnClick(func() {
				state.remove = nil
				state.visibility().Set(false)
			})
			designsystem.HoldDelete(tr("Confirm delete"), nil, func() {
				state.visibility().Set(false)
				remove := state.remove
				state.remove = nil
				if remove != nil {
					remove()
				}
			}).Key("settings-remove-confirm-action")
		})
	}, nil)
}

func (a *App) selectSettingsSection(section string) {
	section = a.canonicalSettingsSection(section)
	if a.fileSubagentsUI.pendingID != "" || a.modelsUI.fetchPendingID != "" {
		return
	}
	if a.section == "Model settings" {
		if section == a.section {
			return
		}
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
	if a.fileSubagentsUI.visible != nil {
		a.fileSubagentsUI.visible.Set(false)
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
	state.hookHeaders = ""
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
