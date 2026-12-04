package desktop

import (
	"gcode/internal/contracts"
	"gcode/internal/designsystem"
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
	a.modelMenu = false
	a.picker.selectID(id)
}

func (a *App) renderSettingsModelPicker(c *ui.Context, id string, width float32, picker settingsModelPicker) {
	trigger := designsystem.SelectButton(c.Key("settings-model-trigger")).Label(picker.label)
	if width > 0 {
		trigger.Width(width)
	} else {
		trigger.FillWidth()
	}
	state := ui.Local(trigger, "picker", func() composerControls { return composerControls{} })
	state.modelID = id
	controller := &composerController{App: a, composerControls: state, picker: &picker}
	label := id
	found := false
	for _, choice := range picker.choices {
		if choice.value == id {
			label = tr(c, choice.label)
			found = true
		}
	}
	if selected := controller.selectedModel(); selected.Label != "" {
		label = selected.Label
		found = true
	}
	trigger.Children(func() {
		if provider := controller.selectedProvider(); provider.ID != "" {
			providerLogo(c, provider.Logo, 16)
		}
		if !found && id != "" {
			ui.Text(c, tr(c, "Unavailable")).Shrink(0)
		}
		ui.Text(c, label).Grow(1).MinWidth(0).SingleLine()
		icon(c, "alt-arrow-down", 13)
	}).OnClick(func() {
		state.modelMenu = !state.modelMenu
		if state.modelMenu {
			state.modelQuery, state.modelProvider = "", ""
			state.modelSearchOpen = false
			controller.openModelList()
		}
	})
	controller.modelPopover(c, trigger)
}
