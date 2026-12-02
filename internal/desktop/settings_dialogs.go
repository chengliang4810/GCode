package desktop

import (
	"fmt"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

type settingsRemovalState struct {
	Open           bool
	Kind, ID, Name string
}

func (a *App) settingsDialog(c *ui.Context, key, title string, open *bool, width float32, draw func()) {
	a.settingsDialogWithFooter(c, key, title, open, width, draw, nil)
}

func (a *App) settingsDialogWithFooter(c *ui.Context, key, title string, open *bool, width float32, draw, footer func(), saving ...bool) {
	w, h := c.Size()
	busy := len(saving) > 0 && saving[0]
	visible := *open
	ui.DialogBase(c.Key(key), &visible, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, .45))
		panel.Width(min(width, w-40)).MaxHeight(h - 40).Padding(20).Gap(16).Radius(12).Label(tr(c, title))
		panel.Background(design.FloatingSurface(a.palette, "opaque", false)).Border(1, a.palette.Border)
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr(c, title)).Grow(1).MinWidth(0).FontSize(design.TextSize(c, design.TextXL)).FontWeight(600)
			iconButton(c.Key("dialog-close"), "close", tr(c, "Close dialog")).Disabled(busy).OnClick(func() { *open = false })
		})
		reserve := float32(160)
		if footer != nil {
			reserve += 48
		}
		ui.Scroll(c.Key("dialog-content")).FillWidth().MaxHeight(max(float32(120), h-reserve)).Gap(12).
			Children(draw)
		if footer != nil {
			footer()
		}
	})
	if !busy && !visible {
		*open = false
	}
}

func (a *App) confirmSettingsRemoval(kind, id, name string) {
	a.settingsRemoval = settingsRemovalState{Open: true, Kind: kind, ID: id, Name: name}
}

func (a *App) settingsRemovalDialog(c *ui.Context) {
	state := &a.settingsRemoval
	a.settingsDialog(c, "settings-remove-confirm", "Confirm removal", &state.Open, 440, func() {
		ui.Text(c, fmt.Sprintf(tr(c, "Remove “%s”?"), state.Name)).FillWidth()
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
			textButton(c.Key("settings-remove-cancel"), tr(c, "Cancel")).OnClick(func() {
				state.Open = false
				if state.Kind == "team-template" {
					a.teamTemplatesUI.pendingDelete = nil
				}
			})
			textButton(c.Key("settings-remove-confirm-action"), tr(c, "Remove")).Label(tr(c, "Confirm delete")).OnClick(func() {
				state.Open = false
				switch state.Kind {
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
						a.startCustomSubagentSave(state.ID, true)
						return
					}
					a.saveSettings()
				case "hook":
					a.state.Settings.Hooks = slices.DeleteFunc(contracts.CloneHookRules(a.state.Settings.Hooks),
						func(rule contracts.HookRule) bool { return rule.ID == state.ID })
					a.saveSettings()
				case "team-template":
					if template := a.teamTemplatesUI.pendingDelete; template != nil {
						clone := contracts.CloneTeamTemplate(*template)
						a.dispatch(contracts.Command{Kind: "team.template.delete", SessionID: a.sessionID, ProjectID: clone.ProjectID, Team: &contracts.TeamCommand{
							SessionID: a.sessionID, ProjectID: clone.ProjectID, Scope: clone.Scope, TemplateID: clone.ID, Template: &clone, Action: "delete",
						}})
					}
				}
			})
		})
	})
}

func (a *App) selectSettingsSection(section string) {
	if a.section == "Personalization" && section != a.section && a.agentsDraft != a.agentsSaved {
		a.saveGlobalAgentsDraft()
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
	a.runtimeUI.subagentOpen = false
	a.runtimeUI.key, a.runtimeUI.provider.ID, a.runtimeUI.subagent.ID = "", "", ""
	a.dismissModelFetch()
	a.modelsUI.modelOpen, a.modelsUI.pendingKey, a.modelsUI.pendingCommand = false, "", ""
	a.modelsUI.inlineID, a.modelsUI.inlineError = "", ""
	a.modelsUI.inlineDirty, a.modelsUI.showKey = false, false
	a.modelsUI.revealedKey, a.modelsUI.keyLoading = "", false
	a.modelsUI.keyRequest++
	state := &a.capabilityUI
	state.plugins.configID, state.plugins.config, state.plugins.removeConfig = "", nil, nil
	state.plugins.detailsID, state.plugins.detailsOpen = "", false
	state.plugins.sourcesOpen, state.plugins.sourceOpen = false, false
	state.plugins.source = contracts.PluginMarketplaceInput{}
	state.plugins.sourcePending, state.plugins.sourceError = "", ""
	state.mcpOpen, state.skillOpen, state.commandOpen, state.hookOpen = false, false, false, false
	state.skillDetailsOpen, state.skillImportOpen = false, false
	state.mcpEnv, state.mcpHeaders, state.mcpJSON = "", "", ""
	state.pendingHookSave, state.pendingSubagentSave = nil, nil
	a.settingsRemoval.Open = false
	a.teamTemplatesUI.pendingDelete = nil
	a.settingsImport = settingsImportState{}
	a.providerImport = providerImportState{}
	a.providerExport = providerExportState{}
	a.section = section
	if section == "Personalization" {
		a.loadGlobalAgentsDraft()
	}
	if section == "Usage statistics" {
		a.refreshAppUsage()
	}
}

func (a *App) settingsEditorDialog(c *ui.Context, key, title string, open *bool, busy bool, width float32, errorText string, draw, footer func()) {
	actions := func() { ui.Column(c).FillWidth().Disabled(busy).Children(footer) }
	a.settingsDialogWithFooter(c, key, title, open, width, func() {
		ui.Column(c).FillWidth().Gap(12).Disabled(busy).Children(draw)
		if errorText != "" {
			ui.Text(c, errorText).FillWidth().Wrap().TextColor(a.palette.Readable(a.palette.Danger))
		}
	}, actions, busy)
}
