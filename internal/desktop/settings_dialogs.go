package desktop

import (
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type settingsRemovalState struct {
	Open           *ui.Signal[bool]
	Kind, ID, Name string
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
			iconButton("close", tr("Close dialog")).Disabled(busy).OnClick(func() { visible.Set(false) })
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

func (a *App) confirmSettingsRemoval(kind, id, name string) {
	state := &a.settingsRemoval
	state.Kind, state.ID, state.Name = kind, id, name
	state.visibility().Set(true)
}

func (a *App) settingsRemovalDialog() {
	state := &a.settingsRemoval
	a.drawSettingsDialogSignal("settings-remove-confirm", "Confirm removal", state.visibility(), 440, false, "", func() {
		ui.Textf(tr("Remove “%s”?"), state.Name).Style(s.Width(s.Fill))
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Cancel")).OnClick(func() {
				state.visibility().Set(false)
			})
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Remove")).Label(tr("Confirm delete")).OnClick(func() {
				state.visibility().Set(false)
				switch state.Kind {
				case "virtualRoute":
					a.dispatch(contracts.Command{Kind: "virtualRoute.delete", ID: state.ID})
				case "provider":
					a.dispatch(contracts.Command{Kind: "provider.delete", ID: state.ID})
				case "mcp", "skill", "command":
					if state.Kind == "skill" {
						a.capabilityUI.skillDialogSelection().Set(skillDialogClosed)
					}
					a.dispatch(contracts.Command{Kind: "resource." + state.Kind + ".delete", ID: state.ID})
				case "subagent":
					a.state.Settings.Subagents = slices.DeleteFunc(contracts.CloneSubagentProfiles(a.state.Settings.Subagents),
						func(profile contracts.SubagentProfile) bool { return profile.ID == state.ID })
					if !contracts.IsBuiltinSubagent(state.ID) {
						a.startSubagentSave(state.ID, true)
						return
					}
					a.saveSettings()
				case "hook":
					a.state.Settings.Hooks = slices.DeleteFunc(contracts.CloneHookRules(a.state.Settings.Hooks),
						func(rule contracts.HookRule) bool { return rule.ID == state.ID })
					a.saveSettings()
				}
			})
		})
	}, nil)
}

func (a *App) selectSettingsSection(section string) {
	section = a.canonicalSettingsSection(section)
	if section != "Subagents" {
		a.teamTemplatesUI.detailsVisibility().Set(false)
	}
	if section == "Subagents" && a.section != section {
		a.teamTemplatesUI.loadedKey = ""
	}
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
	a.modelsUI.inlineDirty, a.modelsUI.showKey = false, false
	a.modelsUI.revealedKey, a.modelsUI.keyLoading = "", false
	a.modelsUI.keyRequest++
	a.modelsUI.refreshProviders()
	state := &a.capabilityUI
	state.plugins.closeConfig()
	state.plugins.showDetails("")
	state.plugins.showSources(false)
	state.plugins.sourceOpen = false
	state.plugins.source = contracts.PluginMarketplaceInput{}
	state.plugins.sourcePending, state.plugins.sourceError = "", ""
	resourceEditorVisibility(&state.mcpOpen).Set(false)
	resourceEditorVisibility(&state.commandOpen).Set(false)
	resourceEditorVisibility(&state.hookOpen).Set(false)
	state.skillDialogSelection().Set(skillDialogClosed)
	state.mcpEnv, state.mcpHeaders, state.mcpJSON = "", "", ""
	state.pendingHookSave = nil
	a.settingsRemoval.visibility().Set(false)
	a.closeSettingsImport()
	a.dismissProviderImport()
	a.dismissProviderExport()
	a.section = section
	a.routeEditor.visibility().Set(false)
	a.syncCloudSettingsPage()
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
