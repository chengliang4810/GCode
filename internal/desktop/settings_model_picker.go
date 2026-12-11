package desktop

import (
	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type settingsModelPicker struct {
	label       string
	optionLabel string
	choices     []settingOption
	providers   []contracts.Provider
	models      []contracts.Model
	routesOnly  bool
	selectID    func(string)
}

// routePickerProjection is deliberately separate from the main composer
// catalog. The host composer must not offer an empty route, while file-backed
// subagent declarations may select an empty route and inherit at execution
// time. Keep all four built-ins visible here even when the core omits empty
// routes from the concrete model catalog.
func (a *App) routePickerProjection() ([]contracts.Provider, []contracts.Model) {
	provider := contracts.Provider{ID: contracts.VirtualRouteProviderID, Name: "Virtual routes", Enabled: true}
	models := make([]contracts.Model, 0, len(a.state.VirtualRoutes))
	seen := make(map[string]bool, len(a.state.VirtualRoutes))
	runnable := make(map[string]contracts.Model)
	for _, option := range a.state.Models {
		if option.ProviderID == provider.ID {
			runnable[option.ID] = option
		}
	}
	for _, route := range a.state.VirtualRoutes {
		id := route.ModelKey()
		if route.ID == "" || seen[id] {
			continue
		}
		seen[id] = true
		label := route.Name
		if label == "" {
			label = route.ID
		}
		provider.Models = append(provider.Models, id)
		option, ok := runnable[id]
		if !ok {
			option = contracts.Model{ID: id, ProviderID: provider.ID, Label: label}
		}
		models = append(models, option)
	}
	if len(models) == 0 {
		return nil, nil
	}
	return []contracts.Provider{provider}, models
}

func (a *composerController) pickerProviders() []contracts.Provider {
	var providers []contracts.Provider
	if a.picker != nil {
		providers = a.picker.providers
	} else {
		providers = a.state.Providers
	}
	if a.picker == nil || !a.picker.routesOnly {
		return providers
	}
	filtered := make([]contracts.Provider, 0, 1)
	for _, provider := range providers {
		if provider.ID == contracts.VirtualRouteProviderID {
			filtered = append(filtered, provider)
		}
	}
	return filtered
}

func (a *composerController) pickerModels() []contracts.Model {
	var models []contracts.Model
	if a.picker != nil {
		models = a.picker.models
	} else {
		models = a.state.Models
	}
	if a.picker == nil || !a.picker.routesOnly {
		return models
	}
	filtered := make([]contracts.Model, 0, len(models))
	for _, model := range models {
		if model.ProviderID == contracts.VirtualRouteProviderID {
			filtered = append(filtered, model)
		}
	}
	return filtered
}

func (a *composerController) chooseSettingsModel(id string) {
	a.modelID = id
	a.setModelMenu(false)
	a.picker.selectID(id)
}

func (a *App) renderSettingsModelPicker(id string, width float32, picker settingsModelPicker) {
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	trigger := designsystem.SelectButton().Key("settings-model-trigger").Label(picker.label)
	if width > 0 {
		trigger.Style(s.Width(width))
	} else {
		trigger.Style(s.Width(s.Fill))
	}
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	state := &composerControls{}
	state.modelID = id
	controller := &composerController{App: a, composerControls: state, picker: &picker}
	selection := ui.NewSignal(id)
	selectID := picker.selectID
	picker.selectID = func(id string) {
		selection.Set(id)
		selectID(id)
	}
	type presentation struct {
		label, logo       string
		provider, missing bool
	}
	current := ui.NewMemo(func() presentation {
		id := selection.Get()
		for _, choice := range picker.choices {
			if choice.value == id {
				return presentation{label: a.t(choice.label)}
			}
		}
		if selected := controller.selectedModel(); selected.Label != "" {
			provider := controller.selectedProvider()
			return presentation{label: selected.Label, logo: provider.Logo, provider: provider.ID != ""}
		}
		return presentation{label: id, missing: id != ""}
	})
	trigger.Children(func() {
		ui.Show(func() bool { return current.Get().provider }, func() {
			ui.DynamicOn(func() string { return current.Get().logo }, func(logo string) { providerLogo(logo, 16) })
		})
		ui.Show(func() bool { return current.Get().missing }, func() {
			ui.Text(tr("Unavailable")).Style(s.NoShrink(true))
		})
		ui.Text(func() string { return current.Get().label }).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
		icon("alt-arrow-down", 13)
	}).OnClick(func() {
		open := !state.modelMenuOpen()
		if open {
			state.modelQuery, state.modelProvider = "", ""
			state.modelSearchOpen = false
			controller.openModelList()
		}
		state.setModelMenu(open)
	})
	controller.modelPopover(trigger)
}
