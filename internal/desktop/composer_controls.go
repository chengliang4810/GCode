package desktop

import (
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/worklayout"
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
	pane       worklayout.PaneID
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
	return contracts.ModelByID(a.pickerModels(), a.modelID)
}

func (a *composerController) modelLabel() string {
	if a.invalidModelSelection() {
		return a.t("Please select a model")
	}
	if a.needsModelSetup() {
		return a.t("Configure models")
	}
	if model := a.selectedModel(); model.Label != "" {
		return model.Label
	}
	return a.t("Select model")
}

func (a *composerController) invalidModelSelection() bool {
	id := a.modelID
	if id == "" && a.sessionID != "" {
		id = a.currentSession().ModelID
	}
	return id != "" && len(a.pickerModels()) != 0 && contracts.ModelByID(a.pickerModels(), id).ID == ""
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
	return modelProviderLabel(a.state.Providers, model)
}

func modelProviderLabel(providers []contracts.Provider, model contracts.Model) string {
	for _, provider := range providers {
		if provider.ID == model.ProviderID {
			return provider.Name + "/" + model.Label
		}
	}
	return model.Label
}

// A split composer promotes its own session before a window-level action.
func (a *composerController) forInteraction() *composerController {
	if a.pane == "" {
		return a
	}
	a.activatePane(a.pane)
	return a.centralControls()
}

func (a *composerController) controlLabel(label string) string {
	if a.side != nil || a.pane != "" {
		return a.t(label) + a.t(" in ") + a.currentSession().Title
	}
	return a.t(label)
}

// composerControlHeight keeps the model and reasoning triggers large enough
// for the effective interface font while preserving the compact 32px default.
func composerControlHeight() float32 {
	return designsystem.ComposerTriggerHeight()
}

// composerControlReserveWidth is used only by the editor's wrap calculation.
// The visible action row keeps its content width and right anchor. Its reserve
// must remain independent from the selected model label so session changes do
// not feed a new width back into the editor.
func composerControlReserveWidth(width float32, editing bool) float32 {
	if editing || width <= 0 {
		return 0
	}
	return min(width*.45, 300)
}

func (a *composerController) normalizeReasoning() {
	if a.reasoning != "" {
		return
	}
	if levels := a.selectedModel().ReasoningLevels; len(levels) > 0 {
		a.reasoning = levels[0]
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
	a.saveComposerConfig(contracts.UpdateSession{ID: a.sessionID, ModelID: &model, ReasoningLevel: &reasoning})
}

func (a *composerController) saveComposerConfig(command contracts.UpdateSession) {
	state := a.side
	if state == nil {
		a.dispatch(command)
		return
	}
	state.configPending++
	a.dispatchWithResult(command, func(err error) bool {
		state.configPending--
		if state != a.sideComposers[command.ID] || err == nil {
			return true
		}
		if state.configPending == 0 {
			if i := a.state.SessionIndex(command.ID); i >= 0 {
				session := a.state.Sessions[i]
				state.modelID, state.reasoning = session.ModelID, session.ReasoningLevel
			}
		}
		state.setFailure(err.Error())
		return true
	})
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
	revision, _ := a.modelListSignals()
	manageModels := func() bool { return a.needsModelSetup() }
	type triggerState struct {
		label, text, identity, logo string
		hasLogo                     bool
	}
	current := ui.NewMemo(func() triggerState {
		a.transcriptUpdates().Get()
		revision.Get()
		view := triggerState{label: "Select model", text: a.modelLabel()}
		if manageModels() {
			view.label = "Configure models"
		}
		if a.invalidModelSelection() {
			view.label = "Please select a model"
		}
		if model := a.selectedModel(); model.ID != "" && !manageModels() {
			provider := a.selectedProvider()
			view.identity = model.Label
			view.logo, view.hasLogo = provider.Logo, provider.ID != ""
			if provider.Name != "" {
				view.identity = provider.Name + ", " + model.Label
			}
		}
		return view
	})
	button := designsystem.ComposerTrigger(designsystem.ComposerModelTrigger, false, a.palette.Hover).Key("model-trigger").
		Style(s.When(a.modelMenuOpen, s.Background(a.palette.Hover))).
		Label(func() string { return a.t(a.controlLabel(current.Get().label)) }).
		Value(func() string { return current.Get().identity }).
		Tooltip(func() string {
			view := current.Get()
			if view.identity != view.text {
				return view.identity
			}
			return ""
		})
	button.Children(func() {
		ui.Show(func() bool { return current.Get().hasLogo }, func() {
			ui.DynamicOn(func() string { return current.Get().logo }, func(logo string) { providerLogo(logo, 16) })
		})
		ui.Text(func() string { return current.Get().text }).
			Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.FontSize(design.TextSize(design.TextBase)), s.FontWeight(500)).
			TooltipTruncated()
	})
	if a.pane != "" {
		button.Key("pane-model:" + string(a.pane))
	}
	button.OnClick(func() {
		target := a.forInteraction()
		if manageModels() {
			target.openModelSettings()
			return
		}
		open := !target.modelMenuOpen()
		if open {
			target.setEffortMenu(false)
			target.modelQuery = ""
			target.modelSearchOpen = false
			target.modelProvider = ""
			target.openModelList()
		}
		target.setModelMenu(open)
	})
	a.modelPopover(button, observePanel...)
	return button
}

// Root shell entry points delegate to the central composer.
func (a *App) modelRows() []modelRow  { return a.centralControls().modelRows() }
func (a *App) needsModelSetup() bool  { return a.centralControls().needsModelSetup() }
func (a *App) restoreModelSelection() { a.centralControls().restoreModelSelection() }
