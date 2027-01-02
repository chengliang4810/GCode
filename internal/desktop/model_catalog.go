package desktop

import (
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The provider configuration owns availability. Refreshing model metadata
// only changes defaults such as context limits and pricing.
func (a *composerController) needsModelSetup() bool {
	choices := a.modelChoices()
	return choices.Error == "" && !slices.ContainsFunc(choices.Providers, a.modelProviderOffered)
}

func (a *composerController) emptyModelList(reason string) {
	if reason != "" {
		projectID := a.promptProjectID(a.sessionID)
		ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(6)).Children(func() {
			ui.Text(tr("Could not load project models.")).Tooltip(reason).Value(reason).
				Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Readable(a.palette.Danger)))
			secondaryButton(tr("Retry")).OnClick(func() {
				a.dispatch(contracts.RefreshModelCatalog{ProjectID: projectID})
			})
		})
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8), s.Align(s.Center)).Children(func() {
		icon("terminal", 20)
		ui.Text(tr("Add your provider to start a conversation.")).Style(s.FontSize(design.TextSize(design.TextBase)))
		textButton(tr("Add provider")).OnClick(a.openModelSettings)
	})
}

func (a *composerController) modelProviderAvailable(id string) bool {
	for _, p := range a.pickerProviders() {
		if p.ID == id {
			return a.modelProviderOffered(p)
		}
	}
	return false
}

func (a *composerController) modelProviderOffered(provider contracts.Provider) bool {
	return provider.Enabled && slices.ContainsFunc(a.pickerModels(), func(m contracts.Model) bool {
		return m.ProviderID == provider.ID && m.ID != ""
	})
}

func (a *composerController) restoreModelSelection() {
	if a.sessionID != "" {
		return
	}
	if current := a.selectedModel(); current.ID != "" && a.modelProviderAvailable(current.ProviderID) {
		if a.reasoning != "" && !slices.Contains(current.ReasoningLevels, a.reasoning) {
			a.reasoning = ""
			a.normalizeReasoning()
		}
		return
	}
	selection := a.modelChoices().Preferred(a.state.Settings.ModelPicker)
	a.modelID, a.reasoning = selection.ModelID, selection.Reasoning
	a.normalizeReasoning()
}
