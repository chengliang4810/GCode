package desktop

import (
	"math"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// modelCatalogStatus returns the catalog status this composer shows. The
// aggregate status may describe local agents while this composer targets
// another device, so the provider details own availability.
func (a *composerController) modelCatalogStatus() contracts.ModelCatalogStatus {
	status := a.state.ModelCatalog.State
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
	return a.modelCatalogStatus() == contracts.CatalogLoading && len(a.state.Models) == 0
}

// modelCatalogReplacesList reports whether the catalog panel stands in for the
// model list. A loading catalog keeps an existing list.
func (a *composerController) modelCatalogReplacesList() bool {
	switch a.state.ModelCatalog.State {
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
			ui.Text(a.state.ModelCatalog.Error).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Readable(a.palette.Danger)))
			secondaryButton(tr("Retry")).OnClick(func() { a.dispatch(contracts.Command{Kind: "catalog.retry"}) })
		})
	case contracts.CatalogNoAgents:
		ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(8), s.Align(s.Center)).Children(func() {
			icon("terminal", 20)
			if a.state.Runtime != nil {
				ui.Text(tr("Add your provider to start a conversation.")).Style(s.FontSize(design.TextSize(design.TextBase)))
				textButton(tr("Add provider")).OnClick(func() { a.navigate("settings/Providers") })
			} else {
				ui.Text(tr("No models configured")).Style(s.FontSize(design.TextSize(design.TextBase)))
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("Configure a provider and enable a model in Settings.")).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted), s.TextAlign(s.Center))
			}
		})
	default:
		return false
	}
	return true
}

func (a *composerController) modelNoAgents() bool {
	switch a.state.ModelCatalog.State {
	case contracts.CatalogLoading, contracts.CatalogError:
		return false
	}
	for _, provider := range a.state.Providers {
		if a.modelProviderAvailable(provider.ID) {
			return false
		}
	}
	return true
}

func (a *composerController) modelTarget() string {
	if a.side != nil {
		if target := a.currentSession().DeviceID; target != "" {
			return target
		}
	} else if a.deviceID != "" {
		return a.deviceID
	}
	for _, device := range a.state.Devices {
		if device.Current {
			return device.ID
		}
	}
	return "local"
}

func (a *composerController) modelProviderDetails(id string) contracts.ProviderDetails {
	if id == contracts.VirtualRouteProviderID {
		return contracts.ProviderDetails{ProviderID: id, Installed: true, Enabled: true}
	}
	target := a.modelTarget()
	for _, provider := range a.state.Integrations.Providers {
		if provider.TargetID == target && provider.ProviderID == id {
			return provider
		}
	}
	return contracts.ProviderDetails{}
}

func (a *composerController) modelProviderAvailable(id string) bool {
	provider := a.modelProviderDetails(id)
	return provider.Installed && provider.Enabled
}

func (a *composerController) modelProviderOffered(provider contracts.Provider) bool {
	if a.picker != nil {
		return true
	}
	details := a.modelProviderDetails(provider.ID)
	return details.Installed && (details.Enabled || a.sessionID != "" && provider.ID == a.selectedModel().ProviderID)
}

func (a *composerController) restoreModelSelection() {
	a.modelSelectionInvalid = false
	if a.sessionID != "" {
		// A route is a user choice, not a hint to silently switch the current
		// conversation to another provider. When the host deletes or empties it,
		// clear only the invalid selection; the draft and history remain intact.
		if contracts.IsVirtualModel(a.modelID) && !a.virtualRouteAvailable(a.modelID) {
			a.modelID, a.reasoning = "", ""
			a.modelSelectionInvalid = true
		}
		return
	}
	if contracts.IsVirtualModel(a.modelID) && !a.virtualRouteAvailable(a.modelID) {
		a.modelID, a.reasoning = "", ""
		a.modelSelectionInvalid = true
		return
	}
	if current := a.selectedModel(); current.ID != "" {
		if a.modelProviderAvailable(current.ProviderID) {
			return
		}
	}
	if len(a.state.Models) == 0 && (a.state.ModelCatalog.State == contracts.CatalogLoading || a.state.ModelCatalog.State == contracts.CatalogError) {
		return
	}
	a.modelID, a.reasoning = "", ""
	preferred := a.state.Settings.ModelPicker.ProviderID
	remembered := a.state.Settings.ModelPicker.Selections[preferred]
	if contracts.IsVirtualModel(remembered.ModelID) && !a.virtualRouteAvailable(remembered.ModelID) {
		a.modelID, a.reasoning = "", ""
		a.modelSelectionInvalid = true
		return
	}
	for _, provider := range a.state.Providers {
		if !a.modelProviderAvailable(provider.ID) || provider.ID != preferred {
			continue
		}
		for _, model := range a.state.Models {
			if model.ProviderID == preferred && model.ID == remembered.ModelID {
				a.modelID, a.reasoning = model.ID, remembered.Reasoning
				a.normalizeReasoning()
				return
			}
		}
		for _, model := range a.state.Models {
			if model.ProviderID == preferred {
				a.modelID = model.ID
				a.normalizeReasoning()
				return
			}
		}
	}
	for _, provider := range a.state.Providers {
		if !a.modelProviderAvailable(provider.ID) {
			continue
		}
		for _, model := range a.state.Models {
			if model.ProviderID == provider.ID {
				a.modelID = model.ID
				a.normalizeReasoning()
				return
			}
		}
	}
}

func (a *composerController) virtualRouteAvailable(id string) bool {
	if !contracts.IsVirtualModel(id) {
		return true
	}
	routeID := id[len(contracts.VirtualRouteProviderID):]
	for _, route := range a.state.VirtualRoutes {
		if route.ID == routeID {
			return len(route.Members) > 0
		}
	}
	return false
}

// modelSkeletonPeriod is the shared breathing cycle of every ghost row.
const modelSkeletonPeriod = 2 * time.Second

// Ghost labels follow popover.rs::skeleton_menu_rows. Layout and timing use
// native boxes and the window clock; no task is started from rendering.
func (a *composerController) modelSkeleton() {
	c := ui.Current()
	root := ui.Column().Style(s.Width(s.Fill), s.Padding(6, 4), s.Gap(8))
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	start := ui.Local(root, "pulse-start", func() time.Time { return c.Now() })
	// A dense list breathes in lockstep: every ghost shares one phase over a
	// two-second cycle, so the rows read as one placeholder instead of a wave.
	phase := float64(c.Now().Sub(*start)) / float64(modelSkeletonPeriod)
	opacity := float32(.55)
	if !a.reduceMotion() {
		opacity = .35 + .4*float32((1-math.Cos(2*math.Pi*phase))/2)
	}
	root.Children(func() {
		widths := [4]float32{42, 58, 48, 66}
		for i := 0; i < 5; i++ {
			// TODO(mygo 1.0): .WidthPercent(widths[i%4]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Background(a.palette.Text.Alpha(.05)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Height(14), s.Width(s.Percent(widths[i%4])), s.Radius(7), s.Background(a.palette.Text.Alpha(.05)), s.Opacity(opacity))
		}
	})
	if !a.reduceMotion() {
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(time.Second / 30)
	}
}
