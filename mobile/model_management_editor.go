package main

import (
	"crypto/rand"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

type modelEditorKind int

const (
	providerEditor modelEditorKind = iota
	configuredModelEditor
	removeProviderEditor
	removeModelEditor
	importModelsEditor
)

type modelSettingsEditor struct {
	kind          modelEditorKind
	open          bool
	config        contracts.ProviderConfiguration
	provider      model.Provider
	candidate     model.Model
	originalModel string
	apiKey        string
	removeKey     bool
	contextLimit  string
	outputLimit   string
	inputPrice    string
	outputPrice   string
	importIDs     []string
	err           error
}

func newProviderEditor(config contracts.ProviderConfiguration) *modelSettingsEditor {
	p := model.CloneProvider(config.Provider)
	p.APIKey = ""
	if p.ID == "" {
		p.Protocol = model.Chat
	}
	return &modelSettingsEditor{kind: providerEditor, open: true, config: config, provider: p}
}

func newModelEditor(config contracts.ProviderConfiguration, candidate model.Model) *modelSettingsEditor {
	candidate.ReasoningLevels = slices.Clone(candidate.ReasoningLevels)
	candidate.InputTypes = slices.Clone(candidate.InputTypes)
	return &modelSettingsEditor{kind: configuredModelEditor, open: true, config: config, candidate: candidate, originalModel: candidate.ID,
		contextLimit: strconv.Itoa(candidate.ContextWindow), outputLimit: strconv.Itoa(candidate.MaxOutput),
		inputPrice: strconv.FormatFloat(candidate.InputPrice, 'f', -1, 64), outputPrice: strconv.FormatFloat(candidate.OutputPrice, 'f', -1, 64)}
}

func newModelImportEditor(config contracts.ProviderConfiguration) *modelSettingsEditor {
	return &modelSettingsEditor{kind: importModelsEditor, open: true, config: config}
}

func (e *modelSettingsEditor) title() string {
	switch e.kind {
	case providerEditor:
		if e.provider.ID == "" {
			return "Add provider"
		}
		return "Edit provider"
	case configuredModelEditor:
		if e.originalModel == "" {
			return "Add model"
		}
		return "Edit model"
	case removeProviderEditor:
		return "Remove provider"
	case removeModelEditor:
		return "Remove model"
	default:
		return "Import models"
	}
}

func (a *app) modelManagementEditor(c *ui.Context, k tokens) {
	m := a.phone.models
	if m == nil || m.editor == nil {
		return
	}
	client, _ := a.link.modelSettingsConnection()
	e := m.editor
	if !e.open || client != m.client || !m.canManage {
		m.closeEditor()
		return
	}
	title := a.t(e.title())
	phoneBottomSheet(c.Key("model-settings-editor"), k, &e.open, title, func() {
		phoneBar(c, k, barOptions{Title: title, Leading: func() {
			barIcon(c.Key("cancel-model-settings-editor"), k, "close", a.t("Cancel"), false, func() { m.closeEditor() })
		}})
		ui.Scroll(c.Key(e.kind)).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Padding(k.CardMargin).Gap(k.Gap).Children(func() {
				switch e.kind {
				case providerEditor:
					a.modelProviderFields(c, k, e)
				case configuredModelEditor:
					a.configuredModelFields(c, k, e)
				case importModelsEditor:
					a.modelImportFields(c, k, e)
				default:
					name := e.originalModel
					if e.kind == removeProviderEditor {
						name = e.config.Provider.Name
					}
					card(c, k, func() { cardNote(c, k, a.t("Remove %s from the host?", name), k.Text) })
				}
				for _, err := range []error{e.err, m.err} {
					if err != nil {
						card(c, k, func() { cardNote(c, k, modelSettingsError(a, err), k.Text) })
					}
				}
			})
		})
		label := "Save"
		switch e.kind {
		case importModelsEditor:
			label = "Import"
		case removeProviderEditor, removeModelEditor:
			label = e.title()
		}
		primaryRow(c.Key("submit-model-settings-editor"), k, actionOptions{Primary: true, Label: a.t(label),
			Disabled: m.busy || e.kind == importModelsEditor && len(e.importIDs) == 0,
			OnClick:  func() { a.submitModelEditor(m, e) }})
	})
}

func (a *app) modelProviderFields(c *ui.Context, k tokens, e *modelSettingsEditor) {
	card(c, k, func() {
		cardField(c.Key("provider-name"), k, a.t("Provider name"), "", &e.provider.Name, "")
		cardField(c.Key("provider-base-url"), k, a.t("Base URL"), "", &e.provider.BaseURL, "https://…")
		cardPassword(c.Key("provider-api-key"), k, a.t("API key"), &e.apiKey)
		if e.config.HasAPIKey {
			cardNote(c, k, a.t("Leave blank to keep the saved API key. Changing the address or protocol requires a new key or removing the saved key."), k.Muted)
			cardSwitch(c.Key("remove-provider-key"), k, "security-lock", a.t("Remove saved API key"), e.removeKey, func(remove bool) {
				e.removeKey = remove
				if remove {
					e.apiKey = ""
				}
			})
		}
		cardSwitch(c.Key("enable-provider"), k, "", a.t("Enabled"), !e.provider.Disabled, func(enabled bool) {
			e.provider.Disabled = !enabled
		})
	})
	card(c, k, func() {
		cardNote(c, k, a.t("Model protocol"), k.Muted)
		for i, protocol := range []model.Protocol{model.Chat, model.Responses, model.Messages} {
			if i > 0 {
				cardDivider(c, k)
			}
			cardRow(c.Key(protocol), k, cardRowOptions{Label: a.t(protocolName(protocol)), Radio: true, Chosen: e.provider.Protocol == protocol,
				OnClick: func() { e.provider.Protocol = protocol }})
		}
	})
}

func (a *app) configuredModelFields(c *ui.Context, k tokens, e *modelSettingsEditor) {
	card(c, k, func() {
		cardField(c.Key("model-id"), k, a.t("Model ID"), "", &e.candidate.ID, "")
		cardField(c.Key("model-context-limit"), k, a.t("Context window"), "", &e.contextLimit, "0")
		cardField(c.Key("model-output-limit"), k, a.t("Maximum output Token"), "", &e.outputLimit, "0")
		cardField(c.Key("model-input-price"), k, a.t("Input price per million tokens"), "", &e.inputPrice, "0")
		cardField(c.Key("model-output-price"), k, a.t("Output price per million tokens"), "", &e.outputPrice, "0")
		cardSwitch(c.Key("enable-configured-model"), k, "", a.t("Enabled"), !e.candidate.Disabled, func(enabled bool) {
			e.candidate.Disabled = !enabled
		})
	})
	card(c, k, func() {
		cardNote(c, k, a.t("Input types"), k.Muted)
		for _, input := range []struct{ id, label string }{{"text", "Text"}, {"image", "Image"}, {"audio", "Audio"}, {"video", "Video"}, {"pdf", "PDF"}} {
			cardSwitch(c.Key(input.id), k, "", a.t(input.label), slices.Contains(e.candidate.InputTypes, input.id), func(enabled bool) {
				e.candidate.InputTypes = toggleModelValue(e.candidate.InputTypes, input.id, enabled)
			})
		}
	})
	card(c, k, func() {
		cardNote(c, k, a.t("Reasoning levels"), k.Muted)
		for _, effort := range []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"} {
			if e.config.Provider.Protocol == model.Messages && effort == "minimal" {
				continue
			}
			cardSwitch(c.Key(effort), k, "", a.t(model.ReasoningLabel(effort)), slices.Contains(e.candidate.ReasoningLevels, effort), func(enabled bool) {
				e.candidate.ReasoningLevels = toggleModelValue(e.candidate.ReasoningLevels, effort, enabled)
			})
		}
	})
}

func (a *app) modelImportFields(c *ui.Context, k tokens, e *modelSettingsEditor) {
	card(c, k, func() {
		for _, id := range e.config.ModelFetch.Models {
			if _, exists := findConfiguredModel(e.config.Provider, id); exists {
				continue
			}
			cardSwitch(c.Key(id), k, "", id, slices.Contains(e.importIDs, id), func(enabled bool) {
				e.importIDs = toggleModelValue(e.importIDs, id, enabled)
			})
		}
	})
}

func toggleModelValue(values []string, id string, enabled bool) []string {
	if enabled && !slices.Contains(values, id) {
		return append(values, id)
	}
	if !enabled {
		return slices.DeleteFunc(values, func(value string) bool { return value == id })
	}
	return values
}

func (a *app) submitModelEditor(m *modelManagement, e *modelSettingsEditor) {
	if m.busy || m.editor != e || !m.canManage {
		return
	}
	command, modelID, err := e.command()
	e.err, m.err = err, nil
	if err != nil {
		return
	}
	e.apiKey = ""
	a.runModelSettings(m, command, func() {
		if m.editor != e {
			return
		}
		m.closeEditor()
		switch e.kind {
		case providerEditor:
			m.providerID = command.Provider.Provider.ID
		case removeProviderEditor:
			m.providerID, m.modelID = "", ""
		case configuredModelEditor, removeModelEditor:
			m.modelID = modelID
		}
	})
}

func (e *modelSettingsEditor) command() (contracts.Command, string, error) {
	provider, version := updateProvider(e.config)
	var modelID string
	preserve := true
	switch e.kind {
	case removeProviderEditor:
		return contracts.Command{Kind: "provider.delete", ID: provider.ID}, "", nil
	case providerEditor:
		provider = model.CloneProvider(e.provider)
		provider.Name = strings.TrimSpace(provider.Name)
		provider.BaseURL = strings.TrimSpace(provider.BaseURL)
		provider.APIKey = strings.TrimSpace(e.apiKey)
		preserve = !e.removeKey && provider.APIKey == ""
		if e.removeKey {
			provider.APIKey = ""
		}
		if provider.ID == "" {
			provider.ID = "provider-" + strings.ToLower(rand.Text())
			version = ""
		} else if preserve && e.config.HasAPIKey && (provider.BaseURL != e.config.Provider.BaseURL || provider.Protocol != e.config.Provider.Protocol) {
			return contracts.Command{}, "", fail("Replace or remove the saved API key before changing the provider address or protocol.")
		}
	case configuredModelEditor:
		candidate, err := e.modelConfiguration()
		if err != nil {
			return contracts.Command{}, "", err
		}
		modelID = candidate.ID
		index := slices.IndexFunc(provider.Models, func(m model.Model) bool { return m.ID == e.originalModel })
		if index < 0 {
			provider.Models = append(provider.Models, candidate)
		} else {
			provider.Models[index] = candidate
		}
	case removeModelEditor:
		provider.Models = slices.DeleteFunc(provider.Models, func(m model.Model) bool { return m.ID == e.originalModel })
	case importModelsEditor:
		for _, id := range e.config.ModelFetch.Models {
			if slices.Contains(e.importIDs, id) {
				provider.Models = append(provider.Models, model.Model{ID: id})
			}
		}
	}
	if err := provider.Validate(); err != nil {
		return contracts.Command{}, "", err
	}
	return providerSave(provider, version, preserve), modelID, nil
}

func (e *modelSettingsEditor) modelConfiguration() (model.Model, error) {
	candidate := e.candidate
	candidate.ID = strings.TrimSpace(candidate.ID)
	for _, field := range []struct {
		value string
		dest  *int
	}{{e.contextLimit, &candidate.ContextWindow}, {e.outputLimit, &candidate.MaxOutput}} {
		value, err := strconv.Atoi(modelNumericInput(field.value))
		if err != nil || value < 0 {
			return model.Model{}, fail("Model token limits must be nonnegative whole numbers.")
		}
		*field.dest = value
	}
	for _, field := range []struct {
		value string
		dest  *float64
	}{{e.inputPrice, &candidate.InputPrice}, {e.outputPrice, &candidate.OutputPrice}} {
		value, err := strconv.ParseFloat(modelNumericInput(field.value), 64)
		if err != nil || value < 0 {
			return model.Model{}, fail("Model prices must be nonnegative numbers.")
		}
		*field.dest = value
	}
	return candidate, nil
}

func modelNumericInput(text string) string {
	if text = strings.TrimSpace(text); text != "" {
		return text
	}
	return "0"
}
