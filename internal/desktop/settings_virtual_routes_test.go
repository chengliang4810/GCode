package desktop

import (
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func virtualRouteLayoutApp(t *testing.T) *App {
	t.Helper()
	app, _ := settingsTestApp(t)
	app.state.Providers = []contracts.Provider{{ID: "provider-a", Name: "Provider A", Enabled: true}}
	app.state.Models = []contracts.Model{
		{ID: "provider-a/alpha", ProviderID: "provider-a", Label: "Alpha"},
		{ID: "provider-a/beta", ProviderID: "provider-a", Label: "Beta"},
	}
	app.state.VirtualRoutes = []contracts.VirtualRoute{
		{ID: "fable", Name: "fable", Members: []contracts.VirtualRouteMember{{ModelID: "provider-a/alpha"}}},
		{ID: "opus", Name: "opus", Members: []contracts.VirtualRouteMember{{ModelID: "provider-a/beta"}}},
		{ID: "sonnet", Name: "sonnet", Members: []contracts.VirtualRouteMember{{ModelID: "provider-a/alpha"}}},
		{ID: "haiku", Name: "haiku"},
		{ID: "daily", Name: "Daily coding", Members: []contracts.VirtualRouteMember{{ModelID: "provider-a/alpha"}, {ModelID: "provider-a/beta"}}},
	}
	return app
}

func captureVirtualRouteScreenshot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	directory := os.Getenv("GCODE_VIRTUAL_ROUTE_EVIDENCE")
	if directory == "" {
		return
	}
	if err := os.MkdirAll(directory, 0755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(directory, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, tt.Image()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestVirtualRouteCardsWrapAndRemainVisibleAcrossThemes(t *testing.T) {
	for _, tc := range []struct {
		name  string
		width int
		theme string
		dark  bool
	}{
		{name: "wide-light", width: 1320, theme: "gcode-light"},
		{name: "wide-dark", width: 1320, theme: "gcode-dark", dark: true},
		{name: "narrow-light", width: 900, theme: "gcode-light"},
		{name: "narrow-dark", width: 900, theme: "gcode-dark", dark: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := virtualRouteLayoutApp(t)
			app.palette = design.Palette(tc.theme, tc.dark)
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(app.palette.UI())
				app.virtualRouteSettings()
			}, float32(tc.width), 720)
			cards := make([]ui.Rect, 0, len(builtinVirtualRouteIDs))
			for _, id := range builtinVirtualRouteIDs {
				rect, ok := tt.Find(id)
				if !ok || rect.W <= 0 || rect.H <= 0 || rect.X < 0 || rect.X+rect.W > float32(tc.width) {
					t.Fatalf("route card %s is missing or clipped: %+v", id, rect)
				}
				cards = append(cards, rect)
				if !tt.HasText(id) {
					t.Fatalf("missing built-in route name %s", id)
				}
			}
			if tc.width == 1320 {
				for _, rect := range cards[1:] {
					if rect.Y != cards[0].Y {
						t.Fatalf("wide route cards did not share a row: first=%+v other=%+v", cards[0], rect)
					}
					if rect.Y+rect.H != cards[0].Y+cards[0].H {
						t.Fatalf("wide route cards did not share a bottom edge: first=%+v other=%+v", cards[0], rect)
					}
				}
			} else if cards[len(cards)-1].Y <= cards[0].Y {
				t.Fatalf("narrow route cards did not wrap: %v", cards)
			}
			if !tt.HasText("Custom routes") || !tt.HasText("Daily coding") {
				t.Fatal("custom route card is missing")
			}
			captureVirtualRouteScreenshot(t, tt, tc.name+"-cards")
		})
	}
}

func TestVirtualRouteEditorSupportsEmptyBuiltinAliasAndKeyboardOrder(t *testing.T) {
	app := virtualRouteLayoutApp(t)
	route := contracts.VirtualRoute{
		ID: "daily", Name: "Daily coding",
		Members: []contracts.VirtualRouteMember{{ModelID: "provider-a/alpha"}, {ModelID: "provider-a/beta"}},
	}
	app.editVirtualRoute(&route)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		app.virtualRouteEditor()
	}, 900, 720)
	if !tt.HasText("Route members") || !tt.HasText("Alpha") || !tt.HasText("Beta") {
		t.Fatal("route editor did not render the ordered member list")
	}
	if err := tt.Click("Move down Provider A / Alpha"); err != nil {
		t.Fatal(err)
	}
	if got := app.routeEditor.draft.Members[0].ModelID; got != "provider-a/beta" {
		t.Fatalf("keyboard reorder did not move the primary member: %q", got)
	}
	if err := tt.Click("Remove Provider A / Alpha"); err != nil {
		t.Fatal(err)
	}
	if len(app.routeEditor.draft.Members) != 1 || app.routeEditor.draft.Members[0].ModelID != "provider-a/beta" {
		t.Fatalf("member removal changed the wrong row: %+v", app.routeEditor.draft.Members)
	}
	tt.Frame()
	if err := tt.Click("Add a model"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Add a model Provider A / Alpha"); err != nil {
		t.Fatal(err)
	}
	if members := app.routeEditor.draft.Members; len(members) != 2 || members[1].ModelID != "provider-a/alpha" {
		t.Fatalf("adding a model did not append it as a fallback: %+v", members)
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	empty := contracts.VirtualRoute{ID: "fable", Name: "fable"}
	app.editVirtualRoute(&empty)
	tt.Frame()
	if !builtinVirtualRoute(app.routeEditor.draft.ID) || app.routeEditor.draft.Name != "fable" {
		t.Fatal("built-in route identity was not preserved")
	}
	if err := tt.Click("Alias"); err != nil {
		t.Fatal(err)
	}
	tt.Type("deep")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	got := app.virtualRouteByID("fable")
	if app.routeEditor.visibility().Peek() || got.Alias != "deep" || len(got.Members) != 0 {
		t.Fatalf("empty built-in route alias was not saved: %+v", got)
	}
}

func TestRouteOnlyPickerAndInvalidSelectedRouteDoNotFallbackSilently(t *testing.T) {
	app := virtualRouteLayoutApp(t)
	providers, models := app.routePickerProjection()
	if len(providers) != 1 || providers[0].ID != contracts.VirtualRouteProviderID {
		t.Fatalf("file-backed route picker lost its virtual provider: %+v", providers)
	}
	if !slices.ContainsFunc(models, func(model contracts.Model) bool { return model.ID == "virtual:haiku" }) {
		t.Fatalf("file-backed route picker omitted the empty built-in route: %+v", models)
	}
	picker := settingsModelPicker{providers: app.state.Providers, models: app.state.Models, routesOnly: true}
	controller := &composerController{App: app, composerControls: &composerControls{}, picker: &picker}
	if got := controller.pickerProviders(); len(got) != 0 {
		t.Fatalf("route-only picker exposed concrete providers: %+v", got)
	}
	app.state.Providers = append(app.state.Providers, contracts.Provider{ID: contracts.VirtualRouteProviderID, Name: "Virtual routes"})
	app.state.Models = append(app.state.Models, contracts.Model{ID: "virtual:fable", ProviderID: contracts.VirtualRouteProviderID, Label: "fable"})
	picker.providers = app.state.Providers
	picker.models = app.state.Models
	if got := controller.pickerProviders(); len(got) != 1 || got[0].ID != contracts.VirtualRouteProviderID {
		t.Fatalf("route-only picker did not expose the route provider: %+v", got)
	}
	if got := controller.pickerModels(); len(got) != 1 || got[0].ID != "virtual:fable" {
		t.Fatalf("route-only picker exposed a concrete model: %+v", got)
	}
	app.sessionID = "existing"
	app.modelID = "virtual:haiku"
	app.draft = "keep this draft"
	app.state.Settings.General.Language = "zh-CN"
	controller = &composerController{App: app, composerControls: &app.composerControls}
	controller.restoreModelSelection()
	if app.modelID != "" || app.draft != "keep this draft" || app.modelLabel() != "请选择模型" {
		t.Fatalf("invalid selected route was not cleared without losing the draft: model=%q label=%q draft=%q", app.modelID, app.modelLabel(), app.draft)
	}
}
