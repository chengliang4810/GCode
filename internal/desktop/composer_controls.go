package desktop

import (
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// composerControls is UI/configuration state, shared by the central and side
// composers. It owns no service, goroutine, settings transaction or window.
type composerControls struct {
	prompt                              promptEditor
	modelID, reasoning                  string
	modelQuery, modelProvider           string
	modelMenu                           *ui.Signal[bool]
	effortMenu                          *ui.Signal[bool]
	modelSearchOpen                     bool
	modelSelectionInvalid               bool
	modelRowsRevision                   *ui.Signal[uint64]
	modelScrollRequest                  *ui.Signal[uint64]
	modelFirstVisible, modelLastVisible int
	modelCursor                         int
	modelSearch                         composerInputState
	effortValue                         float64
	effortMotion                        effortMotion
}

// composerController binds reusable native controls to one captured session.
// The root App remains the only owner of backend dispatch and settings writes.
type composerController struct {
	*App
	*composerControls
	sessionID  string
	pendingNew bool
	side       *sideComposerState
	picker     *settingsModelPicker
}

func (a *App) centralControls() *composerController {
	return &composerController{App: a, composerControls: &a.composerControls, sessionID: a.sessionID, pendingNew: a.pendingNew}
}

func (a *App) sideControls(id string, state *sideComposerState) *composerController {
	return &composerController{App: a, composerControls: &state.composerControls, sessionID: id, side: state}
}

func (a *composerController) currentSession() contracts.Session {
	for _, session := range a.state.Sessions {
		if session.ID == a.sessionID {
			return session
		}
	}
	return contracts.Session{}
}

func (a *composerController) selectedModel() contracts.Model {
	for _, model := range a.pickerModels() {
		if model.ID == a.modelID {
			return model
		}
	}
	return contracts.Model{}
}

func (a *composerController) modelLabel() string {
	if a.modelSelectionInvalid || a.invalidVirtualRouteSelection() {
		return a.t("Please select a model")
	}
	if a.sessionID == "" && a.modelNoAgents() {
		return a.t("Configure models")
	}
	if model := a.selectedModel(); model.Label != "" {
		return model.Label
	}
	return a.t("Select model")
}

func (a *composerController) invalidVirtualRouteSelection() bool {
	id := a.modelID
	if id == "" && a.sessionID != "" {
		id = a.currentSession().ModelID
	}
	return contracts.IsVirtualModel(id) && !a.virtualRouteAvailable(id)
}

func (a *composerController) selectedProvider() contracts.Provider {
	for _, provider := range a.pickerProviders() {
		if provider.ID == a.selectedModel().ProviderID {
			return provider
		}
	}
	return contracts.Provider{}
}

func (a *App) runtimeModelLabel(model contracts.Model) string {
	for _, provider := range a.state.Providers {
		if provider.ID == model.ProviderID {
			return provider.Name + "/" + model.Label
		}
	}
	return model.Label
}

func (a *composerController) controlLabel(label string) string {
	if a.side != nil {
		return a.t(label) + a.t(" in ") + a.currentSession().Title
	}
	return a.t(label)
}

// composerControlHeight keeps the model and reasoning triggers large enough
// for the effective interface font while preserving the compact 32px default.
func composerControlHeight() float32 {
	return designsystem.ComposerTriggerHeight()
}

func (a *composerController) normalizeReasoning() {
	model := a.selectedModel()
	if a.state.Runtime != nil {
		if a.reasoning == "" && len(model.ReasoningLevels) > 0 {
			a.reasoning = model.ReasoningLevels[0]
		}
		return
	}
	if len(model.ReasoningLevels) == 0 {
		a.reasoning = ""
		return
	}
	for _, level := range model.ReasoningLevels {
		if level == a.reasoning {
			return
		}
	}
	a.reasoning = model.ReasoningLevels[0]
	for _, level := range model.ReasoningLevels {
		if level == "High" {
			a.reasoning = level
			break
		}
	}
}

func (a *composerController) modelChanged() {
	if a.side == nil {
		a.App.modelChanged()
		return
	}
	a.normalizeReasoning()
	if model := a.selectedModel(); model.ID != "" {
		if a.state.Settings.ModelPicker.Selections == nil {
			a.state.Settings.ModelPicker.Selections = make(map[string]contracts.ModelSelection)
		}
		a.state.Settings.ModelPicker.Selections[model.ProviderID] = contracts.ModelSelection{ModelID: model.ID, Reasoning: a.reasoning}
		a.state.Settings.ModelPicker.ProviderID = model.ProviderID
		a.saveSettings()
	}
	model, reasoning := a.modelID, a.reasoning
	a.saveComposerConfig(&contracts.SessionUpdate{ID: a.sessionID, ModelID: &model, ReasoningLevel: &reasoning})
}

func (a *composerController) saveComposerConfig(update *contracts.SessionUpdate) {
	command := contracts.Command{Kind: "session.update", Session: update}
	if a.side != nil {
		a.side.configSequence++
		command.Version = a.side.configSequence
		if a.side.configPending == nil {
			a.side.configPending = make(map[uint64]bool)
		}
		a.side.configPending[command.Version] = true
	}
	a.dispatch(command)
}

func (s *composerControls) modelMenuSignal() *ui.Signal[bool] {
	if s.modelMenu == nil {
		s.modelMenu = ui.NewSignal(false)
	}
	return s.modelMenu
}

func (s *composerControls) modelMenuOpen() bool {
	return s.modelMenu != nil && s.modelMenu.Get()
}

func (s *composerControls) setModelMenu(open bool) {
	s.modelMenuSignal().Set(open)
}

func (s *composerControls) effortMenuSignal() *ui.Signal[bool] {
	if s.effortMenu == nil {
		s.effortMenu = ui.NewSignal(false)
	}
	return s.effortMenu
}

func (s *composerControls) effortMenuOpen() bool {
	return s.effortMenu != nil && s.effortMenu.Get()
}

func (s *composerControls) setEffortMenu(open bool) {
	s.effortMenuSignal().Set(open)
}

func (a *composerController) modelTrigger(observePanel ...func(ui.Element)) ui.Element {
	label := "Select model"
	manageModels := a.sessionID == "" && a.modelNoAgents()
	if manageModels {
		label = "Configure models"
	}
	if a.modelSelectionInvalid || a.invalidVirtualRouteSelection() {
		label = "Please select a model"
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	button := designsystem.ComposerTrigger(designsystem.ComposerModelTrigger, a.modelMenuOpen(), a.palette.Hover).Key("model-trigger").
		Label(tr(a.controlLabel(label)))
	visibleLabel := a.modelLabel()
	var identity string
	if model := a.selectedModel(); model.ID != "" && !manageModels {
		identity = model.Label
		if provider := a.selectedProvider(); provider.Name != "" {
			identity = provider.Name + ", " + model.Label
		}
		button.Value(identity)
		if identity != visibleLabel {
			button.Tooltip(identity)
		}
	}
	button.Children(func() {
		if !manageModels && a.selectedProvider().ID != "" {
			providerLogo(a.selectedProvider().Logo, 16)
		}
		text := ui.Text(visibleLabel).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.FontSize(design.TextSize(design.TextBase)), s.FontWeight(500))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if identity == "" || identity == visibleLabel {
			// TODO(mygo 1.0): ui.TooltipWhenTruncated is not in 1.0: see docs/ui/migration.md
			text.TooltipTruncated()
		}
	})
	button.OnClick(func() {
		if manageModels {
			a.openModelSettings()
			return
		}
		open := !a.modelMenuOpen()
		if open {
			a.setEffortMenu(false)
			a.modelQuery = ""
			a.modelSearchOpen = false
			a.modelProvider = ""
			a.openModelList()
		}
		a.setModelMenu(open)
	})
	a.modelPopover(button, observePanel...)
	return button
}

// Root shell entry points delegate to the central composer.
func (a *App) modelRows() []modelRow  { return a.centralControls().modelRows() }
func (a *App) modelNoAgents() bool    { return a.centralControls().modelNoAgents() }
func (a *App) restoreModelSelection() { a.centralControls().restoreModelSelection() }
