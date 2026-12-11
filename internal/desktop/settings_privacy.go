package desktop

import (
	"fmt"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/third_party/magpie/pii"
	"gcode/third_party/magpie/redact"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) privacySettings() {
	p := &a.state.Settings.Privacy
	a.settingsCard(func() {
		a.settingsRow("Mask sensitive information", "Replace sensitive text before sending it to a model and restore it in replies and tool calls. Off by default.", func() {
			a.settingsToggle("Mask sensitive information", &p.Enabled, func() {
				if p.Enabled && !p.Secrets && !p.Personal && len(p.Words) == 0 {
					p.Secrets = true
				}
			})
		})
	})
	if !p.Enabled {
		return
	}
	// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(tr("Masking covers request text. Images, attachments, encoded data and signed reasoning are not scanned. Local conversation history keeps original values.")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
	sectionTitle(tr("Detection"))
	a.settingsCard(func() {
		a.settingsRow("Mask secrets", "API keys, private keys, tokens, passwords and custom rules.", func() {
			a.settingsToggle("Mask secrets", &p.Secrets)
		})
		line()
		a.settingsRow("Keep key format", "Replace supported keys with made-up keys of the same form instead of placeholders.", func() {
			a.settingsToggle("Keep key format", &p.Shape)
		})
		line()
		a.settingsRow("Mask personal data", "Email addresses, phone numbers, identity documents and bank cards.", func() {
			a.settingsToggle("Mask personal data", &p.Personal)
		})
		line()
		a.settingsRow("Notify when values are masked", "Show counts only. Warning actions always notify.", func() {
			a.settingsToggle("Notify when values are masked", &p.Notify)
		})
	})
	if p.Personal {
		sectionTitle(tr("Personal data categories"))
		a.settingsCard(func() {
			for index, category := range redact.Categories {
				if index > 0 {
					line()
				}
				category := category
				on, exists := p.Kinds[category.ID]
				if !exists {
					on = category.On
				}
				label := privacyCategoryLabel(category.ID)
				a.settingsRow(label, "", func() {
					a.settingsToggle(label, &on, func() {
						if p.Kinds == nil {
							p.Kinds = map[string]bool{}
						}
						p.Kinds[category.ID] = on
					})
				})
			}
		})
	}
	sectionTitle(tr("Custom sensitive words"))
	a.privacyListInput("privacy-words", "One sensitive word per line", &a.privacyWordsDraft, a.authoritativeSettings.Privacy.Words, func(values []string) { p.Words = values })
	a.settingsCard(func() {
		a.settingsRow("Ignore word case", "", func() {
			a.settingsToggle("Ignore word case", &p.WordsAnyCase)
		})
		line()
		a.settingsRow("Match whole words", "", func() {
			a.settingsToggle("Match whole words", &p.WordsWhole)
		})
	})
	a.privacyRules()
	a.privacyLocalModels()
	sectionTitle(tr("Allowlist"))
	// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(tr("These whole values are sent unchanged, regardless of detection rules. Matching ignores case.")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
	a.privacyListInput("privacy-allow", "One allowed value per line", &a.privacyAllowDraft, a.authoritativeSettings.Privacy.Allow, func(values []string) { p.Allow = values })
	a.privacyActions()
}

func privacyCategoryLabel(id string) string {
	return map[string]string{
		"ssn": "Social security numbers", "passport": "Passport numbers", "iban": "International bank accounts",
		"birthday": "Birthdays", "mac": "MAC addresses", "serial": "Serial numbers",
		"home": "Home directory usernames", "userhost": "User and host names", "ip": "Public IP addresses", "bucket": "Cloud storage buckets",
	}[id]
}

func privacyLines(text string) []string {
	var values []string
	for _, line := range strings.Split(text, "\n") {
		if value := strings.TrimSpace(line); value != "" && !slices.Contains(values, value) {
			values = append(values, value)
		}
	}
	return values
}

type privacyListDraft struct {
	text, saved string
}

func (a *App) privacyListInput(key, label string, draft *privacyListDraft, values []string, set func([]string)) {
	c := ui.Current()
	lastSaved := strings.Join(values, "\n")
	if draft.text == draft.saved {
		draft.text = lastSaved
	}
	draft.saved = lastSaved
	ui.Column().Key(key).Style(s.Width(s.Fill)).Children(func() {
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		input := designsystem.TextArea(c.Key(key+"-input"), &draft.text).FillWidth().Height(120).Label(tr(label)).Placeholder(tr(label))
		a.settingsInputCommit(input, func() {
			before := a.state.Settings.Privacy.Clone()
			parsed := privacyLines(draft.text)
			set(parsed)
			if err := a.state.Settings.Privacy.Validate(); err != nil {
				a.state.Settings.Privacy = before
				a.notification(toastError, err.Error())
				return
			}
			draft.text = strings.Join(parsed, "\n")
			after := a.state.Settings.Privacy
			if slices.Equal(before.Words, after.Words) && slices.Equal(before.Allow, after.Allow) {
				return
			}
			a.saveSettings()
		})
	})
}

type privacyRuleDraft struct {
	Kind, Mode, Pattern string
	Editing             int
}

func (a *App) privacyRules() {
	c := ui.Current()
	sectionTitle(tr("Custom masking rules"))
	// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(tr("Rules run with Mask secrets. Choose a prefix or an RE2 expression; capture group 1 is the sensitive value.")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
	a.settingsCard(func() {
		owner := ui.Column().Key("privacy-rules").Style(s.Width(s.Fill))
		// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
		draft := ui.Local(owner, "draft", func() privacyRuleDraft {
			return privacyRuleDraft{Kind: "CUSTOM", Mode: "prefix", Editing: -1}
		})
		owner.Children(func() {
			for index, rule := range a.state.Settings.Privacy.Rules {
				index, rule := index, rule
				pattern := rule.Prefix
				if pattern == "" {
					pattern = rule.Regex
				}
				a.settingsDataRow(rule.Kind, pattern, func() {
					// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
					iconButton("pen-new-square", tr("Edit masking rule")).OnClick(func() {
						draft.Kind, draft.Pattern, draft.Editing = rule.Kind, pattern, index
						draft.Mode = "prefix"
						if rule.Regex != "" {
							draft.Mode = "regex"
						}
					})
					// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
					iconButton("trash-bin-minimalistic", tr("Delete masking rule")).OnClick(func() {
						a.state.Settings.Privacy.Rules = slices.Delete(slices.Clone(a.state.Settings.Privacy.Rules), index, index+1)
						draft.Editing, draft.Pattern = -1, ""
						a.saveSettings()
					})
				})
			}
			ui.Column().Key("privacy-rule-new").Style(s.Width(s.Fill), s.Gap(8), s.Padding(12)).Children(func() {
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				designsystem.TextInput(c.Key("privacy-rule-kind"), &draft.Kind).FillWidth().Label(tr("Rule kind")).Placeholder("CUSTOM")
				shown := tr(map[string]string{"prefix": "Prefix", "regex": "Regular expression"}[draft.Mode])
				sel := designsystem.Select(c.Key("privacy-rule-mode"), &draft.Mode)
				sel.Trigger.Label(tr("Rule matching")).Value(shown).Children(func() { ui.Text(shown) })
				sel.Popup(func(panel ui.Element) {
					designsystem.SelectPopup(panel).Children(func() {
						for _, option := range []settingOption{{"prefix", "Prefix"}, {"regex", "Regular expression"}} {
							designsystem.SelectItem(sel.Item(option.value)).Children(func() { ui.Text(tr(option.label)) })
						}
					})
				})
				designsystem.TextInput(c.Key("privacy-rule-pattern"), &draft.Pattern).FillWidth().Label(tr("Rule pattern")).Placeholder(tr("Prefix or regular expression"))
				label := "Add masking rule"
				if draft.Editing >= 0 {
					label = "Update masking rule"
					textButton(tr("Cancel")).OnClick(func() { draft.Editing, draft.Pattern = -1, "" })
				}
				// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
				textButton(tr(label)).Disabled(strings.TrimSpace(draft.Pattern) == "").OnClick(func() {
					rule := redact.Rule{Kind: draft.Kind}
					if draft.Mode == "prefix" {
						rule.Prefix = draft.Pattern
					} else {
						rule.Regex = draft.Pattern
					}
					next := slices.Clone(a.state.Settings.Privacy.Rules)
					if draft.Editing >= 0 && draft.Editing < len(next) {
						next[draft.Editing] = rule
					} else {
						next = append(next, rule)
					}
					rules, err := redact.CheckRules(next)
					if err != nil {
						a.notification(toastError, err.Error())
						return
					}
					a.state.Settings.Privacy.Rules = rules
					draft.Pattern, draft.Editing = "", -1
					a.saveSettings()
				})
			})
		})
	})
}

func (a *App) privacyActions() {
	sectionTitle(tr("Detection actions"))
	// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(tr("Mask restores values in replies. Warn sends original values and shows a warning. Block stops the entire request.")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
	kinds := []string{"TERM", "CUSTOM"}
	for _, kind := range redact.BuiltInKinds() {
		if !slices.Contains(kinds, kind) {
			kinds = append(kinds, kind)
		}
	}
	for _, rule := range a.state.Settings.Privacy.Rules {
		if !slices.Contains(kinds, rule.Kind) {
			kinds = append(kinds, rule.Kind)
		}
	}
	a.settingsCard(func() {
		for _, kind := range kinds {
			a.settingsDataRow(kind, "", func() {
				owner := ui.Box().Key("privacy-action-state-" + kind)
				// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
				action := ui.Local(owner, "value", func() string {
					if value := a.state.Settings.Privacy.Actions[kind]; value != "" {
						return value
					}
					return "mask"
				})
				owner.Children(func() {
					a.settingsChoice(kind, action, []settingOption{{"mask", "Mask"}, {"warn", "Warn"}, {"block", "Block"}}, func() {
						if a.state.Settings.Privacy.Actions == nil {
							a.state.Settings.Privacy.Actions = map[string]string{}
						}
						a.state.Settings.Privacy.Actions[kind] = *action
					})
				})
			})
		}
	})
}

func (a *App) privacyLocalModels() {
	p := &a.state.Settings.Privacy
	sectionTitle(tr("Local model detection"))
	// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(tr("Optional local models detect names, addresses and secrets beyond rules. Download a model first; inference stays on this host.")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
	a.settingsCard(func() {
		a.settingsRow("Find with a local model", "If enabled detection fails, the request is blocked.", func() {
			a.settingsToggle("Find with a local model", &p.LocalModel)
		})
		line()
		a.settingsRow("Local privacy model", "", func() {
			const local = "local-privacy"
			a.renderSettingsModelPicker(p.ModelName, 200, settingsModelPicker{
				label: tr("Choose ") + tr("Local privacy model"), optionLabel: tr("Local privacy model"),
				providers: []contracts.Provider{{ID: local, Name: tr("Local models")}},
				models: []contracts.Model{
					{ID: "", ProviderID: local, Label: tr("AstrLink Guard (default)")},
					{ID: pii.AstrLinkGuard, ProviderID: local, Label: "AstrLink Guard"},
					{ID: pii.PrivacyFilter, ProviderID: local, Label: "Privacy Filter"},
				},
				selectID: func(id string) { p.ModelName = id; a.saveSettings() },
			})
		})
		line()
		a.settingsRow("Detection confidence", "Only findings at or above this score are masked.", func() {
			owner := ui.Box().Key("privacy-confidence-" + p.ModelName)
			// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
			value := ui.Local(owner, "value", func() string {
				return fmt.Sprintf("%.2f", pii.Threshold(p.ModelScores, pii.Of(p.ModelName)))
			})
			owner.Children(func() {
				a.settingsChoice("Detection confidence", value, []settingOption{{"0.50", "50%"}, {"0.60", "60%"}, {"0.70", "70%"}, {"0.80", "80%"}, {"0.90", "90%"}, {"0.95", "95%"}, {"0.99", "99%"}}, func() {
					if p.ModelScores == nil {
						p.ModelScores = map[string]float64{}
					}
					var score float64
					_, _ = fmt.Sscan(*value, &score)
					p.ModelScores[pii.Of(p.ModelName).ID()] = score
				})
			})
		})
		for _, status := range a.state.PrivacyModels {
			status := status
			name := "AstrLink Guard"
			if status.Model == pii.PrivacyFilter {
				name = "Privacy Filter"
			}
			state := tr("Not downloaded")
			if status.Installed {
				state = tr("Downloaded")
			}
			if !status.Supported {
				state = tr("Unavailable on this host")
			}
			if status.Downloading {
				state = fmt.Sprintf("%s %.1f / %.1f MB", tr("Downloading"), float64(status.Done)/1e6, float64(status.Total)/1e6)
			}
			if status.Error != "" {
				state += ", " + status.Error
			}
			line()
			a.settingsDataRow(name, fmt.Sprintf("%.1f MB, %s", float64(status.Size)/1e6, state), func() {
				if status.Downloading {
					// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
					textButton(tr("Cancel download")).OnClick(func() {
						a.dispatch(contracts.Command{Kind: "privacy.model.cancel", ID: status.Model})
					})
				} else if status.Installed {
					// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
					textButton(tr("Remove")).Disabled(p.Enabled && p.LocalModel && pii.Of(p.ModelName).ID() == status.Model).OnClick(func() {
						a.dispatch(contracts.Command{Kind: "privacy.model.remove", ID: status.Model})
					})
				} else {
					// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
					textButton(tr("Download model")).Disabled(!status.Supported).OnClick(func() {
						a.dispatch(contracts.Command{Kind: "privacy.model.download", ID: status.Model})
					})
				}
			})
		}
	})
}
