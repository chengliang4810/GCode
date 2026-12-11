package desktop

import (
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type settingsRemovalState struct {
	Open           bool
	Kind, ID, Name string
}

func (a *App) settingsDialog(key, title string, open *bool, width float32, draw func()) {
	a.settingsDialogWithFooter(key, title, open, width, draw, nil)
}

func (a *App) settingsDialogWithFooter(key, title string, open *bool, width float32, draw, footer func()) {
	a.drawSettingsDialog(key, title, open, width, false, "", draw, footer)
}

func (a *App) drawSettingsDialog(key, title string, open *bool, width float32, busy bool, errorText string, draw, footer func()) {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	w, h := c.Size()
	visible := *open
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep visible in a *ui.Signal and pass it
	ui.DialogBase(&visible, func(backdrop, panel ui.Element) {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		backdrop.Background(s.RGBA(0, 0, 0, .45))
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MaxHeight is an attribute now: put s.MaxHeight(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		panel.Width(min(width, w-40)).MaxHeight(h - 40).Padding(20).Gap(16).Radius(12).Label(tr(title))
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		panel.Background(design.FloatingSurface(a.palette, "opaque", false)).Border(1, a.palette.Border)
		a.animateDialogEntry(panel)
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Text(tr(title)).Style(s.Grow(1), s.MinWidth(0), s.FontSize(design.TextSize(design.TextXL)), s.FontWeight(600))
			// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
			iconButton("close", tr("Close dialog")).Disabled(busy).OnClick(func() { *open = false })
		})
		reserve := float32(160)
		if footer != nil {
			reserve += 48
		}
		errorLimit := min(float32(144), h/4)
		if errorText != "" {
			reserve += errorLimit + 16
		}
		// TODO(mygo 1.0): .MaxHeight(max(float32(120), h-reserve)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.ScrollView().Key("dialog-content").Style(s.Width(s.Fill), s.MaxHeight(max(float32(120), h-reserve)), s.Gap(12)).
			Children(draw)
		if errorText != "" {
			a.settingsInlineError(key+"-error", errorText, errorLimit-18)
		}
		if footer != nil {
			footer()
		}
	}).Key(key)

	if !busy && !visible {
		*open = false
	}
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

func (a *App) confirmSettingsRemoval(kind, id, name string) {
	a.settingsRemoval = settingsRemovalState{Open: true, Kind: kind, ID: id, Name: name}
}

func (a *App) settingsRemovalDialog() {
	state := &a.settingsRemoval
	a.settingsDialog("settings-remove-confirm", "Confirm removal", &state.Open, 440, func() {
		ui.Textf(tr("Remove “%s”?"), state.Name).Style(s.Width(s.Fill))
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Cancel")).OnClick(func() {
				state.Open = false
			})
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Remove")).Label(tr("Confirm delete")).OnClick(func() {
				state.Open = false
				switch state.Kind {
				case "virtualRoute":
					a.dispatch(contracts.Command{Kind: "virtualRoute.delete", ID: state.ID})
				case "provider":
					a.dispatch(contracts.Command{Kind: "provider.delete", ID: state.ID})
				case "mcp", "skill", "command":
					if state.Kind == "skill" {
						a.capabilityUI.skillDetailsOpen, a.capabilityUI.skillOpen = false, false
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
	})
}

func (a *App) selectSettingsSection(section string) {
	if section != "Subagents" {
		a.teamTemplatesUI.detailsOpen = false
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
	a.runtimeUI.subagentOpen = false
	a.runtimeUI.key, a.runtimeUI.provider.ID, a.runtimeUI.subagent.ID = "", "", ""
	a.dismissModelFetch()
	a.modelsUI.modelOpen, a.modelsUI.pendingKey, a.modelsUI.pendingCommand = false, "", ""
	a.modelsUI.inlineID, a.modelsUI.inlineError = "", ""
	a.modelsUI.inlineDirty, a.modelsUI.showKey = false, false
	a.modelsUI.revealedKey, a.modelsUI.keyLoading = "", false
	a.modelsUI.keyRequest++
	state := &a.capabilityUI
	state.plugins.closeConfig()
	state.plugins.detailsID, state.plugins.detailsOpen = "", false
	state.plugins.sourcesOpen, state.plugins.sourceOpen = false, false
	state.plugins.source = contracts.PluginMarketplaceInput{}
	state.plugins.sourcePending, state.plugins.sourceError = "", ""
	state.mcpOpen, state.skillOpen, state.commandOpen, state.hookOpen = false, false, false, false
	state.skillDetailsOpen, state.skillImportOpen = false, false
	state.mcpEnv, state.mcpHeaders, state.mcpJSON = "", "", ""
	state.pendingHookSave = nil
	a.settingsRemoval.Open = false
	a.settingsImport = settingsImportState{}
	a.providerImport = providerImportState{}
	a.providerExport = providerExportState{}
	a.routeEditor.open = false
	a.section = section
	if section == "Personalization" {
		a.loadGlobalAgentsDraft()
	}
	if section == "Usage statistics" {
		a.refreshAppUsage()
	}
}

func (a *App) settingsEditorDialog(key, title string, open *bool, busy bool, width float32, errorText string, draw, footer func()) {
	actions := func() { ui.Column().Style(s.Width(s.Fill)).Disabled(busy).Children(footer) }
	a.drawSettingsDialog(key, title, open, width, busy, errorText, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Disabled(busy).Children(draw)
	}, actions)
}
