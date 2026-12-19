package desktop

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/model"
	"gcode/internal/reorder"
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
	inlineBase                            model.Provider
	inlineVersion, metadataVersion        uint64
	inlineHasKey                          bool
	inlineConflict                        bool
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
	fetchVersion                          uint64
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
		iconButton("refresh", tr("Refresh providers")).Key("refresh-providers").Style(s.NoShrink(true)).
			OnClick(func() { a.dispatch(contracts.RefreshModelCatalog{}) })
		buttonWithIcon(tr("Import provider"), "document", designsystem.ButtonSecondary).Key("import-provider").Style(s.NoShrink(true)).
			Disabled(busy).OnClick(a.openProviderImport)
		buttonWithIcon(tr("Add provider"), "plus", designsystem.ButtonPrimary).Key("add-provider").Style(s.NoShrink(true)).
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
						button := controlNavButton(tr("Select provider")+" "+provider.Name, func() bool {
							revision.Get()
							return a.modelsUI.selected == provider.ID
						}).Key("select-provider:"+provider.ID).Style(s.Grow(1), s.MinWidth(0))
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
				config                    contracts.ProviderConfiguration
				pending, saving, conflict bool
			}
			detail := ui.NewMemoFunc(func() providerDetail {
				revision.Get()
				for _, config := range a.state.CustomProviders {
					if config.Provider.ID == a.modelsUI.selected {
						return providerDetail{config: config, conflict: a.modelsUI.inlineConflict}
					}
				}
				if (a.modelsUI.inlineSaving || a.modelsUI.inlineDirty) && a.modelsUI.inlineID == a.modelsUI.selected {
					return providerDetail{config: contracts.ProviderConfiguration{Provider: a.runtimeUI.provider}, pending: true, saving: a.modelsUI.inlineSaving, conflict: a.modelsUI.inlineConflict}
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
					a.customProviderDetail(current.config, busy)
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
	if state.inlineID == config.Provider.ID && (state.inlineDirty || state.inlineSaving ||
		state.inlineHasKey == config.HasAPIKey && reflect.DeepEqual(state.inlineBase, config.Provider)) {
		return
	}
	if state.inlineID != config.Provider.ID || state.inlineHasKey != config.HasAPIKey || state.inlineBase.KeyRevision != config.Provider.KeyRevision {
		state.inlineID, state.inlineError = config.Provider.ID, ""
		state.inlineDirty, state.inlineSaving, state.inlineConflict = false, false, false
		state.inlineSaveRequested = false
		state.resetKeyReveal()
		a.dismissModelFetch()
		a.dismissProviderLogo()
		state.fetchSeen = ""
		a.runtimeUI.key = ""
	}
	a.runtimeUI.provider = model.CloneProvider(config.Provider)
	state.setInlineBase(config.Provider, config.HasAPIKey)
}

func (s *modelSettingsState) setInlineBase(provider model.Provider, hasKey bool) {
	provider.APIKey = ""
	s.inlineBase, s.inlineHasKey = provider, hasKey
	s.inlineVersion = contracts.ProviderConfigurationVersion(provider, hasKey)
}

func (s *modelSettingsState) resetKeyReveal() {
	s.showKey, s.revealedKey, s.keyLoading = false, "", false
	s.keyRequest++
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
	id, finish := state.beginKeyReveal()
	a.backgroundTask(func() func() {
		key, err := service.RevealProviderKey(a.ctx, id)
		return func() { finish(key, err) }
	})
}

func (s *modelSettingsState) beginKeyReveal() (string, func(string, error)) {
	id, revision := s.inlineID, s.inlineRevision
	s.keyRequest++
	request := s.keyRequest
	s.keyLoading, s.inlineError = true, ""
	return id, func(key string, err error) {
		if s.keyRequest != request || s.inlineID != id || s.selected != id {
			return
		}
		defer s.refreshProviders()
		s.keyLoading = false
		if s.inlineRevision != revision {
			return
		}
		if err != nil {
			s.inlineError = err.Error()
			return
		}
		s.revealedKey, s.showKey = key, true
	}
}

func (a *App) customProviderDetail(config contracts.ProviderConfiguration, busy func() bool) {
	provider := config.Provider
	state := &a.modelsUI
	revision := state.providerUpdates()
	blur := func(focused bool) { a.inlineProviderBlur(provider.ID, focused) }
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
		controlProviderLogoButton(tr("Choose provider logo")).Key("provider-logo").
			Disabled(busy).Children(func() {
			providerLogo(a.runtimeUI.provider.Logo, 19)
		}).OnClick(a.openProviderLogo)
		name := designsystem.TextInput(&a.runtimeUI.provider.Name)
		name.Key("custom-provider-name").Style(s.Grow(1), s.MinWidth(0)).
			Label(tr("Provider name")).OnFocus(blur).OnChange(a.markInlineProviderDirty)
		ui.DynamicOn(busy, func(disabled bool) {
			enabled := !provider.Disabled
			a.controlSwitch(&enabled, tr("Enable provider")+" "+provider.Name, disabled, func(value bool) {
				provider.Disabled = !value
				a.saveProviderSettings(provider)
			}).Key("provider-enabled")
		})
		iconButton("more-horizontal", tr("Provider actions")).Key("provider-actions").
			Disabled(busy).Menu(func(menu *ui.Menu) {
			menu.Item(tr("Remove provider")).OnClick(func() {
				a.confirmProviderRemoval(provider.ID, provider.Name)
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
		controlMenuButton(protocolEndpointLabel(a.runtimeUI.provider.Protocol), func(menu *ui.Menu) {
			for _, protocol := range []model.Protocol{model.Chat, model.Responses, model.Messages} {
				// TODO(mygo 1.0): this handler changes a.runtimeUI.provider.Protocol, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				menu.Item(protocolEndpointLabel(protocol)).Checked(a.runtimeUI.provider.Protocol == protocol).OnClick(func() {
					a.runtimeUI.provider.Protocol = protocol
					a.markInlineProviderDirty()
					a.saveInlineProvider()
				})
			}
		}).Key("custom-provider-protocol").Style(s.Width(s.Fill)).Label(tr("Provider API format")).Disabled(busy)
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
		if state.inlineConflict {
			ui.Text(tr("Provider settings changed on the host. Reopen the editor and try again.")).Style(s.Width(s.Fill), s.TextColor(a.palette.Readable(a.palette.Danger)))
			textButton(tr("Discard and reload")).Key("provider-discard-conflict").Disabled(busy).OnClick(a.reloadConflictedProvider)
			return
		}
		if message != "" {
			ui.Text(message).Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Readable(a.palette.Danger)))
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Model list")).Style(s.Grow(1), s.TextColor(a.palette.Muted), s.FontSize(design.TextSize(design.TextBase)))
			fetching := config.ModelFetch != nil && config.ModelFetch.State == "fetching"
			buttonWithIcon(tr("Fetch models"), "list", designsystem.ButtonSecondary).Key("fetch-models").
				Disabled(func() bool { return busy() || fetching }).
				OnClick(func() { a.fetchProviderModels(provider.ID) })
			buttonWithIcon(tr("Add model"), "plus", designsystem.ButtonPrimary).Key("add-model").
				Disabled(busy).OnClick(func() { a.openSavedModel(provider.ID, "") })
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
			a.configuredModelRow(config, i, candidate, busy)
		}
	})

}

func (a *App) configuredModelRow(config contracts.ProviderConfiguration, index int, candidate model.Model, busy func() bool) {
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
			iconButton("action-test", tr("Test model")+" "+candidate.ID).Key("test-model-" + provider.ID + "/" + candidate.ID).
				Disabled(func() bool {
					return busy() || !provider.Ready() || candidate.Disabled || modelCheckRunning(config, provider.ID+"/"+candidate.ID)
				}).
				OnClick(func() { a.dispatch(contracts.TestProvider{ID: provider.ID + "/" + candidate.ID}) })
			iconButton("pen", tr("Edit model")+" "+candidate.ID).Key("edit-model-" + provider.ID + "/" + candidate.ID).
				Disabled(busy).OnClick(func() { a.openSavedModel(provider.ID, candidate.ID) })
			iconButton("trash-bin-minimalistic", tr("Remove model")+" "+candidate.ID).Key("delete-model-" + provider.ID + "/" + candidate.ID).
				Disabled(busy).OnClick(func() {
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
		kind := contracts.MoveProvider
		if providerID != "" {
			kind = contracts.MoveModel
		}
		a.modelsUI.reorderPendingKey, a.modelsUI.reorderError = "reorder-"+rand.Text(), ""
		a.dispatch(contracts.ReorderProvider{Action: kind, ID: a.modelsUI.reorderPendingKey, Reorder: &contracts.ReorderInput{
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
	a.modelsUI.inlineBase = model.Provider{}
	a.modelsUI.inlineVersion, a.modelsUI.inlineHasKey = 0, false
	a.modelsUI.resetKeyReveal()
	a.runtimeUI.provider, a.runtimeUI.key = provider, ""
	a.markInlineProviderDirty()
	a.saveInlineProvider()
}

func (a *App) reloadConflictedProvider() {
	state := &a.modelsUI
	if !state.inlineConflict || a.modelSettingsBusy() {
		return
	}
	state.inlineDirty, state.inlineConflict, state.inlineSaveRequested = false, false, false
	state.inlineID, state.inlineError = "", ""
	state.resetKeyReveal()
	a.runtimeUI.provider, a.runtimeUI.key = model.Provider{}, ""
	a.reconcileProviderSelection()
	state.refreshProviders()
	a.dispatch(contracts.RefreshModelCatalog{})
}

func (a *App) saveInlineProvider() bool {
	if a.modelsUI.inlineSaving {
		return false
	}
	if !a.modelsUI.inlineDirty {
		return true
	}
	a.modelsUI.inlineSaveRequested = false
	return a.submitProviderSettings(model.CloneProvider(a.runtimeUI.provider), a.modelsUI.inlineVersion)
}

func (a *App) saveProviderSettings(provider model.Provider) {
	if a.modelsUI.inlineSaving {
		return
	}
	a.submitProviderSettings(provider, a.modelsUI.inlineVersion)
}

func (a *App) submitProviderSettings(provider model.Provider, version uint64) bool {
	if a.modelsUI.reorderPendingKey != "" || a.modelsUI.inlineConflict {
		return false
	}
	state := &a.modelsUI
	if state.inlineID == provider.ID && state.inlineDirty {
		if state.inlineVersion != version {
			state.inlineConflict = true
			state.resetKeyReveal()
			state.inlineError = contracts.ErrProviderConfigurationChanged.Error()
			state.refreshProviders()
			return false
		}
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
	a.dispatch(contracts.SaveProvider{ID: state.inlinePendingKey, Provider: input, Version: version})
	return true
}

func (a *App) modelSettingsCommandFinished(operation contracts.Operation, err error) {
	if command, ok := operation.(contracts.ReorderProvider); ok {
		if command.ID != "" && command.ID == a.modelsUI.reorderPendingKey {
			a.modelsUI.reorderPendingKey = ""
			if err != nil {
				a.modelsUI.reorderError = err.Error()
			} else if r := command.Reorder; r != nil && r.ProviderID != "" && r.ProviderID == a.modelsUI.inlineBase.ID {
				// Apply only our own move to the draft's baseline, never other edits from a later snapshot.
				base := a.modelsUI.inlineBase
				if models, moveErr := reorder.Move(base.Models, r.SourceID, r.TargetID, r.After, func(m model.Model) string { return m.ID }); moveErr == nil {
					base.Models = models
					a.modelsUI.setInlineBase(base, a.modelsUI.inlineHasKey)
					a.runtimeUI.provider.Models = model.CloneProvider(base).Models
				}
			}
			a.modelsUI.refreshProviders()
		}
		return
	}
	if _, ok := operation.(contracts.FetchProviderModels); ok {
		if err != nil {
			a.modelsUI.fetchLoading = false
			a.modelsUI.fetchError = err.Error()
			a.modelsUI.refreshFetch()
		}
		return
	}
	command, ok := operation.(contracts.SaveProvider)
	if !ok || command.Provider == nil {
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
		state.inlineConflict = errors.Is(err, contracts.ErrProviderConfigurationChanged)
		if state.inlineConflict {
			state.resetKeyReveal()
		}
		state.nextSelection = ""
		state.nextSection = ""
		state.nextRoute = ""
		state.addAfterSave = false
		return
	}
	// Only the accepted edit advances this draft, not an unrelated snapshot
	// that may already contain another editor's changes.
	saved := command.Provider.Provider
	saved.KeyRevision = command.Provider.SavedKeyRevision(state.inlineBase.KeyRevision, state.inlineHasKey)
	state.setInlineBase(saved, saved.APIKey != "" || (command.Provider.PreserveKey && state.inlineHasKey))
	a.runtimeUI.provider.KeyRevision = saved.KeyRevision
	a.runtimeUI.provider.Models = model.CloneProvider(saved).Models
	a.runtimeUI.provider.Disabled = saved.Disabled
	if state.inlineRevision == state.pendingRevision {
		state.inlineDirty, state.inlineError = false, ""
		a.runtimeUI.key = ""
		state.resetKeyReveal()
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
		state.metadataVersion = contracts.ProviderConfigurationVersion(config.Provider, config.HasAPIKey)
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
			textButton(tr("Reset form")).Key("reset-model").OnClick(func() {
				a.cancelModelMetadataLookup()
				state.draft = draftRuntimeModel(model.Model{ID: state.originalID, ContextWindow: 200000, MaxOutput: 12800, InputTypes: []string{"text"}})
				a.lookupModelMetadata()
			})
			ui.Spacer().Style(s.Grow(1))
			textButton(tr("Cancel")).OnClick(func() { visible.Set(false) })
			primaryButton(tr("Save")).Key("save-model").Label(tr("Save model")).Disabled(func() bool {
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
		if state.metadataVersion != contracts.ProviderConfigurationVersion(config.Provider, config.HasAPIKey) {
			state.errorText = a.t("The model changed; reopen the editor.")
			return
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
		if !a.submitProviderSettings(provider, state.metadataVersion) {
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
