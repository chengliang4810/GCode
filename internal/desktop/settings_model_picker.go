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
	selectID    func(string)
}

func (a *composerController) modelChoices() contracts.ModelChoices {
	if a.picker != nil {
		return contracts.ModelChoices{Providers: a.picker.providers, Models: a.picker.models}
	}
	return a.state.ChoicesFor(a.promptProjectID(a.sessionID))
}

func (a *composerController) pickerProviders() []contracts.Provider {
	return a.modelChoices().Providers
}

func (a *composerController) pickerModels() []contracts.Model {
	return a.modelChoices().Models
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
