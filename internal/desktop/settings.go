package desktop

import (
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/i18n"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type settingOption struct{ value, label string }

func (a *App) sections() []string {
	s := []string{"General", "Appearance", "Notifications", "Devices", "Shortcuts"}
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

func (a *App) settingsNavigation() {
	ui.Column().Style(style.Grow(1), style.Padding(8, 8), style.Gap(4)).Children(func() {
		// TODO(mygo 1.0): controlNavButton no longer takes a context: give the key to the element it makes with .Key
		controlNavButton(tr("Back to conversations"), false).Style(style.Width(style.Fill)).Children(func() {
			icon("alt-arrow-left", 16)
			ui.Text(tr("Back")).Style(style.FontSize(design.TextSize(design.TextBase)))
		}).OnClick(func() {
			a.clearShortcutRecording()
			route := "chat"
			if a.sessionID != "" {
				route += "/" + a.sessionID
			}
			a.navigate(route)
		})
		ui.ScrollView().Key("settings-navigation").Label(tr("Settings navigation")).Style(style.Grow(1), style.Gap(3)).Children(func() {
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for _, name := range a.sections() {
				section := name
				if name == "Providers" || name == "Memory" || name == "Files" {
					ui.Spacer().Style(style.Height(12))
				}
				selected := func() bool { return a.settingsSectionSignal().Get() == section }
				b := controlNavButtonNatural(tr(section), false).Key(section).Style(style.Width(style.Fill),
					style.Dynamic(func() style.Attr {
						if selected() {
							return style.Background(style.Palette.SurfacePressed)
						}
						return style.Of()
					}))
				ui.Effect(func() {
					current := ui.CurrentNone
					if selected() {
						current = ui.CurrentPage
					}
					b.Current(current)
				})
				b.Children(func() {
					icon(settingsIcon(section), 18)
					ui.Text(tr(section)).Style(style.MinWidth(0), style.Shrink(1), style.FontSize(design.TextSize(design.TextBase)), style.FontWeight(500))
				})
				b.OnClick(func() { a.clearShortcutRecording(); a.selectSettingsSection(section) })
			}
		})
	})
}

func (a *App) canonicalSettingsSection(section string) string {
	for _, name := range a.sections() {
		if strings.EqualFold(section, name) {
			return name
		}
	}
	return "General"
}

func (a *App) settingsSectionSignal() *ui.Signal[string] {
	if a.settingsSection == nil {
		a.section = a.canonicalSettingsSection(a.section)
		a.settingsSection = ui.NewSignal(a.section)
	}
	return a.settingsSection
}

func (a *App) settingsView() {
	settingsPageViewport().Children(func() {
		settingsPageContent().Children(func() {
			ui.DynamicOn(a.settingsSectionSignal().Get, func(section string) {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if section == "Marketplace" {
					ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
						settingsPageHeading(section)
						ui.Spacer().Style(style.Grow(1))
						a.pluginMarketplaceActions()
					})
				} else {
					settingsPageHeading(section)
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if (section == "Providers" || section == "Devices" || section == "Cloud" || section == "Billing") && a.integrationUI.Error != "" {
					designsystem.RowButton().Style(style.Width(style.Fill)).Label(tr("Dismiss settings error")).OnClick(func() { a.integrationUI.Error = "" }).Children(func() {
						// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(a.integrationUI.Error).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Readable(a.palette.Danger)))
					})
				}
				switch section {
				case "General":
					a.generalSettings()
					a.dataDirectorySettings()
				case "Appearance":
					a.appearanceSettings()
				case "Privacy":
					a.privacySettings()
				case "Memory":
					a.memorySettings()
				case "Personalization":
					a.personalizationSettings()
				case "Notifications":
					a.notificationSettings()
				case "Shortcuts":
					a.shortcutSettings()
				case "Providers", "Model settings":
					a.providerSettings()
				case "Virtual routes":
					a.virtualRouteSettings()
				case "Subagents":
					a.subagentSettings()
					a.teamSettings()
				case "MCP servers":
					a.mcpSettings()
				case "Skills":
					a.skillSettings()
				case "Commands":
					a.commandSettings()
				case "Hooks":
					a.hookSettings()
				case "Plugins":
					a.pluginSettings()
				case "Marketplace":
					a.pluginMarketplaceSettings()
				case "Devices":
					a.deviceSettings()
				case "Cloud":
					a.cloudSettings()
				case "Billing":
					a.billingSettings()
				case "Usage statistics":
					a.appUsageSettings()
				case "Files":
					a.fileSettings()
				case "Appshots":
					a.appshotSettings()
				case "Archived sessions":
					a.archivedSettings()
				case "About":
					a.aboutSettings()
				}
			})
		})
	})
	a.pluginCatalogDialog()
	a.pluginSourcesDialog()
	a.integrationDialogs()
	a.settingsImportDialog()
	a.settingsRemovalDialog()
}

func (a *App) settingsToggle(label string, value *bool, after ...func()) {
	// TODO(mygo 1.0): controlSwitch no longer takes a context: give the key to the element it makes with .Key
	a.controlSwitch(value, tr("Toggle ")+tr(label), false, func(bool) {
		for _, update := range after {
			update()
		}
		a.saveSettings()
	})
}

func (a *App) settingsChoice(label string, value *string, options []settingOption, after func()) {
	selected := ui.NewSignal(*value)
	shown := func() string {
		current := selected.Get()
		for _, option := range options {
			if option.value == current {
				return a.settingOptionText(label, current, option.label)
			}
		}
		return a.settingOptionText(label, current, current)
	}
	sel := designsystem.SelectSignal(selected)
	sel.Trigger.Key(label)
	searchable := label == "Interface font" || label == "Terminal font" || label == "Code & diff font"
	sel.Trigger.Label(tr("Choose ") + tr(label)).Value(shown).Style(style.MinWidth(124)).OnChange(func() {
		*value = selected.Peek()
		if after != nil {
			after()
		}
		a.saveSettings()
	}).Children(func() {
		ui.Text(shown).Style(style.Grow(1), style.SingleLine(true))
		icon("alt-arrow-down", 13)
	})
	if searchable {
		sel.Trigger.Style(style.Width(220))
	}
	sel.Popup(func(panel ui.Element) {
		designsystem.SelectPopup(panel).Style(style.MinWidth(200)).Children(func() {
			filter := ui.NewSignal("")
			if searchable {
				panel.Style(style.Width(220))
				input := designsystem.TextInputSignal(filter).Placeholder(tr("Search fonts"))
				input.Element.Key("font-search").Label(tr("Search fonts")).AutoFocus().Style(style.Width(style.Fill), style.Margin(3, 3, 6, 3))
			}
			ui.ScrollView().Key("options-scroll").Style(style.MaxHeight(280)).Children(func() {
				ui.Column().Style(style.Gap(2)).Children(func() {
					ui.Dynamic(func() {
						matches := 0
						for _, option := range options {
							if searchable && !strings.Contains(strings.ToLower(option.label), strings.ToLower(strings.TrimSpace(filter.Get()))) {
								continue
							}
							matches++
							item := designsystem.SelectItem(sel.Item(option.value)).Label(a.settingOptionText(label, option.value, option.label))
							if searchable {
								item.Label(tr("Select ") + tr(label) + " " + a.settingOptionText(label, option.value, option.label))
							}
							item.Children(func() {
								ui.Text(a.settingOptionText(label, option.value, option.label)).Style(style.Grow(1), style.SingleLine(true))
								ui.Show(func() bool { return option.value == selected.Get() }, func() { icon("check", 13) })
							})
						}
						if matches == 0 {
							// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(tr("No matching fonts")).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted), style.Padding(6, 8))
						}
					})
				})
			})
		})
	})
}

// settingsEffortTheme chooses the device-local reasoning-slider preset. The
// trigger and every row carry the preset's three-stop swatch.
func (a *App) settingsEffortTheme() {
	value := &a.state.Settings.Appearance.EffortTheme
	selected := ui.NewSignal(*value)
	current := func() contracts.EffortTheme { return contracts.NormalizeEffortTheme(selected.Get()) }
	shown := func() string { return tr(design.EffortThemeLabel(current())) }
	sel := designsystem.SelectSignal(selected)
	sel.Trigger.Key("Reasoning theme")
	sel.Trigger.Label(tr("Choose ") + tr("Reasoning theme")).Value(shown).Style(style.MinWidth(148)).OnChange(func() { *value = selected.Peek(); a.saveSettings() }).Children(func() {
		ui.Dynamic(func() { controlEffortSwatch(design.EffortPaletteFor(current(), a.palette)) })
		ui.Text(shown).Style(style.Grow(1), style.SingleLine(true))
		icon("alt-arrow-down", 13)
	})
	sel.Popup(func(panel ui.Element) {
		designsystem.SelectPopup(panel).Style(style.MinWidth(200)).Children(func() {
			ui.ScrollView().Key("effort-theme-options").Style(style.MaxHeight(280)).Children(func() {
				ui.Column().Style(style.Gap(2)).Children(func() {
					for _, theme := range contracts.EffortThemeValues() {
						theme := theme
						label := tr(design.EffortThemeLabel(theme))
						item := designsystem.SelectItem(sel.Item(theme)).Label(tr("Select ") + tr("Reasoning theme") + " " + label)
						item.Children(func() {
							controlEffortSwatch(design.EffortPaletteFor(theme, a.palette))
							ui.Text(label).Style(style.Grow(1), style.SingleLine(true))
							ui.Show(func() bool { return theme == current() }, func() { icon("check", 13) })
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
func (a *App) settingsActivityIndicator() {
	const label = "Loading indicator"
	value := &a.state.Settings.Appearance.ActivityIndicator
	selected := ui.NewSignal(*value)
	current := func() string { return activitySpinner(selected.Get()).Name }
	shown := func() string { return a.settingOptionText(label, current(), current()) }
	sel := designsystem.SelectSignal(selected)
	sel.Trigger.Key(label)
	sel.Trigger.Label(tr("Choose ") + tr(label)).Value(shown).Style(style.MinWidth(148)).OnChange(func() { *value = selected.Peek(); a.saveSettings() }).Children(func() {
		ui.Dynamic(func() { a.controlIndicatorPreview(current()) })
		ui.Text(shown).Style(style.Grow(1), style.SingleLine(true))
		icon("alt-arrow-down", 13)
	})
	sel.Popup(func(panel ui.Element) {
		designsystem.SelectPopup(panel).Style(style.MinWidth(200)).Children(func() {
			ui.ScrollView().Key("loading-indicator-options").Style(style.MaxHeight(280)).Children(func() {
				ui.Column().Style(style.Gap(2)).Children(func() {
					// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					for _, option := range activityIndicatorOptions() {
						text := a.settingOptionText(label, option.value, option.label)
						item := designsystem.SelectItem(sel.Item(option.value)).Label(tr("Select ") + tr(label) + " " + text)
						item.Children(func() {
							a.controlIndicatorPreview(option.value)
							ui.Text(text).Style(style.Grow(1), style.SingleLine(true))
							ui.Show(func() bool { return option.value == current() }, func() { icon("check", 13) })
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

func (a *App) settingsRow(title, description string, control func(), leading ...func()) ui.Element {
	return a.settingsRowWithText(title, tr(title), tr(description), control, leading...)
}

func (a *App) settingsDataRow(title, description string, control func(), leading ...func()) ui.Element {
	return a.settingsRowWithText(title, title, description, control, leading...)
}

func (a *App) settingsRowWithText(key, title, description string, control func(), leading ...func()) ui.Element {
	var readDescription func() string
	if description != "" {
		readDescription = func() string { return description }
	}
	return a.settingsRowWithDescription(key, title, readDescription, control, leading...)
}

func (a *App) settingsRowWithDescription(key, title string, description func() string, control func(), leading ...func()) ui.Element {
	row := ui.Row().Key("setting-row-"+key).Style(style.Width(style.Fill), style.MinHeight(60), style.Align(style.Center), style.Gap(16), style.Padding(12, 16))
	row.Children(func() {
		for _, draw := range leading {
			draw()
		}
		ui.Column().Style(style.Grow(1), style.Gap(3)).Children(func() {
			ui.Text(title).Style(style.FontSize(design.TextSize(design.TextBase)), style.FontWeight(500), style.LineHeight(1.5))
			if description != nil {
				ui.Text(description).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(style.Palette.TextMuted))
			}
		})
		control()
	})
	return row
}

func (a *App) shortcutRecorderSelection() *ui.Signal[string] {
	if a.shortcutRecorder == nil {
		a.shortcutRecorder = ui.NewSignal("")
	}
	return a.shortcutRecorder
}

func (a *App) shortcutRecording() bool {
	return a.shortcutRecorderSelection().Peek() != ""
}

func (a *App) clearShortcutRecording() {
	a.shortcutRecorderSelection().Set("")
}

func (a *App) registerSettingsShortcuts() {
	bindings := ui.NewMemoFunc(func() []contracts.Shortcut {
		a.transcriptUpdates().Get()
		return slices.Clone(a.state.Settings.Shortcuts)
	}, slices.Equal)
	ui.Show(func() bool { return a.shortcutRecorderSelection().Get() == "" }, func() {
		ui.Dynamic(func() { a.drawSettingsShortcuts(bindings.Get()) })
	})
}

func (a *App) drawSettingsShortcuts(bindings []contracts.Shortcut) {
	for _, binding := range bindings {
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
			action = func() { a.openConversationFind() }
		case "stop":
			action = func() {
				if key == ui.KeyEscape {
					if a.route == "chat" && a.findVisibility().Peek() && mods == 0 {
						if !a.cancelPaneDrag(ui.Current()) {
							a.closeConversationFind()
						}
						return
					}
					if !a.state.Settings.General.StopWithEscape || a.composer.focused {
						return
					}
					for _, side := range a.sideComposers {
						if side.Input.focused {
							return
						}
					}
				}
				a.stopRun()
			}
		}
		if action != nil {
			ui.Shortcut(mods, key, action)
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

func recordedShortcut(event ui.KeyEvent) string {
	key := event.Key
	if event.Physical != ui.KeyUnknown {
		key = event.Physical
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

func (a *App) generalSettings() {
	g := &a.state.Settings.General
	a.settingsCard(func() {
		a.settingsRow("Language", "", func() {
			a.languageChoice()
		})
		ui.Show(func() bool {
			a.connectionUpdates().Get()
			return a.runtimeUI.connection.ActiveURL == ""
		}, func() {
			line()
			a.settingsRow("Auto-archive inactive chats", "", func() {
				a.settingsChoice("Auto-archive inactive chats", &g.AutoArchiveAfter, []settingOption{
					{"", "Never"}, {"3d", "3 days"}, {"7d", "7 days"}, {"14d", "14 days"}, {"30d", "30 days"},
				}, nil)
			})
		})
	})
	a.settingsCard(func() {
		a.settingsRow("Worktree branch prefix", "Used for new worktree branches. Leave blank to use feat.", func() {
			a.worktreeBranchPrefixSetting()
		})
	})
	a.settingsCard(func() {
		a.settingsRow("Workflows", "On demand makes workflow tools available when you use /workflow. Always on makes them available in every conversation.", func() {
			a.settingsChoice("Workflows", &a.state.Settings.WorkflowMode, []settingOption{
				{contracts.WorkflowModeOnDemand, "On demand"},
				{contracts.WorkflowModeAlwaysOn, "Always on"},
				{contracts.WorkflowModeDisabled, "Off"},
			}, nil)
		})
		line()
		a.settingsRow("Subagent concurrency limit", "Maximum simultaneous conversation subagents across this host.", func() {
			a.settingsPositiveInteger("subagent-concurrency", "Subagent concurrency limit", g.SubagentConcurrencyLimit(), func(value int) {
				g.SubagentConcurrency = value
				a.saveSettings()
			})
		})
	})
	a.settingsCard(func() {
		a.settingsRow("Send messages with", "", func() {
			modifier := "Ctrl + Enter"
			if runtime.GOOS == "darwin" {
				modifier = "Cmd + Enter"
			}
			a.settingsChoice("Send messages with", &g.SendBehavior, []settingOption{{"enter", "Enter"}, {"modEnter", modifier}}, nil)
		})
		line()
		a.settingsRow("While a response is running", activeTurnSendDescription(g.ActiveTurnSendBehavior), func() {
			a.settingsChoice("While a response is running", &g.ActiveTurnSendBehavior,
				[]settingOption{{"steer", "Steer the running response"}, {"queue", "Queue for the next turn"}}, nil)
		})
		line()
		a.settingsRow("Compact mode", "Collapse thinking and tools.", func() { a.settingsToggle("Compact mode", &g.CompactMode) })
		line()
		a.settingsRow("Auto-expand tool groups", "Expand the current tool group during a response unless Compact mode is on. Keep manually opened groups open when the response ends.", func() {
			a.settingsToggle("Auto-expand tool groups", &g.AutoExpandToolGroups)
		})
		line()
		a.settingsRow("Hierarchical context compression", "Keep recoverable summaries of earlier work. Off by default; changes apply to the next run.", func() {
			a.settingsToggle("Hierarchical context compression", &g.HierarchicalContext)
		})
		line()
		a.settingsRow("Stop agent with Escape", "When no dialog or menu is open.", func() { a.settingsToggle("Stop agent with Escape", &g.StopWithEscape) })
		line()
		a.settingsRow("Record raw model requests and responses", "Saves sensitive content in the model-wire directory. Applies to new requests.", func() {
			a.settingsToggle("Record raw model requests and responses", &g.RecordModelWire)
		})
	})
	a.settingsCard(func() {
		ui.DynamicOn(func() string {
			a.transcriptUpdates().Get()
			return g.ThreadNamingModel
		}, func(id string) {
			description := "Uses an additional model request for each new conversation."
			if id == "first-message" {
				description = "Use the first message without an additional model request."
			}
			a.settingsRow("Thread naming", description, func() {
				if id != "current-model" {
					textButton(tr("Reset")).Label(tr("Reset thread naming")).OnClick(func() { g.ThreadNamingModel = "current-model"; a.saveSettings() })
				}
				a.renderSettingsModelPicker(id, 200, settingsModelPicker{
					label: tr("Thread naming model"), providers: a.state.Providers, models: a.state.Models,
					choices:  []settingOption{{"current-model", "Current conversation model"}, {"first-message", "First message"}},
					selectID: func(id string) { g.ThreadNamingModel = id; a.saveSettings() },
				})
			})
		})
	})
	a.predictionSettings()
	a.settingsCard(func() {
		a.settingsRow("Optimize prompt", "", func() {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Configure")).OnClick(a.showOptimizerSettings)
		})
	})
	a.settingsCard(func() {
		a.settingsRow("App guide", "", func() {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Open guide")).OnClick(a.startAppGuide)
		})
	})
}

func (a *App) appearanceSettings() {
	p := &a.state.Settings.Appearance
	sectionTitle(tr("Color scheme"))
	ui.RadioGroup(func() {
		for _, choice := range []struct{ value, label, icon string }{{"system", "System", "monitor"}, {"light", "Light", "sun"}, {"dark", "Dark", "moon"}} {
			choice := choice
			selected := strings.EqualFold(p.Mode, choice.value)
			border := a.palette.Border
			labelColor := a.palette.Muted
			if selected {
				border = a.palette.Accent
				labelColor = a.palette.Accent
			}
			// TODO(mygo 1.0): controlPreviewButton no longer takes a context: give the key to the element it makes with .Key
			controlPreviewButton(tr("Appearance ")+tr(choice.label)).
				Role(ui.RoleRadio).Checked(selected).Style(style.Grow(1), style.MinWidth(0)).OnClick(func() {
				p.Mode = choice.value
				p.ThemeID = ""
				a.saveSettings()
			}).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
					// The miniature sits inside controlPreviewButton, which rounds
					// its own corner with TileRadius and pads nothing, so the
					// preview shares that radius instead of a page-local 6.
					// TODO(mygo 1.0): .Radius(design.Controls().TileRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Border(border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					preview := ui.Box().Style(style.Width(style.Fill), style.Height(148), style.Radius(design.Controls().TileRadius), style.BorderWidth(1), style.BorderColor(border), style.Overflow(style.Clip))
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
					// TODO(mygo 1.0): .TextColor(labelColor) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(style.AlignSelf(style.Center), style.Gap(6), style.TextColor(labelColor)).Children(func() {
						icon(choice.icon, 16)
						ui.Text(tr(choice.label)).Style(style.FontSize(design.TextSize(design.TextBase)))
					})
				})
			})
		}
	}).Key("color-scheme").
		Style(style.Direction(style.Horizontal), style.Width(style.Fill), style.Gap(16)).Label(tr("Color scheme"))
	a.settingsCard(func() {
		for index, isDark := range []bool{false, true} {
			if index > 0 {
				line()
			}
			a.themeChoiceRow(isDark)
		}
		line()
		a.settingsRow("Reasoning theme", "", func() { a.settingsEffortTheme() })
		line()
		choices := []settingOption{
			{"theme", "Theme default"}, {"gcode", "GCode"}, {"orange", "Orange"}, {"amber", "Amber"},
			{"green", "Green"}, {"cyan", "Cyan"}, {"blue", "Blue"}, {"pink", "Pink"},
		}
		current := choices[0].value
		for _, choice := range choices {
			if choice.value == p.Accent {
				current = choice.value
				break
			}
		}
		accent := ui.NewSignal(current)
		label := func() string {
			for _, choice := range choices {
				if choice.value == accent.Get() {
					return a.t(choice.label)
				}
			}
			return a.t(choices[0].label)
		}
		a.settingsRowWithDescription("Accent color", tr("Accent color"), label, func() {
			ui.RadioGroup(func() {
				for _, choice := range choices {
					selected := func() bool { return choice.value == accent.Get() }
					tokens := design.ApplyAccent(a.palette, choice.value)
					// TODO(mygo 1.0): controlAccentSwatch no longer takes a context: give the key to the element it makes with .Key
					controlAccentSwatch(tr(choice.label), tokens, selected, choice.value == "theme").
						Role(ui.RoleRadio).Checked(selected).OnClick(func() {
						p.Accent = choice.value
						accent.Set(choice.value)
						a.saveSettings()
					})
				}
			}).Key("accent-colors").
				Style(style.Direction(style.Horizontal), style.Gap(8)).Label(tr("Accent color"))
		})
	})
	sectionTitle(tr("Material and background"))
	a.settingsCard(func() {
		a.settingsRow("Glass", "", func() {
			a.settingsChoice("Glass", &p.Surface, []settingOption{{"theme", "Theme default"}, {"Frosted", "Frosted"}, {"Opaque", "Opaque"}}, nil)
		})
		line()
		description := tr("Use wallpaper colors for accents, highlights, and subtle surface tints.")
		if p.WallpaperColors && a.wallpaper.err != "" {
			description = a.wallpaper.err
		}
		a.settingsRow("Match wallpaper colors", description, func() { a.settingsToggle("Match wallpaper colors", &p.WallpaperColors) })
		line()
		a.backgroundSettings()
	})
	sectionTitle(tr("Motion"))
	a.settingsCard(func() {
		description := "Following the system, which currently allows motion."
		switch p.MotionPreference {
		case "on":
			description = "Animations skip straight to their final state."
		case "off":
			description = "Animations play even if the system asks for less motion."
		}
		a.settingsRow("Reduce motion", description, func() {
			a.settingsChoice("Reduce motion", &p.MotionPreference, []settingOption{{"system", "System"}, {"on", "On"}, {"off", "Off"}}, func() {
				p.ReduceMotion = p.MotionPreference == "on"
				a.configureMotion()
			})
		})
		line()
		a.settingsRow("Pause animations in background", "Hold animations still while GCode isn't the focused window.", func() {
			a.settingsToggle("Pause animations in background", &p.PauseInBackground, a.configureMotion)
		})
		line()
		a.settingsRow("Loading indicator", "The animation shown in front of a running tool group.", func() { a.settingsActivityIndicator() })
	})
	a.themeLibrary()
	sectionTitle(tr("Fonts and layout"))
	a.settingsCard(func() {
		a.settingsRow("Interface font", "Menus and conversations", func() {
			a.settingsChoice("Interface font", &p.Font, settingsFontOptions(false), nil)
			a.settingsSizeChoice("Interface font size", &p.FontSize, []float64{12, 13, 14, 15, 16, 18, 20})
		})
		line()
		a.settingsRow("Terminal font", "Terminal output is monospace only", func() {
			a.settingsChoice("Terminal font", &p.TerminalFont, settingsFontOptions(true), nil)
			a.settingsSizeChoice("Terminal font size", &p.TerminalFontSize, fontSizeValues())
		})
		line()
		a.settingsRow("Code & diff font", "Code, diffs, and files", func() {
			a.settingsChoice("Code & diff font", &p.CodeFont, settingsFontOptions(false), nil)
			a.settingsSizeChoice("Code font size", &p.CodeFontSize, fontSizeValues())
		})
		line()
		a.settingsRow("Conversation width", "Maximum width for messages and the composer.", func() {
			width := ui.NewSignal(p.TranscriptWidth)
			designsystem.StepSliderSignal(width, 560, 1200, 16).Key("conversation-width").Style(style.Width(150)).Label(tr("Conversation width")).OnChange(func() {
				p.TranscriptWidth = width.Peek()
				a.saveSettings()
			})
			textButton(tr("Reset")).OnClick(func() {
				p.TranscriptWidth = 736
				width.Set(p.TranscriptWidth)
				a.saveSettings()
			})
		})
		line()
		a.settingsRow("Render math", "Typeset LaTeX in messages. Off shows the source as code.", func() { a.settingsToggle("Render math", &p.RenderMath) })
		line()
		a.settingsRow("Math font", mathFontDescription(p.MathFont), func() {
			a.settingsChoice("Math font", &p.MathFont, stringOptions("Fira Math", "STIX Two", "Computer Modern", "Libertinus", "Palatino", "Euler"), nil)
		})
		line()
		a.settingsRow("Math size", "Relative to the text around it.", func() { a.settingsSizeChoice("Math size", &p.MathScale, []float64{90, 100, 110, 120, 135, 150}) })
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
	p.Border(content, t.Border, 1, 6)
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
func (a *App) settingsSizeChoice(label string, value *float64, values []float64) {
	selected := ui.NewSignal(*value)
	unit := " px"
	if label == "Math size" {
		unit = "%"
	}
	format := func(size float64) string { return fmt.Sprintf(tr("%g%s"), size, unit) }
	shown := func() string { return format(selected.Get()) }
	sel := designsystem.SelectSignal(selected)
	sel.Trigger.Key(label)
	sel.Trigger.Label(tr("Choose ") + tr(label)).Value(shown).OnChange(func() { *value = selected.Peek(); a.saveSettings() }).Children(func() {
		ui.Text(shown)
		icon("alt-arrow-down", 13)
	})
	sel.Popup(func(panel ui.Element) {
		designsystem.SelectPopup(panel).Children(func() {
			ui.ScrollView().Style(style.MaxHeight(280)).Children(func() {
				for _, size := range values {
					designsystem.SelectItem(sel.Item(size)).Children(func() { ui.Text(format(size)) })
				}
			})
		})
	})
}

func (a *App) themeLibrary() {
	if a.themeLibraryEntries == nil {
		a.themeLibraryEntries = ui.NewSignalFunc(a.state.ThemeLibrary, func(before, after []contracts.ThemeLibraryEntry) bool {
			return reflect.DeepEqual(before, after)
		})
	}
	if a.themeImportPreview == nil {
		a.themeImportPreview = ui.NewSignalFunc(a.state.ThemeImport, func(before, after *contracts.ThemeImportPreview) bool {
			return reflect.DeepEqual(before, after)
		})
	}
	open := ui.NewSignal(false)
	path := ui.NewSignal("")
	mode := ui.NewSignal("imported")
	owner := ui.Column().Key("theme-library").Style(style.Width(style.Fill), style.Radius(10), style.Background(a.palette.Card))
	owner.Children(func() {
		a.settingsRow("Theme library", "", func() {
			textButton(tr("Add theme")).OnClick(func() {
				path.Set("")
				mode.Set("imported")
				open.Set(true)
			})
		})
		ui.Dynamic(func() {
			for _, kind := range []string{"imported", "linked", "editable"} {
				var entries []contracts.ThemeLibraryEntry
				for _, entry := range a.themeLibraryEntries.Get() {
					if entry.SourceKind == kind {
						entries = append(entries, entry)
					}
				}
				if len(entries) == 0 {
					continue
				}
				line()
				label := "Imported"
				if kind != "imported" {
					label = "Linked"
				}
				ui.Text(tr(label)).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted), style.Margin(12, 16, 4, 16))
				for _, entry := range entries {
					entry := entry
					ui.Row().Key("theme-entry-"+entry.ID).Style(style.Padding(10, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
							ui.Text(entry.Name).Style(style.FontSize(design.TextSize(design.TextBase)), style.FontWeight(600), style.SingleLine(true))
							ui.Text(entry.Path).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted), style.SingleLine(true))
							if entry.Warning != "" {
								ui.Text(entry.Warning).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Readable(a.palette.Warning)))
							}
						})
						if kind != "imported" {
							textButton(tr("Reload")).Label(tr("Reload theme ") + entry.ID).OnClick(func() { a.dispatch(contracts.Command{Kind: "theme.reload", ID: entry.ID}) })
						}
						textButton(tr("Duplicate as editable")).Label(tr("Duplicate theme ") + entry.ID).OnClick(func() { a.dispatch(contracts.Command{Kind: "theme.duplicate", ID: entry.ID}) })
						textButton(tr("Remove")).Label(tr("Remove theme ") + entry.ID).OnClick(func() { a.dispatch(contracts.Command{Kind: "theme.remove", ID: entry.ID}) })
					})
				}
			}
		})
	})
	previewForSource := func() *contracts.ThemeImportPreview {
		preview := a.themeImportPreview.Get()
		if preview != nil && preview.Path == path.Get() && preview.Mode == mode.Get() {
			return preview
		}
		return nil
	}
	a.drawSettingsDialogSignal("add-theme-dialog", "Add a theme", open, 640, false, "", func() {
		ui.Text(tr("Import a local theme into your library or keep it linked to its source.")).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
		ui.Row().Style(style.Gap(10)).Children(func() {
			for _, option := range []struct{ id, title, description string }{{"imported", "Import a copy", "Keep a self-contained snapshot."}, {"linked", "Link to file", "Reload changes from the file on disk."}} {
				selected := func() bool { return mode.Get() == option.id }
				b := controlTileButton(false).Role(ui.RoleRadio).Checked(selected).Style(
					style.Grow(1),
					style.When(selected, style.BorderColor(style.Palette.Accent), style.Background(style.Palette.SurfacePressed),
						style.Hover(style.Background(style.Palette.SurfacePressed))),
				).Label(tr(option.title))
				b.Children(func() {
					ui.Column().Style(style.Gap(4)).Children(func() {
						ui.Text(tr(option.title)).Style(style.FontWeight(600))
						ui.Text(tr(option.description)).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted))
					})
				})
				b.OnClick(func() { mode.Set(option.id) })
			}
		})
		ui.Row().Style(style.Gap(8)).Children(func() {
			input := designsystem.TextInputSignal(path).Placeholder(tr("Theme file, package.json, or extension folder"))
			input.Element.Key("theme-source-path").Label(tr("Theme source path")).Style(style.Grow(1)).AutoFocus()
			textButton(tr("Browse")).OnClick(func() {
				if a.win == nil {
					return
				}
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: a.t("Choose Theme Source")})
				if err != nil {
					a.notification(toastError, err.Error())
				} else if len(paths) > 0 {
					path.Set(paths[0])
				}
			})
		})
		ui.Dynamic(func() {
			preview := previewForSource()
			if preview == nil {
				return
			}
			for _, variant := range preview.Variants {
				variant := variant
				selected := variant.Selected
				designsystem.Checkbox(&selected, variant.Name).Key("theme-import-" + variant.ID).OnChange(func() { a.dispatch(contracts.Command{Kind: "theme.select", ID: variant.ID, Enabled: selected}) })
			}
			for _, warning := range preview.Warnings {
				ui.Text(warning).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Readable(a.palette.Warning)))
			}
			if preview.Error != "" {
				ui.Text(preview.Error).Style(style.TextColor(a.palette.Readable(a.palette.Danger)), style.FontSize(design.TextSize(design.TextBase)))
			}
		})
	}, func() {
		ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
			textButton(tr("Cancel")).Label(tr("Cancel theme import")).OnClick(func() { open.Set(false) })
			ui.Dynamic(func() {
				preview := previewForSource()
				if preview == nil || len(preview.Variants) == 0 {
					primaryButton(tr("Analyze theme")).OnClick(func() {
						a.dispatch(contracts.Command{Kind: "theme.analyze", Path: path.Peek(), Name: mode.Peek()})
					})
					return
				}
				primaryButton(tr("Import selected")).Disabled(!preview.Ready).OnClick(func() {
					a.dispatch(contracts.Command{Kind: "theme.import", Name: mode.Peek()})
					open.Set(false)
				})
			})
		})
	})
}
func (a *App) notificationSettings() {
	n := &a.state.Settings.Notifications
	notifications := ui.NewSignal(n.Enabled)
	sounds := ui.NewSignal(n.Sound)
	sectionTitle(tr("Desktop"))
	a.settingsCard(func() {
		a.settingsRow("Desktop notifications", "", func() { a.settingsToggle("Desktop notifications", &n.Enabled, func() { notifications.Set(n.Enabled) }) })
		line()
		a.settingsRow("Only when in the background", "", func() {
			on := !n.WhenFocused
			a.settingsToggle("Only when in the background", &on, func() { n.WhenFocused = !on })
		}).Disabled(func() bool { return !notifications.Get() }).Style(style.Opacity(func() float32 { return notificationRowOpacity(notifications.Get()) }))
	})
	sectionTitle(tr("Sounds"))
	a.settingsCard(func() {
		a.settingsRow("Session sounds", "", func() { a.settingsToggle("Session sounds", &n.Sound, func() { sounds.Set(n.Sound) }) })
		line()
		a.settingsRow("Task completed", "", func() { a.settingsToggle("Task completed", &n.Completion) }).Disabled(func() bool { return !sounds.Get() }).Style(style.Opacity(func() float32 { return notificationRowOpacity(sounds.Get()) }))
		line()
		a.settingsRow("Input required", "", func() { a.settingsToggle("Input required", &n.Questions) }).Disabled(func() bool { return !sounds.Get() }).Style(style.Opacity(func() float32 { return notificationRowOpacity(sounds.Get()) }))
		line()
		a.settingsRow("Errors and disconnections", "", func() { a.settingsToggle("Errors and disconnections", &n.Errors) }).Disabled(func() bool { return !sounds.Get() }).Style(style.Opacity(func() float32 { return notificationRowOpacity(sounds.Get()) }))
	})
}

func notificationRowOpacity(enabled bool) float32 {
	if enabled {
		return 1
	}
	return .55
}

func (a *App) shortcutSettings() {
	last := ""
	for i := range a.state.Settings.Shortcuts {
		shortcut := &a.state.Settings.Shortcuts[i]
		if shortcut.Group != last {
			sectionTitle(shortcut.Group)
			last = shortcut.Group
		}
		s := shortcut
		a.settingsCard(func() {
			a.settingsRow(s.Label, "", func() { a.recordShortcut(s.ID, s.Label) })
		})
	}
}

func (a *App) shortcutBinding(id string) *string {
	if id == "captureAppshot" {
		return &a.state.Settings.Appshots.Shortcut
	}
	for i := range a.state.Settings.Shortcuts {
		if a.state.Settings.Shortcuts[i].ID == id {
			return &a.state.Settings.Shortcuts[i].Keys
		}
	}
	return nil
}

func (a *App) recordShortcut(id, label string) {
	selection := a.shortcutRecorderSelection()
	ui.DynamicOn(func() bool { return selection.Get() == id }, func(recording bool) {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if recording {
			// TODO(mygo 1.0): .Background(a.palette.Raised) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Key("shortcut-recorder-"+id).Style(style.Width(178), style.MinHeight(30), style.Padding(7, 10), style.Radius(8), style.Background(a.palette.Raised)).Focusable().AutoFocus().Label(tr("Record shortcut for ") + tr(label)).OnKey(func(event ui.KeyEvent) bool {
				if event.Repeat {
					return false
				}
				if event.Key == ui.KeyEscape {
					a.clearShortcutRecording()
					return true
				}
				if event.Key == ui.KeyBackspace && event.Mods == 0 {
					if binding := a.shortcutBinding(id); binding != nil {
						*binding = ""
					}
					a.clearShortcutRecording()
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
				if binding := a.shortcutBinding(id); binding != nil {
					*binding = keys
				}
				a.clearShortcutRecording()
				a.saveSettings()
				return true
			}).Children(func() {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("Press a shortcut…")).Style(style.TextColor(a.palette.Muted), style.FontSize(design.TextSize(design.TextBase)))
			})
			textButton(tr("Cancel")).OnClick(func() { a.clearShortcutRecording() })
			return
		}
		text := func() string {
			a.transcriptUpdates().Get()
			if binding := a.shortcutBinding(id); binding != nil && *binding != "" {
				modifier := "Ctrl"
				if runtime.GOOS == "darwin" {
					modifier = "⌘"
				}
				return strings.ReplaceAll(*binding, "Mod", modifier)
			}
			return a.t("Add shortcut")
		}
		designsystem.Button(tr("Edit shortcut for ")+tr(label), designsystem.ButtonPlain).
			OnClick(func() { selection.Set(id) }).Children(func() { ui.Text(text).Style(style.SingleLine(true)) })
	})
}

func (a *App) fileSettings() {
	f := &a.state.Settings.Files
	a.settingsCard(func() {
		autosave := ui.NewSignal(f.Autosave)
		a.settingsRow("Autosave", "", func() {
			a.settingsToggle("Autosave", &f.Autosave, func() { autosave.Set(f.Autosave) })
		})
		ui.Show(autosave.Get, func() {
			line()
			a.settingsRow("Autosave delay", "", func() {
				lang := a.state.Settings.General.Language
				delay := ui.NewSignal(f.AutosaveDelay)
				shown := func() string { return autosaveDelayLabel(delay.Get(), lang) }
				sel := designsystem.SelectSignal(delay)
				sel.Trigger.Key("autosave-delay").Label(tr("Choose Autosave delay")).Value(shown).OnChange(func() {
					f.AutosaveDelay = delay.Peek()
					a.saveSettings()
				}).Children(func() {
					ui.Text(shown)
					icon("alt-arrow-down", 13)
				})
				sel.Popup(func(panel ui.Element) {
					designsystem.SelectPopup(panel).Children(func() {
						for _, delay := range []int{300, 600, 900, 1500, 3000} {
							label := autosaveDelayLabel(delay, lang)
							designsystem.SelectItem(sel.Item(delay)).Label(label).Children(func() { ui.Text(label) })
						}
					})
				})
			})
		})
		line()
		a.settingsRow("Word wrap", "", func() { a.settingsToggle("Word wrap", &f.WordWrap) })
		line()
		a.settingsRow("Show hidden and ignored files", "", func() { a.settingsToggle("Show hidden and ignored files", &f.ShowHidden) })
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

func (a *App) appshotSettings() {
	s := &a.state.Settings.Appshots
	capabilities := a.state.AppshotCapabilities
	// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(tr("Set up once, one permission at a time. Screen Recording captures the window; Accessibility optionally adds off-screen application text.")).Style(style.FontSize(design.TextSize(design.TextBase)), style.LineHeight(1.5), style.TextColor(a.palette.Muted), style.Margin(0, 8, 8, 8))
	a.settingsCard(func() {
		a.settingsRow("Capture Appshots", "Captures are staged for review and never sent automatically.", func() { a.settingsToggle("Capture Appshots", &s.Enabled) })
		line()
		a.settingsRow("Capture sound", "Play a sound when an Appshot is ready.", func() { a.settingsToggle("Capture sound", &s.Sound) })
		line()
		description := "The shortcut works while another application has focus."
		if capabilities.GlobalShortcut != "ready" {
			description = "This shortcut is unavailable. Choose a different key combination."
		}
		a.settingsRow("Global shortcut", description, func() {
			a.appshotCapabilityBadge(capabilities.GlobalShortcut)
			a.recordShortcut("captureAppshot", "Global shortcut")
		})
		line()
		description = "Use the open session, or the new-session composer when no session is open."
		switch s.Destination {
		case "lastSession":
			description = "Use the open session, or return to the last session used for an Appshot."
		case "newSession":
			description = "Stage captures in a new-session composer, keeping existing drafts intact."
		}
		a.settingsRow("Destination", description, func() {
			a.settingsChoice("Appshot destination", &s.Destination, []settingOption{{"automatic", "Automatic"}, {"lastSession", "Last session"}, {"newSession", "New session"}}, nil)
		})
		line()
		a.settingsRow("Window capture", "Screen Recording lets GCode capture the frontmost window. macOS may request one restart.", func() {
			status := func() string {
				a.transcriptUpdates().Get()
				return a.state.AppshotCapabilities.WindowCapture
			}
			ui.DynamicOn(status, a.appshotCapabilityBadge)
			ui.Show(func() bool { return status() == "permissionRequired" && s.Enabled }, func() {
				textButton(tr("Allow window capture")).OnClick(func() { a.dispatch(contracts.Command{Kind: "appshots.permission", ID: "windowCapture"}) })
			})
		})
		line()
		a.settingsRow("Application text", "Accessibility adds visible and off-screen application text. Screenshots work without it.", func() {
			status := func() string {
				a.transcriptUpdates().Get()
				return a.state.AppshotCapabilities.ApplicationText
			}
			ui.DynamicOn(status, a.appshotCapabilityBadge)
			ui.Show(func() bool { return status() == "permissionRequired" && s.Enabled }, func() {
				textButton(tr("Enable text capture")).OnClick(func() { a.dispatch(contracts.Command{Kind: "appshots.permission", ID: "applicationText"}) })
			})
		})
	})
	ui.Row().Style(style.Width(style.Fill), style.Padding(12, 8, 0, 8), style.Align(style.Center), style.Gap(12)).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("Changed a permission? Check again after returning to GCode.")).Style(style.Grow(1), style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
		textButton(tr("Check again")).Label(tr("Check permissions again")).OnClick(func() { a.dispatch(contracts.Command{Kind: "appshots.permissions.check"}) })
	})
}

func (a *App) appshotCapabilityBadge(status string) {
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
	// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(a.palette.Raised) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(tr(text)).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted), style.Background(a.palette.Raised), style.Radius(4), style.Padding(3, 6))
}

// archivedSettings is the only surface that lists archived conversations.
// The sidebar drops them; here they can be opened, restored and deleted.
func (a *App) archivedSettings() {
	count := 0
	for _, session := range a.state.Sessions {
		if !session.Archived {
			continue
		}
		count++
		s := session
		a.settingsCard(func() {
			a.settingsRowWithText("archived-session:"+s.ID, s.Title, a.projectNameFor(s.ProjectID), func() {
				// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
				textButton(tr("View")).OnClick(func() { a.navigate("chat/" + s.ID) })
				// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
				textButton(tr("Restore")).OnClick(func() {
					a.dispatch(contracts.Command{Kind: "session.archive", ID: s.ID, Enabled: false})
				})
				// TODO(mygo 1.0): dangerButton no longer takes a context: give the key to the element it makes with .Key
				dangerButton(tr("Delete")).OnClick(func() {
					a.sidebarUI.deleteID = s.ID
					a.sidebarUI.dialogs().deleteSession.Set(true)
				})
			})
		})
	}
	if count == 0 {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("No archived sessions")).Style(style.TextColor(a.palette.Muted), style.Padding(16, 8))
	}
}
