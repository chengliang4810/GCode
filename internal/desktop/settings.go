package desktop

import (
	"fmt"
	"runtime"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/i18n"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type settingOption struct{ value, label string }

func (a *App) sections() []string {
	s := []string{"General", "Appearance", "Notifications", "Devices", "Dynamic Island", "Shortcuts"}
	if a.state.Runtime != nil {
		s = append(s, "Model settings", "Virtual routes", "Marketplace", "Memory", "Personalization", "Plugins", "Subagents", "Skills", "Commands", "Hooks", "MCP servers")
	} else {
		s = append(s, "Providers", "Virtual routes", "Memory", "Personalization")
	}
	if a.state.Capabilities.Cloud && a.state.User.SignedIn {
		s = append(s, "Cloud", "Billing")
	}
	s = append(s, "Files")
	if runtime.GOOS == "darwin" && a.state.Capabilities.Appshots {
		s = append(s, "Appshots")
	}
	return append(s, "Usage statistics", "Privacy", "Archived sessions", "About")
}

func settingsIcon(section string) string {
	switch section {
	case "Dynamic Island":
		return "island"
	case "General":
		return "settings"
	case "Appearance":
		return "tuning"
	case "Privacy":
		return "key-minimalistic"
	case "Memory":
		return "floppy-disk"
	case "Personalization":
		return "magic-stick-3"
	case "Notifications":
		return "bell"
	case "Shortcuts":
		return "keyboard"
	case "Providers", "Model settings":
		return "widget"
	case "Virtual routes":
		return "fork"
	case "Subagents":
		return "git-branch"
	case "MCP servers":
		return "server"
	case "Skills":
		return "star"
	case "Plugins":
		return "plug"
	case "Marketplace":
		return "global"
	case "Commands":
		return "command"
	case "Hooks":
		return "action-play"
	case "Devices":
		return "monitor"
	case "Appshots":
		return "cursor-square"
	case "Cloud":
		return "cloud"
	case "Billing":
		return "wallet"
	case "Usage statistics":
		return "metrics-gauge"
	case "Files":
		return "folder"
	case "Archived sessions":
		return "archive-minimalistic"
	case "About":
		return "info-circle"
	}
	return "settings"
}

func (a *App) settingsNavigation(c *ui.Context) {
	ui.Column(c).Grow(1).Padding(8, 8).Gap(4).Children(func() {
		controlNavButton(c.Key("back-to-conversations"), tr(c, "Back to conversations"), false).FillWidth().Children(func() {
			icon(c, "alt-arrow-left", 16)
			ui.Text(c, tr(c, "Back")).FontSize(design.TextSize(c, design.TextBase))
		}).OnClick(func() {
			a.clearShortcutRecording()
			route := "chat"
			if a.sessionID != "" {
				route += "/" + a.sessionID
			}
			a.navigate(route)
		})
		ui.Scroll(c.Key("settings-navigation")).Label(tr(c, "Settings navigation")).Grow(1).Gap(3).Children(func() {
			for _, name := range a.sections() {
				section := name
				if name == "Providers" || name == "Memory" || name == "Files" {
					ui.Spacer(c).Height(12)
				}
				active := a.section == section
				b := controlNavButtonNatural(c.Key("settings-nav-"+section), tr(c, section), active).FillWidth()
				if active {
					b.Current(ui.CurrentPage)
				}
				b.Children(func() {
					icon(c, settingsIcon(section), 18)
					ui.Text(c, tr(c, section)).MinWidth(0).Shrink(1).
						FontSize(design.TextSize(c, design.TextBase)).FontWeight(500)
				})
				b.OnClick(func() { a.clearShortcutRecording(); a.selectSettingsSection(section) })
			}
		})
	})
}

func (a *App) settingsView(c *ui.Context) {
	if a.section != "Shortcuts" && a.section != "Appshots" {
		a.clearShortcutRecording()
	}
	valid := false
	for _, section := range a.sections() {
		if strings.EqualFold(a.section, section) {
			a.section = section
			valid = true
			break
		}
	}
	if !valid {
		a.section = "General"
	}
	settingsPageViewport(c.Key("settings-page-" + a.section)).Children(func() {
		settingsPageContent(c).Children(func() {
			if a.section == "Marketplace" {
				ui.Row(c).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
					settingsPageHeading(c, a.section)
					ui.Spacer(c).Grow(1)
					a.pluginMarketplaceActions(c)
				})
			} else {
				settingsPageHeading(c, a.section)
			}
			if (a.section == "Providers" || a.section == "Devices" || a.section == "Cloud" || a.section == "Billing") && a.integrationUI.Error != "" {
				designsystem.RowButton(c).FillWidth().Label(tr(c, "Dismiss settings error")).OnClick(func() { a.integrationUI.Error = "" }).Children(func() {
					ui.Text(c, a.integrationUI.Error).FontSize(design.TextSize(c, design.TextBase)).TextColor(a.palette.Readable(a.palette.Danger))
				})
			}
			switch a.section {
			case "Dynamic Island":
				a.islandSettings(c)
			case "General":
				a.generalSettings(c)
				a.dataDirectorySettings(c)
			case "Appearance":
				a.appearanceSettings(c)
			case "Privacy":
				a.privacySettings(c)
			case "Memory":
				a.memorySettings(c)
			case "Personalization":
				a.personalizationSettings(c)
			case "Notifications":
				a.notificationSettings(c)
			case "Shortcuts":
				a.shortcutSettings(c)
			case "Providers", "Model settings":
				a.providerSettings(c)
			case "Virtual routes":
				a.virtualRouteSettings(c)
			case "Subagents":
				a.subagentSettings(c)
				a.teamSettings(c)
			case "MCP servers":
				a.mcpSettings(c)
			case "Skills":
				a.skillSettings(c)
			case "Commands":
				a.commandSettings(c)
			case "Hooks":
				a.hookSettings(c)
			case "Plugins":
				a.pluginSettings(c)
			case "Marketplace":
				a.pluginMarketplaceSettings(c)
			case "Devices":
				a.deviceSettings(c)
			case "Cloud":
				a.cloudSettings(c)
			case "Billing":
				a.billingSettings(c)
			case "Usage statistics":
				a.appUsageSettings(c)
			case "Files":
				a.fileSettings(c)
			case "Appshots":
				a.appshotSettings(c)
			case "Archived sessions":
				a.archivedSettings(c)
			case "About":
				a.aboutSettings(c)
			}
		})
	})
	a.pluginCatalogDialog(c)
	a.pluginSourcesDialog(c)
	a.integrationDialogs(c)
	a.settingsImportDialog(c)
	a.settingsRemovalDialog(c)
}

func (a *App) settingsToggle(c *ui.Context, label string, value *bool, after ...func()) {
	a.controlSwitch(c.Key(label), value, tr(c, "Toggle ")+tr(c, label), false, func(bool) {
		for _, update := range after {
			update()
		}
		a.saveSettings()
	})
}

func (a *App) settingsChoice(c *ui.Context, label string, value *string, options []settingOption, after func()) {
	selected := *value
	display := selected
	for _, option := range options {
		if option.value == selected {
			display = option.label
			break
		}
	}
	sel := designsystem.Select(c.Key(label), value)
	shown := a.settingOptionText(c, label, selected, display)
	searchable := label == "Interface font" || label == "Terminal font" || label == "Code & diff font"
	filter := ui.Local(sel.Trigger, "font-filter", func() string { return "" })
	if !sel.Open() {
		*filter = ""
	}
	sel.Trigger.Label(tr(c, "Choose ") + tr(c, label)).Value(shown).MinWidth(124).OnChange(func() {
		if after != nil {
			after()
		}
		a.saveSettings()
	}).Children(func() {
		ui.Text(c, shown).Grow(1).SingleLine()
		icon(c, "alt-arrow-down", 13)
	})
	if searchable {
		sel.Trigger.Width(220)
	}
	sel.Popup(func(panel ui.Element) {
		designsystem.SelectPopup(c, panel).MinWidth(200).Children(func() {
			if searchable {
				panel.Width(220)
				designsystem.TextInput(c.Key("font-search"), filter).Label(tr(c, "Search fonts")).Placeholder(tr(c, "Search fonts")).FillWidth().AutoFocus().Margin(3, 3, 6, 3)
			}
			ui.Scroll(c.Key("options-scroll")).MaxHeight(280).Children(func() {
				ui.Column(c).Gap(2).Children(func() {
					matches := 0
					for _, option := range options {
						if searchable && !strings.Contains(strings.ToLower(option.label), strings.ToLower(strings.TrimSpace(*filter))) {
							continue
						}
						matches++
						item := designsystem.SelectItem(c, sel.Item(option.value)).Label(a.settingOptionText(c, label, option.value, option.label))
						if searchable {
							item.Label(tr(c, "Select ") + tr(c, label) + " " + a.settingOptionText(c, label, option.value, option.label))
						}
						item.Children(func() {
							ui.Text(c, a.settingOptionText(c, label, option.value, option.label)).Grow(1).SingleLine()
							if option.value == selected {
								icon(c, "check", 13)
							}
						})
					}
					if matches == 0 {
						ui.Text(c, tr(c, "No matching fonts")).FontSize(design.TextSize(c, design.TextBase)).TextColor(a.palette.Muted).Padding(6, 8)
					}
				})
			})
		})
	})
}

// settingsEffortTheme chooses the device-local reasoning-slider preset. The
// trigger and every row carry the preset's three-stop swatch.
func (a *App) settingsEffortTheme(c *ui.Context) {
	value := &a.state.Settings.Appearance.EffortTheme
	current := contracts.NormalizeEffortTheme(*value)
	shown := tr(c, design.EffortThemeLabel(current))
	sel := designsystem.Select(c.Key("Reasoning theme"), value)
	sel.Trigger.Label(tr(c, "Choose ") + tr(c, "Reasoning theme")).Value(shown).MinWidth(148).OnChange(a.saveSettings).Children(func() {
		controlEffortSwatch(c, design.EffortPaletteFor(current, a.palette))
		ui.Text(c, shown).Grow(1).SingleLine()
		icon(c, "alt-arrow-down", 13)
	})
	sel.Popup(func(panel ui.Element) {
		designsystem.SelectPopup(c, panel).MinWidth(200).Children(func() {
			ui.Scroll(c.Key("effort-theme-options")).MaxHeight(280).Children(func() {
				ui.Column(c).Gap(2).Children(func() {
					for _, theme := range contracts.EffortThemeValues() {
						theme := theme
						label := tr(c, design.EffortThemeLabel(theme))
						item := designsystem.SelectItem(c, sel.Item(theme)).Label(tr(c, "Select ") + tr(c, "Reasoning theme") + " " + label)
						item.Children(func() {
							controlEffortSwatch(c, design.EffortPaletteFor(theme, a.palette))
							ui.Text(c, label).Grow(1).SingleLine()
							if theme == current {
								icon(c, "check", 13)
							}
						})
					}
				})
			})
		})
	})
}

// settingsActivityIndicator chooses the indicator in front of a running tool
// group from the loading plugin. The
// trigger and every row show the indicator itself, moving as it does there.
func (a *App) settingsActivityIndicator(c *ui.Context) {
	const label = "Loading indicator"
	value := &a.state.Settings.Appearance.ActivityIndicator
	current := activitySpinner(*value).Name
	shown := a.settingOptionText(c, label, current, current)
	sel := designsystem.Select(c.Key(label), value)
	sel.Trigger.Label(tr(c, "Choose ") + tr(c, label)).Value(shown).MinWidth(148).OnChange(a.saveSettings).Children(func() {
		a.controlIndicatorPreview(c, current)
		ui.Text(c, shown).Grow(1).SingleLine()
		icon(c, "alt-arrow-down", 13)
	})
	sel.Popup(func(panel ui.Element) {
		designsystem.SelectPopup(c, panel).MinWidth(200).Children(func() {
			ui.Scroll(c.Key("loading-indicator-options")).MaxHeight(280).Children(func() {
				ui.Column(c).Gap(2).Children(func() {
					for _, option := range activityIndicatorOptions() {
						text := a.settingOptionText(c, label, option.value, option.label)
						item := designsystem.SelectItem(c, sel.Item(option.value)).Label(tr(c, "Select ") + tr(c, label) + " " + text)
						item.Children(func() {
							a.controlIndicatorPreview(c, option.value)
							ui.Text(c, text).Grow(1).SingleLine()
							if option.value == current {
								icon(c, "check", 13)
							}
						})
					}
				})
			})
		})
	})
}

func stringOptions(values ...string) []settingOption {
	out := make([]settingOption, len(values))
	for i, v := range values {
		out[i] = settingOption{v, v}
	}
	return out
}

func (a *App) settingsRow(c *ui.Context, title, description string, control func(), leading ...func()) ui.Element {
	return a.settingsRowWithText(c, title, tr(c, title), tr(c, description), control, leading...)
}

func (a *App) settingsDataRow(c *ui.Context, title, description string, control func(), leading ...func()) ui.Element {
	return a.settingsRowWithText(c, title, title, description, control, leading...)
}

func (a *App) settingsRowWithText(c *ui.Context, key, title, description string, control func(), leading ...func()) ui.Element {
	row := ui.Row(c.Key("setting-row-"+key)).FillWidth().MinHeight(60).AlignItems(ui.Center).Gap(16).Padding(12, 16)
	row.Children(func() {
		for _, draw := range leading {
			draw()
		}
		ui.Column(c).Grow(1).Gap(3).Children(func() {
			ui.Text(c, title).FontSize(design.TextSize(c, design.TextBase)).FontWeight(500).LineHeight(1.5)
			if description != "" {
				ui.Text(c, description).FontSize(design.TextSize(c, design.TextBase)).TextColor(c.Theme().TextMuted)
			}
		})
		control()
	})
	return row
}

func (a *App) shortcutRecording() bool {
	for key, active := range a.expanded {
		if active && strings.HasPrefix(key, "shortcut:") {
			return true
		}
	}
	return false
}

func (a *App) clearShortcutRecording() {
	for key := range a.expanded {
		if strings.HasPrefix(key, "shortcut:") {
			delete(a.expanded, key)
		}
	}
}

func (a *App) registerSettingsShortcuts(c *ui.Context) {
	if a.shortcutRecording() {
		return
	}
	findOpen := a.route == "chat" && a.expanded["conversation-find"]
	if findOpen {
		c.OnShortcut(0, ui.KeyEscape, func() {
			if !a.cancelPaneDrag(c) {
				a.closeConversationFind()
			}
		})
	}
	for _, binding := range a.state.Settings.Shortcuts {
		mods, key, ok := parseSettingsShortcut(binding.Keys)
		if !ok {
			continue
		}
		var action func()
		switch binding.ID {
		case "newSession":
			action = a.newConversation
		case "commandPalette":
			action = a.toggleCommandPalette
		case "settings":
			action = func() { a.navigate("settings") }
		case "toggleSidebar":
			action = func() { a.togglePanel(0) }
		case "files":
			action = func() { a.togglePanel(2) }
		case "terminal":
			action = a.toggleTerminal
		case "find":
			action = func() { a.openConversationFind(c) }
		case "stop":
			if key == ui.KeyEscape && (!a.state.Settings.General.StopWithEscape || findOpen && mods == 0) {
				continue
			}
			if key == ui.KeyEscape {
				focused := a.composer.Focused(c)
				for _, side := range a.sideComposers {
					focused = focused || side.Input.Focused(c)
				}
				if focused {
					continue
				}
			}
			action = a.stopRun
		}
		if action != nil {
			c.OnShortcut(mods, key, action)
		}
	}
}

func parseSettingsShortcut(value string) (ui.Modifiers, ui.Key, bool) {
	parts := strings.Split(value, "+")
	if len(parts) == 0 {
		return 0, ui.KeyUnknown, false
	}
	var mods ui.Modifiers
	for _, part := range parts[:len(parts)-1] {
		switch strings.ToLower(strings.TrimSpace(part)) {
		case "mod", "cmd", "command", "⌘":
			mods |= ui.Cmd
		case "ctrl", "control":
			mods |= ui.Ctrl
		case "alt", "option", "⌥":
			mods |= ui.Alt
		case "shift", "⇧":
			mods |= ui.Shift
		case "super", "meta":
			mods |= ui.Super
		default:
			return 0, ui.KeyUnknown, false
		}
	}
	name := strings.ToUpper(strings.TrimSpace(parts[len(parts)-1]))
	var key ui.Key
	if len(name) == 1 && name[0] >= 'A' && name[0] <= 'Z' {
		key = ui.KeyA + ui.Key(name[0]-'A')
	} else if len(name) == 1 && name[0] >= '0' && name[0] <= '9' {
		key = ui.Key0 + ui.Key(name[0]-'0')
	} else {
		key = map[string]ui.Key{"ENTER": ui.KeyEnter, "RETURN": ui.KeyEnter, "ESC": ui.KeyEscape, "ESCAPE": ui.KeyEscape, "SPACE": ui.KeySpace, "TAB": ui.KeyTab, "DELETE": ui.KeyDelete, "BACKSPACE": ui.KeyBackspace, "HOME": ui.KeyHome, "END": ui.KeyEnd, "PAGEUP": ui.KeyPageUp, "PAGEDOWN": ui.KeyPageDown, "LEFT": ui.KeyLeft, "RIGHT": ui.KeyRight, "UP": ui.KeyUp, "DOWN": ui.KeyDown, ",": ui.KeyComma, ".": ui.KeyPeriod, "/": ui.KeySlash, "`": ui.KeyBackquote, "-": ui.KeyMinus, "=": ui.KeyEqual, "F1": ui.KeyF1, "F2": ui.KeyF2, "F3": ui.KeyF3, "F4": ui.KeyF4, "F5": ui.KeyF5, "F6": ui.KeyF6, "F7": ui.KeyF7, "F8": ui.KeyF8, "F9": ui.KeyF9, "F10": ui.KeyF10, "F11": ui.KeyF11, "F12": ui.KeyF12}[name]
	}
	return mods, key, key != ui.KeyUnknown
}

func shortcutKeyName(key ui.Key) string {
	if key >= ui.KeyA && key <= ui.KeyZ {
		return string(rune('A' + key - ui.KeyA))
	}
	if key >= ui.Key0 && key <= ui.Key9 {
		return string(rune('0' + key - ui.Key0))
	}
	if key >= ui.KeyF1 && key <= ui.KeyF12 {
		return fmt.Sprintf("F%d", key-ui.KeyF1+1)
	}
	return map[ui.Key]string{ui.KeyEnter: "Enter", ui.KeySpace: "Space", ui.KeyTab: "Tab", ui.KeyDelete: "Delete", ui.KeyHome: "Home", ui.KeyEnd: "End", ui.KeyPageUp: "PageUp", ui.KeyPageDown: "PageDown", ui.KeyLeft: "Left", ui.KeyRight: "Right", ui.KeyUp: "Up", ui.KeyDown: "Down", ui.KeyComma: ",", ui.KeyPeriod: ".", ui.KeySlash: "/", ui.KeyBackquote: "`", ui.KeyMinus: "-", ui.KeyEqual: "="}[key]
}

func recordedShortcut(event ui.InputEvent) string {
	key := event.Key
	if event.PhysicalKey != ui.KeyUnknown {
		key = event.PhysicalKey
	}
	name := shortcutKeyName(key)
	if name == "" {
		return ""
	}
	var parts []string
	if event.Mods&ui.Cmd != 0 {
		parts = append(parts, "Mod")
	}
	if runtime.GOOS == "darwin" && event.Mods&ui.Ctrl != 0 {
		parts = append(parts, "Ctrl")
	}
	if runtime.GOOS != "darwin" && event.Mods&ui.Super != 0 {
		parts = append(parts, "Super")
	}
	if event.Mods&ui.Alt != 0 {
		parts = append(parts, "Alt")
	}
	if event.Mods&ui.Shift != 0 {
		parts = append(parts, "Shift")
	}
	return strings.Join(append(parts, name), "+")
}

func (a *App) generalSettings(c *ui.Context) {
	g := &a.state.Settings.General
	a.settingsCard(c, func() {
		a.settingsRow(c, "Language", "", func() {
			a.settingsChoice(c, "Language", &g.Language, []settingOption{{"zh-CN", "简体中文"}, {"en", "English"}}, nil)
		})
		if a.runtimeUI.connection.ActiveURL == "" {
			line(c)
			a.settingsRow(c, "Auto-archive inactive chats", "", func() {
				a.settingsChoice(c, "Auto-archive inactive chats", &g.AutoArchiveAfter, []settingOption{
					{"", "Never"}, {"3d", "3 days"}, {"7d", "7 days"}, {"14d", "14 days"}, {"30d", "30 days"},
				}, nil)
			})
		}
	})
	a.settingsCard(c, func() {
		a.settingsRow(c, "Worktree branch prefix", "Used for new worktree branches. Leave blank to use feat.", func() {
			a.worktreeBranchPrefixSetting(c)
		})
	})
	a.settingsCard(c, func() {
		a.settingsRow(c, "Workflows", "On demand makes workflow tools available when you use /workflow. Always on makes them available in every conversation.", func() {
			a.settingsChoice(c, "Workflows", &a.state.Settings.WorkflowMode, []settingOption{
				{contracts.WorkflowModeOnDemand, "On demand"},
				{contracts.WorkflowModeAlwaysOn, "Always on"},
				{contracts.WorkflowModeDisabled, "Off"},
			}, nil)
		})
		line(c)
		a.settingsRow(c, "Subagent concurrency limit", "Maximum simultaneous conversation subagents across this host.", func() {
			a.settingsPositiveInteger(c, "subagent-concurrency", "Subagent concurrency limit", g.SubagentConcurrencyLimit(), func(value int) {
				g.SubagentConcurrency = value
				a.saveSettings()
			})
		})
	})
	a.settingsCard(c, func() {
		a.settingsRow(c, "Send messages with", "", func() {
			modifier := "Ctrl + Enter"
			if runtime.GOOS == "darwin" {
				modifier = "Cmd + Enter"
			}
			a.settingsChoice(c, "Send messages with", &g.SendBehavior, []settingOption{{"enter", "Enter"}, {"modEnter", modifier}}, nil)
		})
		line(c)
		a.settingsRow(c, "While a response is running", activeTurnSendDescription(g.ActiveTurnSendBehavior), func() {
			a.settingsChoice(c, "While a response is running", &g.ActiveTurnSendBehavior,
				[]settingOption{{"steer", "Steer the running response"}, {"queue", "Queue for the next turn"}}, nil)
		})
		line(c)
		a.settingsRow(c, "Compact mode", "Collapse thinking and tools.", func() { a.settingsToggle(c, "Compact mode", &g.CompactMode) })
		line(c)
		a.settingsRow(c, "Auto-expand tool groups", "Expand the current tool group during a response unless Compact mode is on. Keep manually opened groups open when the response ends.", func() {
			a.settingsToggle(c, "Auto-expand tool groups", &g.AutoExpandToolGroups)
		})
		line(c)
		a.settingsRow(c, "Hierarchical context compression", "Keep recoverable summaries of earlier work. Off by default; changes apply to the next run.", func() {
			a.settingsToggle(c, "Hierarchical context compression", &g.HierarchicalContext)
		})
		line(c)
		a.settingsRow(c, "Stop agent with Escape", "When no dialog or menu is open.", func() { a.settingsToggle(c, "Stop agent with Escape", &g.StopWithEscape) })
		line(c)
		a.settingsRow(c, "Call trajectory", "Record model calls for troubleshooting. May include sensitive content. Off by default.", func() {
			a.settingsToggle(c, "Call trajectory", &g.CallTrajectoryEnabled, a.syncCallTrajectorySetting)
		})
		line(c)
		a.settingsRow(c, "Record raw model requests and responses", "Saves sensitive content in the model-wire directory. Applies to new requests.", func() {
			a.settingsToggle(c, "Record raw model requests and responses", &g.RecordModelWire)
		})
	})
	a.settingsCard(c, func() {
		description := "Uses an additional model request for each new conversation."
		if g.ThreadNamingModel == "first-message" {
			description = "Use the first message without an additional model request."
		}
		a.settingsRow(c, "Thread naming", description, func() {
			if g.ThreadNamingModel != "current-model" {
				textButton(c, tr(c, "Reset")).Label(tr(c, "Reset thread naming")).OnClick(func() { g.ThreadNamingModel = "current-model"; a.saveSettings() })
			}
			a.renderSettingsModelPicker(c, g.ThreadNamingModel, 200, settingsModelPicker{
				label: tr(c, "Thread naming model"), providers: a.state.Providers, models: a.state.Models,
				choices:  []settingOption{{"current-model", "Current conversation model"}, {"first-message", "First message"}},
				selectID: func(id string) { g.ThreadNamingModel = id; a.saveSettings() },
			})
		})
	})
	a.predictionSettings(c)
	a.settingsCard(c, func() {
		a.settingsRow(c, "Optimize prompt", "", func() {
			textButton(c.Key("prompt-optimizer-settings"), tr(c, "Configure")).OnClick(a.showOptimizerSettings)
		})
	})
}

func (a *App) appearanceSettings(c *ui.Context) {
	p := &a.state.Settings.Appearance
	sectionTitle(c, tr(c, "Color scheme"))
	ui.RadioGroup(c.Key("color-scheme"), func() {
		for _, choice := range []struct{ value, label, icon string }{{"system", "System", "monitor"}, {"light", "Light", "sun"}, {"dark", "Dark", "moon"}} {
			choice := choice
			selected := strings.EqualFold(p.Mode, choice.value)
			border := a.palette.Border
			labelColor := a.palette.Muted
			if selected {
				border = a.palette.Accent
				labelColor = a.palette.Accent
			}
			controlPreviewButton(c.Key("appearance-mode-"+choice.value), tr(c, "Appearance ")+tr(c, choice.label)).
				Role(ui.RoleRadio).Checked(selected).Grow(1).MinWidth(0).OnClick(func() {
				p.Mode = choice.value
				p.ThemeID = ""
				a.saveSettings()
			}).Children(func() {
				ui.Column(c).FillWidth().Gap(8).Children(func() {
					// The miniature sits inside controlPreviewButton, which rounds
					// its own corner with TileRadius and pads nothing, so the
					// preview shares that radius instead of a page-local 6.
					preview := ui.Box(c).FillWidth().Height(148).Radius(design.Controls().TileRadius).Border(1, border).Clip()
					light := design.ApplyAccent(design.Palette(p.LightThemeID, false), p.Accent)
					dark := design.ApplyAccent(design.Palette(p.DarkThemeID, true), p.Accent)
					preview.Draw(func(painter *ui.Painter, r ui.Rect) {
						switch choice.value {
						case "light":
							drawAppearanceMiniature(painter, r, light)
						case "dark":
							drawAppearanceMiniature(painter, r, dark)
						default:
							half := r
							half.W /= 2
							drawAppearanceMiniature(painter, half, light)
							half.X += half.W
							drawAppearanceMiniature(painter, half, dark)
						}
					})
					ui.Row(c).AlignSelf(ui.Center).Gap(6).TextColor(labelColor).Children(func() {
						icon(c, choice.icon, 16)
						ui.Text(c, tr(c, choice.label)).FontSize(design.TextSize(c, design.TextBase))
					})
				})
			})
		}
	}).Row().FillWidth().Gap(16).Label(tr(c, "Color scheme"))
	a.settingsCard(c, func() {
		for index, isDark := range []bool{false, true} {
			dark := isDark
			title := "Light theme"
			value := &p.LightThemeID
			if dark {
				title = "Dark theme"
				value = &p.DarkThemeID
			}
			if index > 0 {
				line(c)
			}
			a.settingsRow(c, title, "", func() {
				var options []settingOption
				for _, theme := range design.Themes() {
					if (theme.Appearance == "dark") == dark {
						options = append(options, settingOption{theme.ID, theme.Name})
					}
				}
				a.settingsChoice(c, title, value, options, func() { p.ThemeID = "" })
			})
		}
		line(c)
		a.settingsRow(c, "Reasoning theme", "", func() { a.settingsEffortTheme(c) })
		line(c)
		choices := []settingOption{
			{"theme", "Theme default"}, {"gcode", "GCode"}, {"orange", "Orange"}, {"amber", "Amber"},
			{"green", "Green"}, {"cyan", "Cyan"}, {"blue", "Blue"}, {"pink", "Pink"},
		}
		current := choices[0]
		for _, choice := range choices {
			if choice.value == p.Accent {
				current = choice
				break
			}
		}
		a.settingsRow(c, "Accent color", current.label, func() {
			ui.RadioGroup(c.Key("accent-colors"), func() {
				for _, choice := range choices {
					selected := choice.value == current.value
					tokens := design.ApplyAccent(a.palette, choice.value)
					controlAccentSwatch(c.Key("accent-"+choice.value), tr(c, choice.label), tokens, selected, choice.value == "theme").
						Role(ui.RoleRadio).Checked(selected).OnClick(func() { p.Accent = choice.value; a.saveSettings() })
				}
			}).Row().Gap(8).Label(tr(c, "Accent color"))
		})
	})
	sectionTitle(c, tr(c, "Material and background"))
	a.settingsCard(c, func() {
		a.settingsRow(c, "Glass", "", func() {
			a.settingsChoice(c, "Glass", &p.Surface, []settingOption{{"theme", "Theme default"}, {"Frosted", "Frosted"}, {"Opaque", "Opaque"}}, nil)
		})
		line(c)
		description := tr(c, "Use wallpaper colors for accents, highlights, and subtle surface tints.")
		if p.WallpaperColors && a.wallpaper.err != "" {
			description = a.wallpaper.err
		}
		a.settingsRow(c, "Match wallpaper colors", description, func() { a.settingsToggle(c, "Match wallpaper colors", &p.WallpaperColors) })
		line(c)
		a.backgroundSettings(c)
	})
	sectionTitle(c, tr(c, "Motion"))
	a.settingsCard(c, func() {
		description := "Following the system, which currently allows motion."
		switch p.MotionPreference {
		case "on":
			description = "Animations skip straight to their final state."
		case "off":
			description = "Animations play even if the system asks for less motion."
		}
		a.settingsRow(c, "Reduce motion", description, func() {
			a.settingsChoice(c, "Reduce motion", &p.MotionPreference, []settingOption{{"system", "System"}, {"on", "On"}, {"off", "Off"}}, func() { p.ReduceMotion = p.MotionPreference == "on" })
		})
		line(c)
		a.settingsRow(c, "Pause animations in background", "Hold animations still while GCode isn't the focused window.", func() { a.settingsToggle(c, "Pause animations in background", &p.PauseInBackground) })
		line(c)
		a.settingsRow(c, "Loading indicator", "The animation shown in front of a running tool group.", func() { a.settingsActivityIndicator(c) })
	})
	a.themeLibrary(c)
	sectionTitle(c, tr(c, "Fonts and layout"))
	a.settingsCard(c, func() {
		a.settingsRow(c, "Interface font", "Menus and conversations", func() {
			a.settingsChoice(c, "Interface font", &p.Font, settingsFontOptions(false), nil)
			a.settingsSizeChoice(c, "Interface font size", &p.FontSize, []float64{12, 13, 14, 15, 16, 18, 20})
		})
		line(c)
		a.settingsRow(c, "Terminal font", "Terminal output is monospace only", func() {
			a.settingsChoice(c, "Terminal font", &p.TerminalFont, settingsFontOptions(true), nil)
			a.settingsSizeChoice(c, "Terminal font size", &p.TerminalFontSize, fontSizeValues())
		})
		line(c)
		a.settingsRow(c, "Code & diff font", "Code, diffs, and files", func() {
			a.settingsChoice(c, "Code & diff font", &p.CodeFont, settingsFontOptions(false), nil)
			a.settingsSizeChoice(c, "Code font size", &p.CodeFontSize, fontSizeValues())
		})
		line(c)
		a.settingsRow(c, "Conversation width", "Maximum width for messages and the composer.", func() {
			designsystem.StepSlider(c.Key("conversation-width"), &p.TranscriptWidth, 560, 1200, 16).Width(150).Label(tr(c, "Conversation width")).OnChange(a.saveSettings)
			textButton(c, tr(c, "Reset")).OnClick(func() { p.TranscriptWidth = 736; a.saveSettings() })
		})
		line(c)
		a.settingsRow(c, "Render math", "Typeset LaTeX in messages. Off shows the source as code.", func() { a.settingsToggle(c, "Render math", &p.RenderMath) })
		line(c)
		a.settingsRow(c, "Math font", mathFontDescription(p.MathFont), func() {
			a.settingsChoice(c, "Math font", &p.MathFont, stringOptions("Fira Math", "STIX Two", "Computer Modern", "Libertinus", "Palatino", "Euler"), nil)
		})
		line(c)
		a.settingsRow(c, "Math size", "Relative to the text around it.", func() { a.settingsSizeChoice(c, "Math size", &p.MathScale, []float64{90, 100, 110, 120, 135, 150}) })
	})
}

func mathFontDescription(font string) string {
	switch font {
	case "STIX Two":
		return "A Times-like serif face with the TeX look."
	case "Computer Modern":
		return "A serif face with the classic LaTeX look."
	case "Libertinus":
		return "A warm serif book face."
	case "Palatino":
		return "A Palatino serif face, from TeX Gyre Pagella."
	case "Euler":
		return "Zapf's upright, hand-drawn math."
	default:
		return "A sans face that sits beside the interface font."
	}
}

func drawAppearanceMiniature(p *ui.Painter, r ui.Rect, t design.Tokens) {
	p.Fill(r, t.Shell, 6)
	for i, fraction := range []float32{.7, 1, .85, 1} {
		tone := t.Text.Alpha(.22)
		if i == 0 {
			tone = t.Text.Alpha(.34)
		}
		p.Fill(ui.Rect{X: r.X + 8, Y: r.Y + 14 + float32(i)*12, W: 28 * fraction, H: 5}, tone, 3)
	}
	content := ui.Rect{X: r.X + 44, Y: r.Y + 8, W: max(0, r.W-52), H: r.H - 16}
	p.Fill(content, t.Background, 6)
	p.Stroke(content, t.Border, 6, 1)
	for i, fraction := range []float32{.62, .88, .76, .52} {
		tone := t.Text.Alpha(.22)
		if i == 0 {
			tone = t.Text.Alpha(.34)
		}
		p.Fill(ui.Rect{X: content.X + 10, Y: content.Y + 10 + float32(i)*12, W: max(0, content.W-20) * fraction, H: 5}, tone, 3)
	}
}

func settingsFontOptions(mono bool) []settingOption {
	var options []settingOption
	if !mono {
		options = append(options, settingOption{"system", "System UI"})
	}
	for _, family := range ui.FontFamilies() {
		if !mono || family.Monospaced {
			options = append(options, settingOption{family.Name, family.Name})
		}
	}
	return options
}

func fontSizeValues() []float64 {
	var values []float64
	for size := float64(8); size <= 32; size += .5 {
		values = append(values, size)
	}
	return values
}
func (a *App) settingsSizeChoice(c *ui.Context, label string, value *float64, values []float64) {
	selected := *value
	unit := " px"
	if label == "Math size" {
		unit = "%"
	}
	format := func(size float64) string { return fmt.Sprintf(tr(c, "%g%s"), size, unit) }
	shown := format(selected)
	sel := designsystem.Select(c.Key(label), value)
	sel.Trigger.Label(tr(c, "Choose ") + tr(c, label)).Value(shown).OnChange(a.saveSettings).Children(func() {
		ui.Text(c, shown)
		icon(c, "alt-arrow-down", 13)
	})
	sel.Popup(func(panel ui.Element) {
		designsystem.SelectPopup(c, panel).Children(func() {
			ui.Scroll(c).MaxHeight(280).Children(func() {
				for _, size := range values {
					designsystem.SelectItem(c, sel.Item(size)).Children(func() { ui.Text(c, format(size)) })
				}
			})
		})
	})
}

type themeDialogState struct {
	Open       bool
	Path, Mode string
}

func (a *App) themeLibrary(c *ui.Context) {
	owner := ui.Column(c.Key("theme-library")).FillWidth().Radius(10).Background(a.palette.Card)
	state := ui.Local(owner, "import", func() themeDialogState { return themeDialogState{Mode: "imported"} })
	owner.Children(func() {
		a.settingsRow(c, "Theme library", "", func() {
			textButton(c, tr(c, "Add theme")).OnClick(func() { state.Open = true; state.Path = ""; state.Mode = "imported" })
		})
		for _, kind := range []string{"imported", "linked", "editable"} {
			var entries []contracts.ThemeLibraryEntry
			for _, entry := range a.state.ThemeLibrary {
				if entry.SourceKind == kind {
					entries = append(entries, entry)
				}
			}
			if len(entries) == 0 {
				continue
			}
			line(c)
			label := "Imported"
			if kind != "imported" {
				label = "Linked"
			}
			ui.Text(c, tr(c, label)).FontSize(design.TextSize(c, design.TextBase)).TextColor(a.palette.Muted).Margin(12, 16, 4, 16)
			for _, entry := range entries {
				entry := entry
				ui.Row(c.Key("theme-entry-"+entry.ID)).Padding(10, 16).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						ui.Text(c, entry.Name).FontSize(design.TextSize(c, design.TextBase)).FontWeight(600).SingleLine()
						ui.Text(c, entry.Path).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).SingleLine()
						if entry.Warning != "" {
							ui.Text(c, entry.Warning).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Readable(a.palette.Warning))
						}
					})
					if kind != "imported" {
						textButton(c, tr(c, "Reload")).Label(tr(c, "Reload theme ") + entry.ID).OnClick(func() { a.dispatch(contracts.Command{Kind: "theme.reload", ID: entry.ID}) })
					}
					textButton(c, tr(c, "Duplicate as editable")).Label(tr(c, "Duplicate theme ") + entry.ID).OnClick(func() { a.dispatch(contracts.Command{Kind: "theme.duplicate", ID: entry.ID}) })
					textButton(c, tr(c, "Remove")).Label(tr(c, "Remove theme ") + entry.ID).OnClick(func() { a.dispatch(contracts.Command{Kind: "theme.remove", ID: entry.ID}) })
				})
			}
		}
	})
	ui.DialogBase(c.Key("add-theme-dialog"), &state.Open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.Hex("#000000").Alpha(.55))
		panel.Width(640).MaxWidth(760).Padding(20).Radius(12).Gap(16)
		a.floatingSurface(c, panel, 12)
		ui.Row(c).Gap(16).AlignItems(ui.Start).Children(func() {
			ui.Column(c).Grow(1).Gap(4).Children(func() {
				ui.Text(c, tr(c, "Add a theme")).FontSize(design.TextSize(c, design.TextTitle)).FontWeight(600)
				ui.Text(c, tr(c, "Import a local theme into your library or keep it linked to its source.")).FontSize(design.TextSize(c, design.TextBase)).TextColor(a.palette.Muted)
			})
			iconButton(c, "close", tr(c, "Close theme import")).OnClick(func() { state.Open = false })
		})
		ui.Row(c).Gap(10).Children(func() {
			for _, mode := range []struct{ id, title, description string }{{"imported", "Import a copy", "Keep a self-contained snapshot."}, {"linked", "Link to file", "Reload changes from the file on disk."}} {
				mode := mode
				b := controlTileButton(c.Key(mode.id), state.Mode == mode.id).Grow(1).Label(tr(c, mode.title))
				b.Children(func() {
					ui.Column(c).Gap(4).Children(func() {
						ui.Text(c, tr(c, mode.title)).FontWeight(600)
						ui.Text(c, tr(c, mode.description)).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted)
					})
				})
				b.OnClick(func() { state.Mode = mode.id })
			}
		})
		ui.Row(c).Gap(8).Children(func() {
			designsystem.TextInput(c.Key("theme-source-path"), &state.Path).Placeholder(tr(c, "Theme file, package.json, or extension folder")).Label(tr(c, "Theme source path")).Grow(1).AutoFocus()
			textButton(c, tr(c, "Browse")).OnClick(func() {
				if a.win == nil {
					return
				}
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: a.t("Choose Theme Source")})
				if err != nil {
					a.notification(toastError, err.Error())
				} else if len(paths) > 0 {
					state.Path = paths[0]
				}
			})
		})
		preview := a.state.ThemeImport
		if preview != nil && preview.Path == state.Path {
			for _, variant := range preview.Variants {
				variant := variant
				selected := variant.Selected
				designsystem.Checkbox(c.Key("theme-import-"+variant.ID), &selected, variant.Name).OnClick(func() { a.dispatch(contracts.Command{Kind: "theme.select", ID: variant.ID, Enabled: selected}) })
			}
			for _, warning := range preview.Warnings {
				ui.Text(c, warning).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Readable(a.palette.Warning))
			}
			if preview.Error != "" {
				ui.Text(c, preview.Error).TextColor(a.palette.Readable(a.palette.Danger)).FontSize(design.TextSize(c, design.TextBase))
			}
		}
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			textButton(c, tr(c, "Cancel")).Label(tr(c, "Cancel theme import")).OnClick(func() { state.Open = false })
			label := "Analyze theme"
			ready := false
			if preview != nil && preview.Path == state.Path && len(preview.Variants) > 0 {
				label = "Import selected"
				ready = preview.Ready
			}
			primaryButton(c, tr(c, label)).Disabled(label == "Import selected" && !ready).OnClick(func() {
				if label == "Analyze theme" {
					a.dispatch(contracts.Command{Kind: "theme.analyze", Path: state.Path, Name: state.Mode})
				} else {
					a.dispatch(contracts.Command{Kind: "theme.import", Name: state.Mode})
					state.Open = false
				}
			})
		})
	})
}
func (a *App) notificationSettings(c *ui.Context) {
	n := &a.state.Settings.Notifications
	sectionTitle(c, tr(c, "Desktop"))
	a.settingsCard(c, func() {
		a.settingsRow(c, "Desktop notifications", "", func() { a.settingsToggle(c, "Desktop notifications", &n.Enabled) })
		line(c)
		a.settingsRow(c, "Only when in the background", "", func() {
			on := !n.WhenFocused
			a.settingsToggle(c, "Only when in the background", &on, func() { n.WhenFocused = !on })
		}).Disabled(!n.Enabled).Opacity(notificationRowOpacity(n.Enabled))
	})
	sectionTitle(c, tr(c, "Sounds"))
	a.settingsCard(c, func() {
		a.settingsRow(c, "Session sounds", "", func() { a.settingsToggle(c, "Session sounds", &n.Sound) })
		line(c)
		a.settingsRow(c, "Task completed", "", func() { a.settingsToggle(c, "Task completed", &n.Completion) }).Disabled(!n.Sound).Opacity(notificationRowOpacity(n.Sound))
		line(c)
		a.settingsRow(c, "Input required", "", func() { a.settingsToggle(c, "Input required", &n.Questions) }).Disabled(!n.Sound).Opacity(notificationRowOpacity(n.Sound))
		line(c)
		a.settingsRow(c, "Errors and disconnections", "", func() { a.settingsToggle(c, "Errors and disconnections", &n.Errors) }).Disabled(!n.Sound).Opacity(notificationRowOpacity(n.Sound))
	})
}

func notificationRowOpacity(enabled bool) float32 {
	if enabled {
		return 1
	}
	return .55
}

func (a *App) shortcutSettings(c *ui.Context) {
	last := ""
	for i := range a.state.Settings.Shortcuts {
		shortcut := &a.state.Settings.Shortcuts[i]
		if shortcut.Group != last {
			sectionTitle(c, shortcut.Group)
			last = shortcut.Group
		}
		s := shortcut
		a.settingsCard(c, func() {
			a.settingsRow(c, s.Label, "", func() { a.recordShortcut(c, s.ID, s.Label, &s.Keys) })
		})
	}
}

func (a *App) recordShortcut(c *ui.Context, id, label string, binding *string) {
	if a.expanded["shortcut:"+id] {
		ui.Box(c.Key("shortcut-recorder-"+id)).Width(178).MinHeight(30).Padding(7, 10).Radius(8).Background(a.palette.Raised).Focusable().AutoFocus().Label(tr(c, "Record shortcut for ") + tr(c, label)).HandleInput(func(event ui.InputEvent) bool {
			if event.Kind != ui.InputKeyDown || event.Repeat {
				return false
			}
			if event.Key == ui.KeyEscape {
				a.expanded["shortcut:"+id] = false
				return true
			}
			if event.Key == ui.KeyBackspace && event.Mods == 0 {
				*binding = ""
				a.expanded["shortcut:"+id] = false
				a.saveSettings()
				return true
			}
			keys := recordedShortcut(event)
			if keys == "" {
				return true
			}
			mods, key, _ := parseSettingsShortcut(keys)
			for _, other := range a.state.Settings.Shortcuts {
				otherMods, otherKey, valid := parseSettingsShortcut(other.Keys)
				if other.ID != id && valid && otherMods == mods && otherKey == key {
					a.notification(toastWarning, "That shortcut is already in use.")
					return true
				}
			}
			if id != "captureAppshot" {
				otherMods, otherKey, valid := parseSettingsShortcut(a.state.Settings.Appshots.Shortcut)
				if a.state.Capabilities.Appshots && valid && otherMods == mods && otherKey == key {
					a.notification(toastWarning, "That shortcut is already in use.")
					return true
				}
			}
			*binding = keys
			a.expanded["shortcut:"+id] = false
			a.saveSettings()
			return true
		}).Children(func() {
			ui.Text(c, tr(c, "Press a shortcut…")).TextColor(a.palette.Muted).FontSize(design.TextSize(c, design.TextBase))
		})
		textButton(c, tr(c, "Cancel")).OnClick(func() { a.expanded["shortcut:"+id] = false })
		return
	}
	text := strings.ReplaceAll(*binding, "Mod", map[bool]string{true: "⌘", false: "Ctrl"}[runtime.GOOS == "darwin"])
	if text == "" {
		text = "Add shortcut"
	}
	textButton(c, tr(c, text)).Label(tr(c, "Edit shortcut for ") + tr(c, label)).OnClick(func() {
		for key := range a.expanded {
			if strings.HasPrefix(key, "shortcut:") {
				a.expanded[key] = false
			}
		}
		a.expanded["shortcut:"+id] = true
	})
}
func (a *App) fileSettings(c *ui.Context) {
	f := &a.state.Settings.Files
	a.settingsCard(c, func() {
		a.settingsRow(c, "Autosave", "", func() { a.settingsToggle(c, "Autosave", &f.Autosave) })
		if f.Autosave {
			line(c)
			a.settingsRow(c, "Autosave delay", "", func() {
				lang := a.state.Settings.General.Language
				shown := autosaveDelayLabel(f.AutosaveDelay, lang)
				sel := designsystem.Select(c.Key("autosave-delay"), &f.AutosaveDelay)
				sel.Trigger.Label(tr(c, "Choose Autosave delay")).Value(shown).OnChange(a.saveSettings).Children(func() {
					ui.Text(c, shown)
					icon(c, "alt-arrow-down", 13)
				})
				sel.Popup(func(panel ui.Element) {
					designsystem.SelectPopup(c, panel).Children(func() {
						for _, delay := range []int{300, 600, 900, 1500, 3000} {
							designsystem.SelectItem(c, sel.Item(delay)).Children(func() { ui.Text(c, autosaveDelayLabel(delay, lang)) })
						}
					})
				})
			})
		}
		line(c)
		a.settingsRow(c, "Word wrap", "", func() { a.settingsToggle(c, "Word wrap", &f.WordWrap) })
		line(c)
		a.settingsRow(c, "Show hidden and ignored files", "", func() { a.settingsToggle(c, "Show hidden and ignored files", &f.ShowHidden) })
	})
}

func autosaveDelayLabel(delay int, language ...string) string {
	lang := "en"
	if len(language) > 0 {
		lang = language[0]
	}
	if delay >= 1000 {
		return i18n.In(lang, "%g s", float64(delay)/1000)
	}
	return i18n.In(lang, "%d ms", delay)
}

func (a *App) appshotSettings(c *ui.Context) {
	s := &a.state.Settings.Appshots
	capabilities := a.state.AppshotCapabilities
	ui.Text(c, tr(c, "Set up once, one permission at a time. Screen Recording captures the window; Accessibility optionally adds off-screen application text.")).FontSize(design.TextSize(c, design.TextBase)).LineHeight(1.5).TextColor(a.palette.Muted).Margin(0, 8, 8, 8)
	a.settingsCard(c, func() {
		a.settingsRow(c, "Capture Appshots", "Captures are staged for review and never sent automatically.", func() { a.settingsToggle(c, "Capture Appshots", &s.Enabled) })
		line(c)
		a.settingsRow(c, "Capture sound", "Play a sound when an Appshot is ready.", func() { a.settingsToggle(c, "Capture sound", &s.Sound) })
		line(c)
		description := "The shortcut works while another application has focus."
		if capabilities.GlobalShortcut != "ready" {
			description = "This shortcut is unavailable. Choose a different key combination."
		}
		a.settingsRow(c, "Global shortcut", description, func() {
			a.appshotCapabilityBadge(c, capabilities.GlobalShortcut)
			a.recordShortcut(c, "captureAppshot", "Global shortcut", &s.Shortcut)
		})
		line(c)
		description = "Use the open session, or the new-session composer when no session is open."
		switch s.Destination {
		case "lastSession":
			description = "Use the open session, or return to the last session used for an Appshot."
		case "newSession":
			description = "Stage captures in a new-session composer, keeping existing drafts intact."
		}
		a.settingsRow(c, "Destination", description, func() {
			a.settingsChoice(c, "Appshot destination", &s.Destination, []settingOption{{"automatic", "Automatic"}, {"lastSession", "Last session"}, {"newSession", "New session"}}, nil)
		})
		line(c)
		a.settingsRow(c, "Window capture", "Screen Recording lets GCode capture the frontmost window. macOS may request one restart.", func() {
			a.appshotCapabilityBadge(c, capabilities.WindowCapture)
			if s.Enabled && capabilities.WindowCapture == "permissionRequired" {
				textButton(c, tr(c, "Allow window capture")).OnClick(func() { a.dispatch(contracts.Command{Kind: "appshots.permission", ID: "windowCapture"}) })
			}
		})
		line(c)
		a.settingsRow(c, "Application text", "Accessibility adds visible and off-screen application text. Screenshots work without it.", func() {
			a.appshotCapabilityBadge(c, capabilities.ApplicationText)
			if s.Enabled && capabilities.ApplicationText == "permissionRequired" {
				textButton(c, tr(c, "Enable text capture")).OnClick(func() { a.dispatch(contracts.Command{Kind: "appshots.permission", ID: "applicationText"}) })
			}
		})
	})
	ui.Row(c).FillWidth().Padding(12, 8, 0, 8).AlignItems(ui.Center).Gap(12).Children(func() {
		ui.Text(c, tr(c, "Changed a permission? Check again after returning to GCode.")).Grow(1).FontSize(design.TextSize(c, design.TextBase)).TextColor(a.palette.Muted)
		textButton(c, tr(c, "Check again")).Label(tr(c, "Check permissions again")).OnClick(func() { a.dispatch(contracts.Command{Kind: "appshots.permissions.check"}) })
	})
}

func (a *App) appshotCapabilityBadge(c *ui.Context, status string) {
	text := "Unavailable"
	switch status {
	case "ready":
		text = "Ready"
	case "permissionRequired":
		text = "Required"
	case "checking":
		text = "Checking"
	case "setupRequired":
		text = "Set up"
	case "userSelection":
		text = "Select window"
	}
	ui.Text(c, tr(c, text)).FontSize(design.TextSize(c, design.TextSmall)).TextColor(a.palette.Muted).Background(a.palette.Raised).Radius(4).Padding(3, 6)
}

// archivedSettings is the only surface that lists archived conversations.
// The sidebar drops them; here they can be opened, restored and deleted.
func (a *App) archivedSettings(c *ui.Context) {
	count := 0
	for _, session := range a.state.Sessions {
		if !session.Archived {
			continue
		}
		count++
		s := session
		a.settingsCard(c, func() {
			a.settingsRowWithText(c, "archived-session:"+s.ID, s.Title, a.projectNameFor(s.ProjectID), func() {
				textButton(c.Key("archived-view-"+s.ID), tr(c, "View")).OnClick(func() { a.navigate("chat/" + s.ID) })
				textButton(c.Key("archived-restore-"+s.ID), tr(c, "Restore")).OnClick(func() {
					a.dispatch(contracts.Command{Kind: "session.archive", ID: s.ID, Enabled: false})
				})
				dangerButton(c.Key("archived-delete-"+s.ID), tr(c, "Delete")).OnClick(func() {
					a.sidebarUI.deleteID = s.ID
					a.sidebarUI.deleteOpen = true
				})
			})
		})
	}
	if count == 0 {
		ui.Text(c, tr(c, "No archived sessions")).TextColor(a.palette.Muted).Padding(16, 8)
	}
}
