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

func (a *app) modelManagementBack(c *ui.Context, k tokens) func() {
	m := a.phone.models
	if a.phone.panel != panelModels || m == nil || m.providerID == "" {
		return nil
	}
	return func() {
		barIcon(c.Key("back-model-management"), k, "alt-arrow-left", a.t("Back"), false, func() {
			if m.modelID != "" {
				m.modelID = ""
			} else {
				m.providerID = ""
			}
		})
	}
}

func (a *app) modelManagementContent(c *ui.Context, k tokens) {
	m := a.phone.models
	if m == nil {
		return
	}
	client, _ := a.link.modelSettingsConnection()
	if client == nil || client != m.client {
		card(c, k, func() {
			cardNote(c, k, a.t("Connect to a host to manage models."), k.Muted)
			if client != nil {
				cardRow(c.Key("reload-model-host"), k, cardRowOptions{Label: a.t("Refresh"), OnClick: a.openModelManagement})
			}
		})
		return
	}
	if m.err != nil {
		card(c, k, func() { cardNote(c, k, modelSettingsError(a, m.err), k.Text) })
	}
	if !m.loaded {
		card(c, k, func() {
			if m.busy {
				cardStatus(c.Key("loading-models"), k, statusIndicator{a.t("Loading models…"), statusPending})
				return
			}
			a.modelRefreshRow(c, k, m)
		})
		return
	}
	if !m.canManage {
		card(c, k, func() { cardNote(c, k, a.t("Only a host administrator can change model settings."), k.Muted) })
	}
	if config, ok := m.provider(); ok {
		if candidate, ok := findConfiguredModel(config.Provider, m.modelID); ok {
			a.modelManagementDetail(c, k, m, config, candidate)
			return
		}
		a.modelManagementProvider(c, k, m, config)
		return
	}
	a.modelManagementProviders(c, k, m)
}

func (a *app) modelRefreshRow(c *ui.Context, k tokens, m *modelManagement) {
	cardRow(c.Key("refresh-model-management"), k, cardRowOptions{Label: a.t("Refresh"), Disabled: m.busy,
		OnClick: func() { a.runModelSettings(m, contracts.Command{}, nil) }})
}

func (a *app) modelManagementProviders(c *ui.Context, k tokens, m *modelManagement) {
	card(c, k, func() {
		if len(m.providers) == 0 {
			cardNote(c, k, a.t("No providers configured."), k.Muted)
		}
		for index, config := range m.providers {
			if index > 0 {
				cardDivider(c, k)
			}
			p := config.Provider
			cardRow(c.Key("provider:"+p.ID), k, cardRowOptions{
				Glyph: icon("remote-server"), Label: p.Name, Subtitle: a.t(protocolName(p.Protocol)),
				Status: a.modelEnabledStatus(!p.Disabled), Chevron: true,
				OnClick: func() { m.providerID = p.ID; m.modelID = "" },
			})
		}
	})
	card(c, k, func() {
		if m.canManage {
			cardRow(c.Key("add-provider"), k, cardRowOptions{Glyph: icon("plus"), Label: a.t("Add provider"), Chevron: true,
				Disabled: m.busy, OnClick: func() { m.editor = newProviderEditor(contracts.ProviderConfiguration{}) }})
			cardDivider(c, k)
		}
		a.modelRefreshRow(c, k, m)
	})
}

func (a *app) modelManagementProvider(c *ui.Context, k tokens, m *modelManagement, config contracts.ProviderConfiguration) {
	p := config.Provider
	card(c, k, func() {
		cardRow(c.Key("provider-configuration"), k, cardRowOptions{Label: a.t(protocolName(p.Protocol)), Subtitle: p.BaseURL,
			Status: a.modelEnabledStatus(!p.Disabled)})
		if m.canManage {
			cardDivider(c, k)
			cardRow(c.Key("edit-provider"), k, cardRowOptions{Glyph: icon("pen"), Label: a.t("Edit provider"), Chevron: true,
				Disabled: m.busy, OnClick: func() { m.editor = newProviderEditor(config) }})
			cardDivider(c, k)
			cardRow(c.Key("remove-provider"), k, cardRowOptions{Glyph: icon("trash-bin-minimalistic"), Label: a.t("Remove provider"),
				Chevron: true, Disabled: m.busy, OnClick: func() {
					m.editor = &modelSettingsEditor{open: true, kind: removeProviderEditor, config: config}
				}})
		}
	})
	card(c, k, func() {
		for index, candidate := range p.Models {
			if index > 0 {
				cardDivider(c, k)
			}
			check := modelConnectionCheck(config, candidate.ID)
			cardRow(c.Key("configured-model:"+candidate.ID), k, cardRowOptions{Label: candidate.ID, Chevron: true,
				Status: a.modelEnabledStatus(!candidate.Disabled), Result: a.modelCheckStatus(check),
				OnClick: func() { m.modelID = candidate.ID }})
		}
		if len(p.Models) == 0 {
			cardNote(c, k, a.t("No models configured"), k.Muted)
		}
	})
	card(c, k, func() {
		if m.canManage {
			cardRow(c.Key("add-configured-model"), k, cardRowOptions{Glyph: icon("plus"), Label: a.t("Add model"), Chevron: true,
				Disabled: m.busy, OnClick: func() { m.editor = newModelEditor(config, model.Model{}) }})
			cardDivider(c, k)
			fetch := config.ModelFetch
			fetching := fetch != nil && fetch.State == "fetching"
			var status statusIndicator
			if fetching {
				status = statusIndicator{a.t("Fetching models…"), statusPending}
			}
			cardRow(c.Key("fetch-provider-models"), k, cardRowOptions{Label: a.t("Fetch models"), Status: status,
				Disabled: m.busy || p.Disabled || p.BaseURL == "" || fetching,
				OnClick:  func() { a.runModelSettings(m, contracts.Command{Kind: "provider.models.fetch", ID: p.ID}, nil) }})
			if fetch != nil && fetch.Error != "" {
				cardError(c, k, a.t(fetch.Error))
			}
			if fetch != nil && fetch.State == "ready" && len(fetch.Models) > 0 {
				cardDivider(c, k)
				cardRow(c.Key("import-provider-models"), k, cardRowOptions{Label: a.t("Import models"), Chevron: true,
					Disabled: m.busy, OnClick: func() { m.editor = newModelImportEditor(config) }})
			}
			cardDivider(c, k)
		}
		a.modelRefreshRow(c, k, m)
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

func (a *app) modelManagementDetail(c *ui.Context, k tokens, m *modelManagement, config contracts.ProviderConfiguration, candidate model.Model) {
	p := config.Provider
	check := modelConnectionCheck(config, candidate.ID)
	card(c, k, func() {
		cardRow(c.Key("configured-model-state"), k, cardRowOptions{Label: a.t("Model ID"), Subtitle: candidate.ID,
			Status: a.modelEnabledStatus(!candidate.Disabled)})
		if candidate.ContextWindow > 0 {
			cardDivider(c, k)
			cardRow(c.Key("configured-model-context"), k, cardRowOptions{Label: a.t("Context window"), Value: a.t("%d", candidate.ContextWindow)})
		}
		if len(candidate.ReasoningLevels) > 0 {
			labels := make([]string, 0, len(candidate.ReasoningLevels))
			for _, effort := range candidate.ReasoningLevels {
				labels = append(labels, a.t(model.ReasoningLabel(effort)))
			}
			cardDivider(c, k)
			cardRow(c.Key("configured-model-efforts"), k, cardRowOptions{Label: a.t("Reasoning levels"), Subtitle: strings.Join(labels, ", ")})
		}
	})
	if m.canManage {
		card(c, k, func() {
			cardRow(c.Key("edit-configured-model"), k, cardRowOptions{Glyph: icon("pen"), Label: a.t("Edit model"), Chevron: true,
				Disabled: m.busy, OnClick: func() { m.editor = newModelEditor(config, candidate) }})
			cardDivider(c, k)
			cardRow(c.Key("test-configured-model"), k, cardRowOptions{Label: a.t("Test model"), Result: a.modelCheckStatus(check),
				Disabled: m.busy || p.Disabled || candidate.Disabled || p.BaseURL == "" || check.State == "testing",
				OnClick: func() {
					a.runModelSettings(m, contracts.Command{Kind: "provider.test", ID: p.ID + "/" + candidate.ID}, nil)
				}})
			if check.Error != "" {
				cardError(c, k, a.t(check.Error))
			}
			cardDivider(c, k)
			cardRow(c.Key("remove-configured-model"), k, cardRowOptions{Glyph: icon("trash-bin-minimalistic"), Label: a.t("Remove model"),
				Chevron: true, Disabled: m.busy, OnClick: func() {
					m.editor = &modelSettingsEditor{open: true, kind: removeModelEditor, config: config, originalModel: candidate.ID}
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
