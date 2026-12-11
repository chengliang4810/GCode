package main

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func (a *app) modelManagementTitle() string {
	if m := a.phone.models; m != nil {
		if m.modelID != "" {
			return m.modelID
		}
		if config, ok := m.provider(); ok {
			return config.Provider.Name
		}
	}
	return a.t("Model management")
}

func (a *app) modelManagementBack(k tokens, section phonePanel) func() {
	m := a.phone.models
	if section != panelModels || m == nil || m.providerID == "" {
		return nil
	}
	return func() {
		// TODO(mygo 1.0): barIcon no longer takes a context: give the key to the element it makes with .Key
		barIcon(k, "alt-arrow-left", a.t("Back"), false, func() {
			if m.modelID != "" {
				m.modelID = ""
			} else {
				m.providerID = ""
			}
			m.refresh()
		})
	}
}

func (a *app) modelManagementContent(k tokens) {
	m := a.phone.models
	if m == nil {
		return
	}
	client, _ := a.link.modelSettingsConnection()
	if client == nil || client != m.client {
		card(k, func() {
			cardNote(k, a.t("Connect to a host to manage models."), k.Muted)
			if client != nil {
				// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
				cardRow(k, cardRowOptions{Label: a.t("Refresh"), OnClick: a.openModelManagement})
			}
		})
		return
	}
	if m.err != nil {
		card(k, func() { cardNote(k, modelSettingsError(a, m.err), k.Text) })
	}
	if !m.loaded {
		card(k, func() {
			if m.busy {
				// TODO(mygo 1.0): cardStatus no longer takes a context: give the key to the element it makes with .Key
				cardStatus(k, statusIndicator{a.t("Loading models…"), statusPending})
				return
			}
			a.modelRefreshRow(k, m)
		})
		return
	}
	if !m.canManage {
		card(k, func() { cardNote(k, a.t("Only a host administrator can change model settings."), k.Muted) })
	}
	if config, ok := m.provider(); ok {
		if candidate, ok := findConfiguredModel(config.Provider, m.modelID); ok {
			a.modelManagementDetail(k, m, config, candidate)
			return
		}
		a.modelManagementProvider(k, m, config)
		return
	}
	a.modelManagementProviders(k, m)
}

func (a *app) modelRefreshRow(k tokens, m *modelManagement) {
	// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
	cardRow(k, cardRowOptions{Label: a.t("Refresh"), Disabled: m.busy,
		OnClick: func() { a.runModelSettings(m, contracts.Command{}, nil) }})
}

func (a *app) modelManagementProviders(k tokens, m *modelManagement) {
	card(k, func() {
		if len(m.providers) == 0 {
			cardNote(k, a.t("No providers configured."), k.Muted)
		}
		for index, config := range m.providers {
			if index > 0 {
				cardDivider(k)
			}
			p := config.Provider
			// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
			cardRow(k, cardRowOptions{
				Glyph: icon("remote-server"), Label: p.Name, Subtitle: a.t(protocolName(p.Protocol)),
				Status: a.modelEnabledStatus(!p.Disabled), Chevron: true,
				OnClick: func() { m.providerID = p.ID; m.modelID = ""; m.refresh() },
			})
		}
	})
	card(k, func() {
		if m.canManage {
			// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
			cardRow(k, cardRowOptions{Glyph: icon("plus"), Label: a.t("Add provider"), Chevron: true,
				Disabled: m.busy, OnClick: func() { m.edit(newProviderEditor(contracts.ProviderConfiguration{})) }})
			cardDivider(k)
		}
		a.modelRefreshRow(k, m)
	})
}

func (a *app) modelManagementProvider(k tokens, m *modelManagement, config contracts.ProviderConfiguration) {
	p := config.Provider
	card(k, func() {
		// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
		cardRow(k, cardRowOptions{Label: a.t(protocolName(p.Protocol)), Subtitle: p.BaseURL,
			Status: a.modelEnabledStatus(!p.Disabled)})
		if m.canManage {
			cardDivider(k)
			// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
			cardRow(k, cardRowOptions{Glyph: icon("pen"), Label: a.t("Edit provider"), Chevron: true,
				Disabled: m.busy, OnClick: func() { m.edit(newProviderEditor(config)) }})
			cardDivider(k)
			// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
			cardRow(k, cardRowOptions{Glyph: icon("trash-bin-minimalistic"), Label: a.t("Remove provider"),
				Chevron: true, Disabled: m.busy, OnClick: func() {
					m.edit(&modelSettingsEditor{open: ui.NewSignal(true), kind: removeProviderEditor, config: config})
				}})
		}
	})
	card(k, func() {
		for index, candidate := range p.Models {
			if index > 0 {
				cardDivider(k)
			}
			check := modelConnectionCheck(config, candidate.ID)
			// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
			cardRow(k, cardRowOptions{Label: candidate.ID, Chevron: true,
				Status: a.modelEnabledStatus(!candidate.Disabled), Result: a.modelCheckStatus(check),
				OnClick: func() { m.modelID = candidate.ID; m.refresh() }})
		}
		if len(p.Models) == 0 {
			cardNote(k, a.t("No models configured"), k.Muted)
		}
	})
	card(k, func() {
		if m.canManage {
			// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
			cardRow(k, cardRowOptions{Glyph: icon("plus"), Label: a.t("Add model"), Chevron: true,
				Disabled: m.busy, OnClick: func() { m.edit(newModelEditor(config, model.Model{})) }})
			cardDivider(k)
			fetch := config.ModelFetch
			fetching := fetch != nil && fetch.State == "fetching"
			var status statusIndicator
			if fetching {
				status = statusIndicator{a.t("Fetching models…"), statusPending}
			}
			// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
			cardRow(k, cardRowOptions{Label: a.t("Fetch models"), Status: status,
				Disabled: m.busy || p.Disabled || p.BaseURL == "" || fetching,
				OnClick:  func() { a.runModelSettings(m, contracts.Command{Kind: "provider.models.fetch", ID: p.ID}, nil) }})
			if fetch != nil && fetch.Error != "" {
				cardError(k, a.t(fetch.Error))
			}
			if fetch != nil && fetch.State == "ready" && len(fetch.Models) > 0 {
				cardDivider(k)
				// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
				cardRow(k, cardRowOptions{Label: a.t("Import models"), Chevron: true,
					Disabled: m.busy, OnClick: func() { m.edit(newModelImportEditor(config)) }})
			}
			cardDivider(k)
		}
		a.modelRefreshRow(k, m)
	})
}

func modelConnectionCheck(config contracts.ProviderConfiguration, id string) contracts.ModelCheck {
	fullID := config.Provider.ID + "/" + id
	index := slices.IndexFunc(config.ModelChecks, func(check contracts.ModelCheck) bool { return check.ModelID == fullID })
	if index < 0 {
		return contracts.ModelCheck{}
	}
	return config.ModelChecks[index]
}

func (a *app) modelManagementDetail(k tokens, m *modelManagement, config contracts.ProviderConfiguration, candidate model.Model) {
	p := config.Provider
	check := modelConnectionCheck(config, candidate.ID)
	card(k, func() {
		// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
		cardRow(k, cardRowOptions{Label: a.t("Model ID"), Subtitle: candidate.ID,
			Status: a.modelEnabledStatus(!candidate.Disabled)})
		if candidate.ContextWindow > 0 {
			cardDivider(k)
			// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
			cardRow(k, cardRowOptions{Label: a.t("Context window"), Value: a.t("%d", candidate.ContextWindow)})
		}
		if len(candidate.ReasoningLevels) > 0 {
			labels := make([]string, 0, len(candidate.ReasoningLevels))
			for _, effort := range candidate.ReasoningLevels {
				labels = append(labels, a.t(model.ReasoningLabel(effort)))
			}
			cardDivider(k)
			// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
			cardRow(k, cardRowOptions{Label: a.t("Reasoning levels"), Subtitle: strings.Join(labels, ", ")})
		}
	})
	if m.canManage {
		card(k, func() {
			// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
			cardRow(k, cardRowOptions{Glyph: icon("pen"), Label: a.t("Edit model"), Chevron: true,
				Disabled: m.busy, OnClick: func() { m.edit(newModelEditor(config, candidate)) }})
			cardDivider(k)
			// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
			cardRow(k, cardRowOptions{Label: a.t("Test model"), Result: a.modelCheckStatus(check),
				Disabled: m.busy || p.Disabled || candidate.Disabled || p.BaseURL == "" || check.State == "testing",
				OnClick: func() {
					a.runModelSettings(m, contracts.Command{Kind: "provider.test", ID: p.ID + "/" + candidate.ID}, nil)
				}})
			if check.Error != "" {
				cardError(k, a.t(check.Error))
			}
			cardDivider(k)
			// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
			cardRow(k, cardRowOptions{Glyph: icon("trash-bin-minimalistic"), Label: a.t("Remove model"),
				Chevron: true, Disabled: m.busy, OnClick: func() {
					m.edit(&modelSettingsEditor{open: ui.NewSignal(true), kind: removeModelEditor, config: config, originalModel: candidate.ID})
				}})
		})
	}
}

func (a *app) modelEnabledStatus(enabled bool) statusIndicator {
	if enabled {
		return statusIndicator{a.t("Enabled"), statusPositive}
	}
	return statusIndicator{a.t("Disabled"), statusInactive}
}

func (a *app) modelCheckStatus(check contracts.ModelCheck) statusIndicator {
	switch check.State {
	case "testing":
		return statusIndicator{a.t("Testing model…"), statusPending}
	case "ready":
		return statusIndicator{a.t("Connection successful"), statusPositive}
	case "error":
		return statusIndicator{a.t("Model test failed."), statusProblem}
	}
	return statusIndicator{}
}

func protocolName(protocol model.Protocol) string {
	switch protocol {
	case model.Chat:
		return "OpenAI Chat Completions"
	case model.Responses:
		return "OpenAI Responses"
	case model.Messages:
		return "Anthropic Messages"
	}
	return string(protocol)
}
