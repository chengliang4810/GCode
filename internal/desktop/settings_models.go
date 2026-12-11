package desktop

import (
	"context"
	"crypto/rand"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/model"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type modelSettingsState struct {
	selected                              string
	providerRevision                      *ui.Signal[uint64]
	modelNew                              bool
	metadataVisible                       *ui.Signal[bool]
	metadataRevision                      *ui.Signal[uint64]
	providerID, originalID                string
	draft                                 runtimeModelDraft
	errorText, pendingKey, pendingCommand string
	inlineID                              string
	inlineSource                          model.Provider
	inlineDirty, inlineSaving, showKey    bool
	revealedKey                           string
	keyLoading                            bool
	keyRequest                            uint64
	inlineError, inlinePendingKey         string
	inlinePending                         *contracts.ProviderInput
	inlineRevision, pendingRevision       uint64
	inlineSaveRequested                   bool
	nextSelection                         string
	nextSection                           string
	nextRoute                             string
	addAfterSave                          bool
	reorderPendingKey, reorderError       string
	fetchVisible                          *ui.Signal[bool]
	fetchRevision                         *ui.Signal[uint64]
	fetchSelection                        *ui.Signal[uint64]
	fetchSeen                             string
	fetchRows                             []fetchedModelRow
	fetchLoading, fetchMetadataLoading    bool
	fetchError, fetchValidation           string
	fetchRequest                          uint64
	fetchCancel                           context.CancelFunc
	logoOpen, logoLoading                 bool
	logoVisible                           *ui.Signal[bool]
	logoError                             string
	logoRequest                           uint64
	logoCancel                            context.CancelFunc
}

func (s *modelSettingsState) providerUpdates() *ui.Signal[uint64] {
	if s.providerRevision == nil {
		s.providerRevision = ui.NewSignal(uint64(0))
	}
	return s.providerRevision
}

func (s *modelSettingsState) refreshProviders() {
	if s.providerRevision != nil {
		s.providerRevision.Update(func(revision uint64) uint64 { return revision + 1 })
	}
}

func (a *App) reconcileProviderSelection() {
	state := &a.modelsUI
	if (state.inlineSaving || state.inlineDirty) && state.inlineID == state.selected {
		return
	}
	if slices.ContainsFunc(a.state.CustomProviders, func(p contracts.ProviderConfiguration) bool {
		return p.Provider.ID == state.selected
	}) {
		return
	}
	state.selected = ""
	if len(a.state.CustomProviders) > 0 {
		state.selected = a.state.CustomProviders[0].Provider.ID
	}
}

func (a *App) customProviderSettings() {
	c := ui.Current()
	a.reconcileProviderSelection()
	revision := a.modelsUI.providerUpdates()
	busy := func() bool { revision.Get(); return a.modelSettingsBusy() }
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.Justify(s.End), s.Margin(8, 0, 0, 0)).Children(func() {
		// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
		iconButton("refresh", tr("Refresh providers")).Style(s.NoShrink(true)).
			OnClick(func() { a.dispatch(contracts.Command{Kind: "providers.refresh"}) })
		// TODO(mygo 1.0): buttonWithIcon no longer takes a context: give the key to the element it makes with .Key
		buttonWithIcon(tr("Import provider"), "document", designsystem.ButtonSecondary).Style(s.NoShrink(true)).
			Disabled(busy).OnClick(a.openProviderImport)
		// TODO(mygo 1.0): buttonWithIcon no longer takes a context: give the key to the element it makes with .Key
		buttonWithIcon(tr("Add provider"), "plus", designsystem.ButtonPrimary).Style(s.NoShrink(true)).
			Disabled(busy).OnClick(a.addCustomProvider)
	})
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	ui.DynamicOn(func() string { revision.Get(); return a.modelsUI.reorderError }, func(message string) {
		if message != "" {
			ui.Text(message).Style(s.Width(s.Fill), s.TextColor(a.palette.Readable(a.palette.Danger)))
		}
	})
	viewport := c.Size()
	// TODO(mygo 1.0): .Background(a.palette.Card) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Key("model-settings-columns").Style(s.Width(s.Fill), s.Align(s.Stretch), s.MinHeight(func() float32 { return max(420, viewport.Get().Height-280) }), s.Radius(12), s.Background(a.palette.Card), s.BorderWidth(1), s.BorderColor(a.palette.Border), s.Margin(4, 0, 0, 0)).Children(func() {
		ui.Column().Key("model-provider-list").Style(s.Basis(s.Percent(27)), s.MinWidth(184), s.NoShrink(true), s.Padding(12, 8), s.Gap(4), s.Justify(s.Start)).Children(func() {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Custom providers")).Style(s.TextColor(a.palette.Muted), s.FontSize(design.TextSize(design.TextBase)), s.Margin(2, 8, 8, 8))
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			ui.For(func() []contracts.ProviderConfiguration { revision.Get(); return a.state.CustomProviders },
				func(config contracts.ProviderConfiguration) string { return config.Provider.ID }, func(config contracts.ProviderConfiguration) {
					provider := config.Provider
					row := ui.Row().Key(provider.ID).Style(s.Width(s.Fill), s.Gap(2), s.Align(s.Center)).
						Label(tr("Provider row") + " " + provider.ID).Disabled(func() bool {
						revision.Get()
						return a.modelsUI.reorderPendingKey != ""
					})
					row.Children(func() {
						// TODO(mygo 1.0): controlNavButton no longer takes a context: give the key to the element it makes with .Key
						button := controlNavButton(tr("Select provider")+" "+provider.Name, func() bool {
							revision.Get()
							return a.modelsUI.selected == provider.ID
						}).Style(s.Grow(1), s.MinWidth(0))
						button.Children(func() {
							providerLogo(provider.Logo, 16)
							ui.Text(provider.Name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontWeight(500)).TruncateMiddle().TooltipTruncated()
							color, status := a.palette.Success, "Configured"
							if provider.Disabled {
								color, status = a.palette.Muted, "Disabled"
							} else if !provider.Ready() {
								color, status = a.palette.Warning, "Needs configuration"
							}
							// TODO(mygo 1.0): .Background(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Box().Style(s.Width(7), s.Height(7), s.NoShrink(true), s.Radius(4), s.Background(color)).Tooltip(tr(status))
						}).OnClick(func() {
							if a.modelsUI.inlineSaving {
								a.modelsUI.nextSelection = provider.ID
								return
							}
							if a.modelsUI.inlineDirty {
								a.modelsUI.nextSelection = provider.ID
								if !a.saveInlineProvider() {
									a.modelsUI.nextSelection = ""
								}
								return
							}
							a.modelsUI.selected = provider.ID
							a.modelsUI.refreshProviders()
						})
					})
					a.providerReorderTarget(row, "", provider.ID)
				})
		})
		// TODO(mygo 1.0): .BorderColor(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Key("model-provider-detail").Style(s.Grow(1), s.MinWidth(0), s.Padding(24), s.Gap(16), s.Justify(s.Start), s.BorderColor(a.palette.Border), s.BorderWidth(0, 0, 0, 1)).Children(func() {
			type providerDetail struct {
				config          contracts.ProviderConfiguration
				pending, saving bool
			}
			detail := ui.NewMemoFunc(func() providerDetail {
				revision.Get()
				for _, config := range a.state.CustomProviders {
					if config.Provider.ID == a.modelsUI.selected {
						return providerDetail{config: config}
					}
				}
				if (a.modelsUI.inlineSaving || a.modelsUI.inlineDirty) && a.modelsUI.inlineID == a.modelsUI.selected {
					return providerDetail{config: contracts.ProviderConfiguration{Provider: a.runtimeUI.provider}, pending: true, saving: a.modelsUI.inlineSaving}
				}
				return providerDetail{}
			}, func(a, b providerDetail) bool { return reflect.DeepEqual(a, b) })
			ui.Dynamic(func() {
				current := detail.Get()
				switch {
				case current.saving:
					ui.Text(tr("Saving…")).Style(s.TextColor(a.palette.Muted))
				case current.config.Provider.ID != "":
					if !current.pending {
						a.syncInlineProvider(current.config)
					}
					a.customProviderDetail(current.config)
				default:
					ui.Text(tr("Add your provider to start a conversation.")).Style(s.TextColor(a.palette.Muted))
				}
			})
		})
	})
	a.modelMetadataDialog()
	a.modelFetchDialog()
	a.providerLogoDialog()
	a.providerImportDialog()
	a.providerExportDialog()
}

func (a *App) syncInlineProvider(config contracts.ProviderConfiguration) {
	state := &a.modelsUI
	if state.inlineID == config.Provider.ID && (state.inlineDirty || state.inlineSaving || reflect.DeepEqual(state.inlineSource, config.Provider)) {
		return
	}
	if state.inlineID != config.Provider.ID {
		state.inlineID, state.inlineError, state.showKey = config.Provider.ID, "", false
		state.inlineDirty, state.inlineSaving = false, false
		state.inlineSaveRequested = false
		state.revealedKey, state.keyLoading = "", false
		state.keyRequest++
		a.dismissModelFetch()
		a.dismissProviderLogo()
		state.fetchSeen = ""
		a.runtimeUI.key = ""
	}
	a.runtimeUI.provider = model.CloneProvider(config.Provider)
	state.inlineSource = model.CloneProvider(config.Provider)
}

func (a *App) markInlineProviderDirty() {
	a.modelsUI.inlineDirty = true
	a.modelsUI.inlineRevision++
	a.modelsUI.inlineError = ""
}

func (a *App) inlineProviderBlur(id string, focused bool) {
	state := &a.modelsUI
	if focused || state.inlineID != id || !state.inlineDirty {
		return
	}
	state.inlineSaveRequested = true
	a.flushInlineProviderSave()
}

func (a *App) flushInlineProviderSave() {
	state := &a.modelsUI
	if state.inlineSaveRequested && state.inlineDirty && state.inlineError == "" && !a.modelSettingsBusy() {
		a.saveInlineProvider()
	}
}

func (a *App) toggleProviderKey() {
	state := &a.modelsUI
	defer state.refreshProviders()
	if state.showKey {
		state.showKey, state.revealedKey = false, ""
		return
	}
	if a.runtimeUI.key != "" {
		state.showKey = true
		return
	}
	service, ok := a.service.(contracts.ProviderKeyService)
	if !ok {
		state.inlineError = a.t("Provider API key unavailable")
		return
	}
	id, revision := state.inlineID, state.inlineRevision
	state.keyRequest++
	request := state.keyRequest
	state.keyLoading, state.inlineError = true, ""
	a.backgroundTask(func() func() {
		key, err := service.RevealProviderKey(a.ctx, id)
		return func() {
			if state.keyRequest != request || state.inlineID != id || state.selected != id {
				return
			}
			defer state.refreshProviders()
			state.keyLoading = false
			if state.inlineRevision != revision {
				return
			}
			if err != nil {
				state.inlineError = err.Error()
				return
			}
			state.revealedKey, state.showKey = key, true
		}
	})
}

func (a *App) customProviderDetail(config contracts.ProviderConfiguration) {
	provider := config.Provider
	state := &a.modelsUI
	revision := state.providerUpdates()
	blur := func(focused bool) { a.inlineProviderBlur(provider.ID, focused) }
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
		// TODO(mygo 1.0): controlProviderLogoButton no longer takes a context: give the key to the element it makes with .Key
		controlProviderLogoButton(tr("Choose provider logo")).
			Disabled(a.modelSettingsBusy()).Children(func() {
			providerLogo(a.runtimeUI.provider.Logo, 19)
		}).OnClick(a.openProviderLogo)
		name := designsystem.TextInput(&a.runtimeUI.provider.Name)
		name.Key("custom-provider-name").Style(s.Grow(1), s.MinWidth(0)).
			Label(tr("Provider name")).OnFocus(blur).OnChange(a.markInlineProviderDirty)
		enabled := !provider.Disabled
		// TODO(mygo 1.0): controlSwitch no longer takes a context: give the key to the element it makes with .Key
		a.controlSwitch(&enabled, tr("Enable provider")+" "+provider.Name, a.modelSettingsBusy(), func(value bool) {
			provider.Disabled = !value
			a.saveProviderSettings(provider)
		})
		// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
		iconButton("more-horizontal", tr("Provider actions")).
			Disabled(a.modelSettingsBusy()).Menu(func(menu *ui.Menu) {
			menu.Item(tr("Remove provider")).OnClick(func() {
				a.confirmSettingsRemoval("provider", provider.ID, provider.Name)
			})
			menu.Item(tr("Export provider")).OnClick(func() {
				a.exportProvider(provider.ID)
			})
		})
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("Base URL")).Style(s.TextColor(a.palette.Muted), s.FontSize(design.TextSize(design.TextBase)))
		input := designsystem.TextInput(&a.runtimeUI.provider.BaseURL).Placeholder("https://api.example.com")
		input.Key("custom-provider-url").Style(s.Width(s.Fill), s.MinWidth(0)).
			Label(tr("Provider Base URL")).OnFocus(blur).OnChange(a.markInlineProviderDirty)
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("API format")).Style(s.TextColor(a.palette.Muted), s.FontSize(design.TextSize(design.TextBase)))
		// TODO(mygo 1.0): controlMenuButton no longer takes a context: give the key to the element it makes with .Key
		controlMenuButton(protocolEndpointLabel(a.runtimeUI.provider.Protocol), func(menu *ui.Menu) {
			for _, protocol := range []model.Protocol{model.Chat, model.Responses, model.Messages} {
				// TODO(mygo 1.0): this handler changes a.runtimeUI.provider.Protocol, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				menu.Item(protocolEndpointLabel(protocol)).Checked(a.runtimeUI.provider.Protocol == protocol).OnClick(func() {
					a.runtimeUI.provider.Protocol = protocol
					a.markInlineProviderDirty()
					a.saveInlineProvider()
				})
			}
		}).Style(s.Width(s.Fill)).Label(tr("Provider API format")).Disabled(a.modelSettingsBusy())
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("API Key")).Style(s.TextColor(a.palette.Muted), s.FontSize(design.TextSize(design.TextBase)))
		placeholder := tr("Enter API Key")
		if config.HasAPIKey {
			placeholder = "••••••••••••••••"
		}
		displayedKey := func() string {
			if state.showKey && a.runtimeUI.key == "" {
				return state.revealedKey
			}
			return a.runtimeUI.key
		}
		key := ui.NewSignal(displayedKey())
		ui.Watch(revision.Get, func(_, _ uint64) { key.Set(displayedKey()) })
		controlSecretInputSignal(key, func() bool { revision.Get(); return state.showKey }, func() bool {
			revision.Get()
			return !state.keyLoading && (config.HasAPIKey || key.Get() != "" || state.showKey)
		}, func(input *ui.TextInputElement) {
			input.Placeholder(placeholder).Label(tr("API key")).OnFocus(blur).
				OnChange(func() {
					a.runtimeUI.key = key.Peek()
					state.revealedKey = ""
					a.markInlineProviderDirty()
				})
		}, a.toggleProviderKey)
	})
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	ui.DynamicOn(func() string { revision.Get(); return state.inlineError }, func(message string) {
		if message != "" {
			ui.Text(message).Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Readable(a.palette.Danger)))
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Model list")).Style(s.Grow(1), s.TextColor(a.palette.Muted), s.FontSize(design.TextSize(design.TextBase)))
			fetching := config.ModelFetch != nil && config.ModelFetch.State == "fetching"
			// TODO(mygo 1.0): buttonWithIcon no longer takes a context: give the key to the element it makes with .Key
			buttonWithIcon(tr("Fetch models"), "list", designsystem.ButtonSecondary).
				Disabled(a.modelSettingsBusy() || fetching).
				OnClick(func() { a.fetchProviderModels(provider.ID) })
			// TODO(mygo 1.0): buttonWithIcon no longer takes a context: give the key to the element it makes with .Key
			buttonWithIcon(tr("Add model"), "plus", designsystem.ButtonPrimary).
				Disabled(a.modelSettingsBusy()).OnClick(func() { a.openSavedModel(provider.ID, "") })
		})
		if len(provider.Models) == 0 {
			// TODO(mygo 1.0): .Border(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Key("model-empty-state").Style(s.Width(s.Fill), s.MinHeight(48), s.Padding(12, 16), s.Gap(9), s.Align(s.Center), s.Radius(8), s.BorderWidth(1), s.BorderColor(a.palette.Border), s.BorderStyle(s.Dashed), s.TextColor(a.palette.Muted)).Children(func() {
				icon("info-circle", 15)
				ui.Text(tr("No models configured. Add a model to use this provider in chat.")).Style(s.Grow(1), s.MinWidth(0), s.FontSize(design.TextSize(design.TextBase)))
			})
		}
		for i, candidate := range provider.Models {
			a.configuredModelRow(config, i, candidate)
		}
	})

}

func (a *App) configuredModelRow(config contracts.ProviderConfiguration, index int, candidate model.Model) {
	provider := config.Provider
	// TODO(mygo 1.0): .BorderColor(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Column().Key("configured-model-"+candidate.ID).Style(s.Width(s.Fill), s.Padding(10, 0), s.Gap(5), s.BorderColor(a.palette.Border), s.BorderWidth(0, 0, 1, 0)).Label(tr("Model row") + " " + candidate.ID)
	row.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(5), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(5), s.Align(s.Center)).Children(func() {
				ui.Text(candidate.ID).Style(s.Shrink(1), s.MinWidth(0), s.SingleLine(true), s.FontWeight(500))
				if label := modelContextBadge(candidate.ContextWindow); label != "" {
					controlResourceBadge(label).Style(s.NoShrink(true))
				}
				if slices.Contains(candidate.InputTypes, "image") {
					controlResourceBadge(tr("Vision")).Style(s.NoShrink(true))
				}
			})
			// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
			iconButton("action-test", tr("Test model")+" "+candidate.ID).
				Disabled(a.modelSettingsBusy() || !provider.Ready() || candidate.Disabled || modelCheckRunning(config, provider.ID+"/"+candidate.ID)).
				OnClick(func() { a.dispatch(contracts.Command{Kind: "provider.test", ID: provider.ID + "/" + candidate.ID}) })
			// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
			iconButton("pen", tr("Edit model")+" "+candidate.ID).
				Disabled(a.modelSettingsBusy()).OnClick(func() { a.openSavedModel(provider.ID, candidate.ID) })
			// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
			iconButton("trash-bin-minimalistic", tr("Remove model")+" "+candidate.ID).
				Disabled(a.modelSettingsBusy()).OnClick(func() {
				updated := model.CloneProvider(provider)
				updated.Models = slices.Delete(updated.Models, index, index+1)
				a.saveProviderSettings(updated)
			})
		})
		for _, check := range config.ModelChecks {
			if check.ModelID != provider.ID+"/"+candidate.ID {
				continue
			}
			text, color := tr("Testing model…"), a.palette.Muted
			if check.State == "ready" {
				text = tr("Connection successful")
			} else if check.State == "error" {
				text, color = check.Error, a.palette.Danger
			}
			// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(text).Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(color))
		}
	})
	a.providerReorderTarget(row, provider.ID, candidate.ID)
}

func modelContextBadge(tokens int) string {
	switch {
	case tokens <= 0:
		return ""
	case tokens >= 1_000_000:
		return "1M"
	default:
		return strconv.Itoa(max(1, tokens/1_000)) + "K"
	}
}

type settingsReorderDrag struct{ ProviderID, SourceID string }

func (a *App) modelSettingsBusy() bool {
	return a.modelsUI.inlineSaving || a.modelsUI.reorderPendingKey != ""
}

// providerReorderTarget makes the whole row draggable and reports a typed
// drop, the same drag the sidebar gives its conversation rows.
func (a *App) providerReorderTarget(row ui.Element, providerID, targetID string) {
	row = controlReorderRow(row, settingsReorderDrag{ProviderID: providerID, SourceID: targetID}, a.modelSettingsBusy())
	controlReorderTarget(row, func(value settingsReorderDrag) bool {
		return !a.modelSettingsBusy() && value.ProviderID == providerID && value.SourceID != targetID
	}, func(dragged settingsReorderDrag, after bool) {
		kind := "provider.reorder"
		if providerID != "" {
			kind = "provider.models.reorder"
		}
		a.modelsUI.reorderPendingKey, a.modelsUI.reorderError = "reorder-"+rand.Text(), ""
		a.dispatch(contracts.Command{Kind: kind, ID: a.modelsUI.reorderPendingKey, Reorder: &contracts.ReorderInput{
			ProviderID: providerID, SourceID: dragged.SourceID, TargetID: targetID, After: after,
		}})
	})
}

func modelCheckRunning(provider contracts.ProviderConfiguration, id string) bool {
	for _, check := range provider.ModelChecks {
		if check.ModelID == id {
			return check.State == "testing"
		}
	}
	return false
}

func (a *App) addCustomProvider() {
	if a.modelsUI.inlineSaving {
		a.modelsUI.addAfterSave = true
		return
	}
	if a.modelsUI.inlineDirty {
		a.modelsUI.addAfterSave = true
		if !a.saveInlineProvider() {
			a.modelsUI.addAfterSave = false
		}
		return
	}
	name := a.t("New provider")
	for n := 2; slices.ContainsFunc(a.state.CustomProviders, func(p contracts.ProviderConfiguration) bool { return p.Provider.Name == name }); n++ {
		name = fmt.Sprintf(a.t("New provider %d"), n)
	}
	provider := model.Provider{ID: "provider-" + rand.Text(), Name: name, Protocol: model.Chat}
	a.modelsUI.selected = provider.ID
	a.modelsUI.inlineID = provider.ID
	a.modelsUI.showKey, a.modelsUI.revealedKey, a.modelsUI.keyLoading = false, "", false
	a.modelsUI.keyRequest++
	a.runtimeUI.provider, a.runtimeUI.key = provider, ""
	a.markInlineProviderDirty()
	a.saveInlineProvider()
}

func (a *App) saveInlineProvider() bool {
	if a.modelsUI.inlineSaving {
		return false
	}
	if !a.modelsUI.inlineDirty {
		return true
	}
	a.modelsUI.inlineSaveRequested = false
	provider := model.CloneProvider(a.runtimeUI.provider)
	for _, config := range a.state.CustomProviders {
		if config.Provider.ID == provider.ID {
			provider.Models, provider.Disabled = model.CloneProvider(config.Provider).Models, config.Provider.Disabled
			break
		}
	}
	return a.submitProviderSettings(provider)
}

func (a *App) saveProviderSettings(provider model.Provider) {
	if a.modelsUI.inlineSaving {
		return
	}
	a.submitProviderSettings(provider)
}

func (a *App) submitProviderSettings(provider model.Provider) bool {
	if a.modelsUI.reorderPendingKey != "" {
		return false
	}
	state := &a.modelsUI
	if state.inlineID == provider.ID && state.inlineDirty {
		provider.Name, provider.BaseURL, provider.Protocol = a.runtimeUI.provider.Name, a.runtimeUI.provider.BaseURL, a.runtimeUI.provider.Protocol
		provider.Logo = a.runtimeUI.provider.Logo
	}
	provider.Name, provider.BaseURL = strings.TrimSpace(provider.Name), strings.TrimSpace(provider.BaseURL)
	provider.APIKey = ""
	if state.inlineID == provider.ID {
		provider.APIKey = a.runtimeUI.key
	}
	if err := provider.Validate(); err != nil {
		state.inlineError = err.Error()
		state.refreshProviders()
		return false
	}
	input := &contracts.ProviderInput{Provider: provider, PreserveKey: provider.APIKey == ""}
	state.inlinePending, state.inlinePendingKey = input, "provider-save-"+rand.Text()
	state.inlineSaving, state.pendingRevision = true, state.inlineRevision
	state.refreshProviders()
	if state.pendingKey != "" && state.pendingKey == state.draft.key && state.providerID == provider.ID {
		state.pendingCommand = state.inlinePendingKey
	}
	a.dispatch(contracts.Command{Kind: "provider.save", ID: state.inlinePendingKey, Provider: input})
	return true
}

func (a *App) modelSettingsCommandFinished(command contracts.Command, err error) {
	if command.Kind == "provider.reorder" || command.Kind == "provider.models.reorder" {
		if command.ID != "" && command.ID == a.modelsUI.reorderPendingKey {
			a.modelsUI.reorderPendingKey = ""
			if err != nil {
				a.modelsUI.reorderError = err.Error()
			}
			a.modelsUI.refreshProviders()
		}
		return
	}
	if command.Kind == "provider.models.fetch" {
		if err != nil {
			a.modelsUI.fetchLoading = false
			a.modelsUI.fetchError = err.Error()
			a.modelsUI.refreshFetch()
		}
		return
	}
	if command.Kind != "provider.save" || command.Provider == nil {
		return
	}
	state := &a.modelsUI
	if state.pendingCommand == command.ID && state.pendingKey != "" && state.pendingKey == state.draft.key && state.providerID == command.Provider.Provider.ID {
		state.pendingKey, state.pendingCommand = "", ""
		if err != nil {
			state.errorText = err.Error()
			state.metadataVisibility().Set(true)
			state.refreshMetadata()
		}
	}
	if command.ID == "" || command.ID != state.inlinePendingKey {
		return
	}
	defer state.refreshProviders()
	state.inlineSaving, state.inlinePendingKey, state.inlinePending = false, "", nil
	if state.inlineID != command.Provider.Provider.ID {
		return
	}
	if err != nil {
		state.inlineDirty, state.inlineError = true, err.Error()
		state.nextSelection = ""
		state.nextSection = ""
		state.nextRoute = ""
		state.addAfterSave = false
		return
	}
	if state.inlineRevision == state.pendingRevision {
		state.inlineDirty, state.inlineError = false, ""
		a.runtimeUI.key = ""
		state.showKey, state.revealedKey, state.keyLoading = false, "", false
		state.keyRequest++
		if state.nextSelection != "" {
			state.selected, state.nextSelection = state.nextSelection, ""
		}
		if state.nextSection != "" {
			section := state.nextSection
			state.nextSection = ""
			a.selectSettingsSection(section)
		}
		if state.nextRoute != "" {
			route := state.nextRoute
			state.nextRoute = ""
			a.OpenRoute(route)
		}
		if state.addAfterSave {
			state.addAfterSave = false
			a.addCustomProvider()
		}
	}
	a.flushInlineProviderSave()
}

func protocolEndpointLabel(protocol model.Protocol) string {
	switch protocol {
	case model.Responses:
		return "OpenAI Responses (/v1/responses)"
	case model.Messages:
		return "Anthropic Messages (/v1/messages)"
	default:
		return "OpenAI Chat Completions (/v1/chat/completions)"
	}
}

func (a *App) openSavedModel(providerID, modelID string) {
	state := &a.modelsUI
	for _, config := range a.state.CustomProviders {
		if config.Provider.ID != providerID {
			continue
		}
		a.cancelModelMetadataLookup()
		state.modelNew = modelID == ""
		state.providerID, state.originalID = providerID, modelID
		state.errorText, state.pendingKey, state.pendingCommand = "", "", ""
		state.draft = draftRuntimeModel(model.Model{ContextWindow: 200000, MaxOutput: 12800, InputTypes: []string{"text"}})
		for _, m := range config.Provider.Models {
			if m.ID == modelID {
				state.draft = draftRuntimeModel(m)
				state.draft.model.ReasoningLevels = slices.Clone(m.ReasoningLevels)
				state.draft.model.InputTypes = slices.Clone(m.InputTypes)
				break
			}
		}
		state.refreshMetadata()
		state.metadataVisibility().Set(true)
		return
	}
}

func (a *App) modelMetadataDialog() {
	state := &a.modelsUI
	visible := state.metadataVisibility()
	revision := state.metadataUpdates()
	title := func() string {
		revision.Get()
		if state.modelNew {
			return tr("Add model")
		}
		return tr("Edit model")
	}
	errorText := func() string {
		revision.Get()
		return state.errorText
	}
	ui.Watch(visible.Get, func(shown, _ bool) {
		if !shown {
			a.cancelModelMetadataLookup()
		}
	})
	a.drawSettingsDialogContent("model-metadata-dialog", title, visible, 680, func() bool { return false }, errorText, a.modelMetadataFields, func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Reset form")).OnClick(func() {
				a.cancelModelMetadataLookup()
				state.draft = draftRuntimeModel(model.Model{ID: state.originalID, ContextWindow: 200000, MaxOutput: 12800, InputTypes: []string{"text"}})
				a.lookupModelMetadata()
			})
			ui.Spacer().Style(s.Grow(1))
			textButton(tr("Cancel")).OnClick(func() { visible.Set(false) })
			// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
			primaryButton(tr("Save")).Label(tr("Save model")).Disabled(func() bool {
				revision.Get()
				return a.modelSettingsBusy() || state.draft.loading
			}).OnClick(a.saveModelMetadata)
		})
	})
}

func (a *App) saveModelMetadata() {
	state := &a.modelsUI
	defer state.refreshMetadata()
	if state.inlineSaving {
		return
	}
	draft := state.draft
	context, contextErr := parseTokenLimit(draft.context)
	output, outputErr := parseTokenLimit(draft.output)
	if contextErr != "" || outputErr != "" {
		state.errorText = a.t("Token limits must be nonnegative integers")
		return
	}
	draft.model.ID = strings.TrimSpace(draft.model.ID)
	draft.model.ContextWindow, draft.model.MaxOutput = context, output
	for _, config := range a.state.CustomProviders {
		if config.Provider.ID != state.providerID {
			continue
		}
		provider := model.CloneProvider(config.Provider)
		if state.modelNew {
			provider.Models = append(provider.Models, draft.model)
		} else {
			index := slices.IndexFunc(provider.Models, func(m model.Model) bool { return m.ID == state.originalID })
			if index < 0 {
				state.errorText = a.t("The model changed; reopen the editor.")
				return
			}
			provider.Models[index] = draft.model
		}
		state.pendingKey = state.draft.key
		state.metadataVisibility().Set(false)
		if !a.submitProviderSettings(provider) {
			state.metadataVisibility().Set(true)
			state.pendingKey = ""
			state.errorText = state.inlineError
		}
		return
	}
	state.errorText = a.t("The provider no longer exists.")
}

func parseTokenLimit(value string) (int, string) {
	if strings.TrimSpace(value) == "" {
		return 0, ""
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 {
		return 0, "Token limits must be nonnegative integers"
	}
	return n, ""
}
