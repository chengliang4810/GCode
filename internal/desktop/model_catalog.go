package desktop

import (
	"math"
	"slices"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// modelCatalogStatus returns the catalog status this composer shows. The
// aggregate status may describe local agents while this composer targets
// another device, so the provider details own availability.
func (a *composerController) pickerCatalog() contracts.ModelCatalogState {
	choices := a.modelChoices()
	if choices.Error != "" {
		return contracts.ModelCatalogState{State: contracts.CatalogError, Error: choices.Error}
	}
	if len(choices.Models) > 0 && len(a.state.Models) == 0 {
		return contracts.ModelCatalogState{State: contracts.CatalogReady}
	}
	return a.state.ModelCatalog
}

func (a *composerController) retryModelCatalog() {
	refresh := contracts.RefreshModelCatalog{}
	if a.modelChoices().Error != "" {
		refresh.ProjectID = a.promptProjectID(a.sessionID)
	}
	a.dispatch(refresh)
}

func (a *composerController) modelCatalogStatus() contracts.ModelCatalogStatus {
	status := a.pickerCatalog().State
	if status != contracts.CatalogLoading && status != contracts.CatalogError && a.modelNoAgents() {
		if a.sessionID != "" && a.selectedModel().ID != "" {
			return contracts.CatalogReady
		}
		return contracts.CatalogNoAgents
	}
	if status == contracts.CatalogNoAgents {
		// The catalog's aggregate status may describe local agents while this
		// composer targets another device. Its provider details own availability.
		return contracts.CatalogReady
	}
	return status
}

// modelCatalogSkeleton reports whether the picker waits for the remote
// catalog. The model list comes from the local provider configuration and never
// waits for the network, so a refresh only shows a skeleton while no model is
// configured at all.
func (a *composerController) modelCatalogSkeleton() bool {
	return a.modelCatalogStatus() == contracts.CatalogLoading && len(a.pickerModels()) == 0
}

// modelCatalogReplacesList reports whether the catalog panel stands in for the
// model list. A loading catalog keeps an existing list.
func (a *composerController) modelCatalogReplacesList() bool {
	switch a.pickerCatalog().State {
	case contracts.CatalogReady, "":
		return false
	case contracts.CatalogLoading:
		return a.modelCatalogSkeleton()
	}
	return true
}

func (a *composerController) modelCatalogState(budget float32) bool {
	// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	switch a.modelCatalogStatus() {
	case contracts.CatalogLoading:
		if !a.modelCatalogSkeleton() {
			return false
		}
		ui.Column().Style(s.Width(s.Fill), s.Height(min(float32(144), budget)), s.Padding(8)).Label(tr("Loading models")).Children(func() { a.modelSkeleton() })
	case contracts.CatalogError:
		ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(6)).Children(func() {
			// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(a.pickerCatalog().Error).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Readable(a.palette.Danger)))
			secondaryButton(tr("Retry")).OnClick(a.retryModelCatalog)
		})
	case contracts.CatalogNoAgents:
		ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8), s.Align(s.Center)).Children(func() {
			icon("terminal", 20)
			ui.Text(tr("Add your provider to start a conversation.")).Style(s.FontSize(design.TextSize(design.TextBase)))
			textButton(tr("Add provider")).OnClick(func() { a.navigate("settings/Providers") })
		})
	default:
		return false
	}
	return true
}

func (a *composerController) modelNoAgents() bool {
	switch a.pickerCatalog().State {
	case contracts.CatalogLoading, contracts.CatalogError:
		return false
	}
	for _, provider := range a.pickerProviders() {
		if provider.Enabled {
			return false
		}
	}
	return true
}

func (a *composerController) modelProviderAvailable(id string) bool {
	for _, p := range a.pickerProviders() {
		if p.ID == id {
			return p.Enabled
		}
	}
	return false
}

func (a *composerController) modelProviderOffered(provider contracts.Provider) bool {
	return a.picker != nil || provider.Enabled || (a.sessionID != "" && provider.ID == a.selectedModel().ProviderID)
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
	choices := a.modelChoices()
	if len(choices.Models) == 0 && choices.Error == "" && (a.pickerCatalog().State == contracts.CatalogLoading || a.pickerCatalog().State == contracts.CatalogError) {
		return
	}
	selection := choices.Preferred(a.state.Settings.ModelPicker)
	a.modelID, a.reasoning = selection.ModelID, selection.Reasoning
	a.normalizeReasoning()
}

// modelSkeletonPeriod is the shared breathing cycle of every ghost row.
const modelSkeletonPeriod = 2 * time.Second

// Ghost labels follow popover.rs::skeleton_menu_rows. Layout and timing use
// native boxes and the window clock; no task is started from rendering.
func (a *composerController) modelSkeleton() {
	c := ui.Current()
	root := ui.Column().Style(s.Width(s.Fill), s.Padding(6, 4), s.Gap(8))
	start := c.Now()
	opacity := ui.NewSignal(float32(.55))
	if !a.reduceMotion() && !c.Instant() {
		ui.OnFrame(func(frame ui.Frame) bool {
			phase := float64(frame.Now.Sub(start)) / float64(modelSkeletonPeriod)
			opacity.Set(.35 + .4*float32((1-math.Cos(2*math.Pi*phase))/2))
			return true
		})
	}
	root.Children(func() {
		widths := [4]float32{42, 58, 48, 66}
		for i := 0; i < 5; i++ {
			// TODO(mygo 1.0): .WidthPercent(widths[i%4]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Background(a.palette.Text.Alpha(.05)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Height(14), s.Width(s.Percent(widths[i%4])), s.Radius(7), s.Background(a.palette.Text.Alpha(.05)), s.Opacity(opacity.Get))
		}
	})
}
