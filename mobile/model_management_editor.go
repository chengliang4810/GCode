package main

import (
	"crypto/rand"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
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
	open          *ui.Signal[bool]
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
	return &modelSettingsEditor{kind: providerEditor, open: ui.NewSignal(true), config: config, provider: p}
}

func newModelEditor(config contracts.ProviderConfiguration, candidate model.Model) *modelSettingsEditor {
	candidate.ReasoningLevels = slices.Clone(candidate.ReasoningLevels)
	candidate.InputTypes = slices.Clone(candidate.InputTypes)
	return &modelSettingsEditor{kind: configuredModelEditor, open: ui.NewSignal(true), config: config, candidate: candidate, originalModel: candidate.ID,
		contextLimit: strconv.Itoa(candidate.ContextWindow), outputLimit: strconv.Itoa(candidate.MaxOutput),
		inputPrice: strconv.FormatFloat(candidate.InputPrice, 'f', -1, 64), outputPrice: strconv.FormatFloat(candidate.OutputPrice, 'f', -1, 64)}
}

func newModelImportEditor(config contracts.ProviderConfiguration) *modelSettingsEditor {
	return &modelSettingsEditor{kind: importModelsEditor, open: ui.NewSignal(true), config: config}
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

func (a *app) modelManagementEditor(k tokens) {
	m := a.phone.models
	if m == nil || m.editor == nil {
		return
	}
	client, _ := a.link.modelSettingsConnection()
	e := m.editor
	if client != m.client || !m.canManage {
		return
	}
	ui.Watch(e.open.Get, func(open, _ bool) {
		if !open && m.editor == e {
			m.closeEditor()
		}
	})
	title := a.t(e.title())
	phoneBottomSheet(k, e.open, title, func() {
		phoneBar(k, barOptions{Title: title, Leading: func() {
			// TODO(mygo 1.0): barIcon no longer takes a context: give the key to the element it makes with .Key
			barIcon(k, "close", a.t("Cancel"), false, func() { m.closeEditor() })
		}})
		ui.ScrollView().Key(e.kind).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
			// TODO(mygo 1.0): .Padding(k.CardMargin) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(k.Gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(s.Width(s.Fill), s.Padding(k.CardMargin), s.Gap(k.Gap)).Children(func() {
				switch e.kind {
				case providerEditor:
					a.modelProviderFields(k, e)
				case configuredModelEditor:
					a.configuredModelFields(k, e)
				case importModelsEditor:
					a.modelImportFields(k, m, e)
				default:
					name := e.originalModel
					if e.kind == removeProviderEditor {
						name = e.config.Provider.Name
					}
					card(k, func() { cardNote(k, a.t("Remove %s from the host?", name), k.Text) })
				}
				ui.DynamicOn(m.changes().Get, func(uint64) {
					for _, err := range []error{e.err, m.err} {
						if err != nil {
							card(k, func() { cardNote(k, modelSettingsError(a, err), k.Text) })
						}
					}
				})
			})
		})
		label := "Save"
		switch e.kind {
		case importModelsEditor:
			label = "Import"
		case removeProviderEditor, removeModelEditor:
			label = e.title()
		}
		// TODO(mygo 1.0): primaryRow no longer takes a context: give the key to the element it makes with .Key
		ui.DynamicOn(func() bool {
			m.changes().Get()
			return m.busy || e.kind == importModelsEditor && len(e.importIDs) == 0
		}, func(disabled bool) {
			primaryRow(k, actionOptions{Primary: true, Label: a.t(label), Disabled: disabled,
				OnClick: func() { a.submitModelEditor(m, e) }})
		})
	})
}

func (a *app) modelProviderFields(k tokens, e *modelSettingsEditor) {
	card(k, func() {
		// TODO(mygo 1.0): cardField no longer takes a context: give the key to the element it makes with .Key
		cardField(k, a.t("Provider name"), "", &e.provider.Name, "")
		// TODO(mygo 1.0): cardField no longer takes a context: give the key to the element it makes with .Key
		cardField(k, a.t("Base URL"), "", &e.provider.BaseURL, "https://…")
		// TODO(mygo 1.0): cardPassword no longer takes a context: give the key to the element it makes with .Key
		cardPassword(k, a.t("API key"), &e.apiKey)
		if e.config.HasAPIKey {
			cardNote(k, a.t("Leave blank to keep the saved API key. Changing the address or protocol requires a new key or removing the saved key."), k.Muted)
			// TODO(mygo 1.0): cardSwitch no longer takes a context: give the key to the element it makes with .Key
			cardSwitch(k, "security-lock", a.t("Remove saved API key"), e.removeKey, func(remove bool) {
				e.removeKey = remove
				if remove {
					e.apiKey = ""
				}
			})
		}
		// TODO(mygo 1.0): cardSwitch no longer takes a context: give the key to the element it makes with .Key
		cardSwitch(k, "", a.t("Enabled"), !e.provider.Disabled, func(enabled bool) {
			e.provider.Disabled = !enabled
		})
	})
	card(k, func() {
		cardNote(k, a.t("Model protocol"), k.Muted)
		for i, protocol := range []model.Protocol{model.Chat, model.Responses, model.Messages} {
			if i > 0 {
				cardDivider(k)
			}
			// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
			cardRow(k, cardRowOptions{Label: a.t(protocolName(protocol)), Radio: true, Chosen: e.provider.Protocol == protocol,
				OnClick: func() { e.provider.Protocol = protocol }})
		}
	})
}

func (a *app) configuredModelFields(k tokens, e *modelSettingsEditor) {
	card(k, func() {
		// TODO(mygo 1.0): cardField no longer takes a context: give the key to the element it makes with .Key
		cardField(k, a.t("Model ID"), "", &e.candidate.ID, "")
		// TODO(mygo 1.0): cardField no longer takes a context: give the key to the element it makes with .Key
		cardField(k, a.t("Context window"), "", &e.contextLimit, "0")
		// TODO(mygo 1.0): cardField no longer takes a context: give the key to the element it makes with .Key
		cardField(k, a.t("Maximum output Token"), "", &e.outputLimit, "0")
		// TODO(mygo 1.0): cardField no longer takes a context: give the key to the element it makes with .Key
		cardField(k, a.t("Input price per million tokens"), "", &e.inputPrice, "0")
		// TODO(mygo 1.0): cardField no longer takes a context: give the key to the element it makes with .Key
		cardField(k, a.t("Output price per million tokens"), "", &e.outputPrice, "0")
		// TODO(mygo 1.0): cardSwitch no longer takes a context: give the key to the element it makes with .Key
		cardSwitch(k, "", a.t("Enabled"), !e.candidate.Disabled, func(enabled bool) {
			e.candidate.Disabled = !enabled
		})
	})
	card(k, func() {
		cardNote(k, a.t("Input types"), k.Muted)
		for _, input := range []struct{ id, label string }{{"text", "Text"}, {"image", "Image"}, {"audio", "Audio"}, {"video", "Video"}, {"pdf", "PDF"}} {
			// TODO(mygo 1.0): cardSwitch no longer takes a context: give the key to the element it makes with .Key
			cardSwitch(k, "", a.t(input.label), slices.Contains(e.candidate.InputTypes, input.id), func(enabled bool) {
				e.candidate.InputTypes = toggleModelValue(e.candidate.InputTypes, input.id, enabled)
			})
		}
	})
	card(k, func() {
		cardNote(k, a.t("Reasoning levels"), k.Muted)
		for _, effort := range []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"} {
			if e.config.Provider.Protocol == model.Messages && effort == "minimal" {
				continue
			}
			// TODO(mygo 1.0): cardSwitch no longer takes a context: give the key to the element it makes with .Key
			cardSwitch(k, "", a.t(model.ReasoningLabel(effort)), slices.Contains(e.candidate.ReasoningLevels, effort), func(enabled bool) {
				e.candidate.ReasoningLevels = toggleModelValue(e.candidate.ReasoningLevels, effort, enabled)
			})
		}
	})
}

func (a *app) modelImportFields(k tokens, m *modelManagement, e *modelSettingsEditor) {
	card(k, func() {
		for _, id := range e.config.ModelFetch.Models {
			if _, exists := findConfiguredModel(e.config.Provider, id); exists {
				continue
			}
			// TODO(mygo 1.0): cardSwitch no longer takes a context: give the key to the element it makes with .Key
			cardSwitch(k, "", id, slices.Contains(e.importIDs, id), func(enabled bool) {
				e.importIDs = toggleModelValue(e.importIDs, id, enabled)
				m.refresh()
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
		m.refresh()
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
		return contracts.Command{Kind: "provider.delete", ID: provider.ID, Version: version}, "", nil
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
			version = 0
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
