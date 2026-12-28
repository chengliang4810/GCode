package desktop

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/model"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestModelSearchFontAndLineHeightFollowPreference(t *testing.T) {
	for _, size := range []float32{13, 16, 20} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			a := modelListSurfaceTestApp(t, "dark")
			a.modelSearchOpen = true
			var expectedAdvance float32
			tt := ui.NewTester(func() {
				c := ui.Current()
				a.palette = design.Palette("gcode-dark", true)
				theme := a.palette.UI()
				theme.FontSize = size
				c.SetTheme(theme)
				c.SetMotion(ui.MotionReduced)
				c.DisableAnimations()
				c.Root().Style(s.Background(a.palette.Shell), s.Font(theme.Font), s.FontSize(theme.FontSize), s.TextColor(a.palette.Text))
				design.ApplyReferenceTypography()
				features := ""
				if runtime.GOOS == "windows" {
					features = "kern=0"
				}
				expectedAdvance = c.ShapeText("MMMM", s.Of(s.Font(theme.Font), s.FontSize(size), s.FontWeight(500), s.FontFeatures(features)), 0).Width
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24), s.Justify(s.End)).Children(func() {
					ui.Row().Style(s.Height(48), s.Width(s.Fill), s.Align(s.Center)).Children(func() { a.centralControls().modelTrigger() })
				})
			}, 840, 560)
			tt.Advance(time.Second)
			search, ok := tt.Find("Search models")
			start, focused := tt.TextCaret()
			if !ok || !focused || math.Abs(float64(search.H-size*1.5)) > 1 || math.Abs(float64(start.H-size*1.5)) > 1 {
				t.Fatalf("ComposerTextElement's measured px line changed with UIFont %g: search=%+v caret=%+v", size, search, start)
			}
			tt.Type("MMMM")
			end, focused := tt.TextCaret()
			if !focused || a.modelQuery != "MMMM" || math.Abs(float64(end.X-start.X-expectedAdvance)) > 1 {
				t.Fatalf("native search did not use the selected pixel size: UIFont=%g start=%+v end=%+v advance=%g query=%q", size, start, end, expectedAdvance, a.modelQuery)
			}
			writeModelSurfaceEvidence(t, fmt.Sprintf("search-uifont-%g", size), tt, map[string]any{"scope": "headless native editor regression; selected pixel font size with relative line height", "uiFontSize": size, "search": search, "caretBeforeTyping": start, "caretAfterTyping": end, "expectedTypedAdvance": expectedAdvance})
		})
	}
}

func modelListSurfaceTestApp(t *testing.T, appearance string) *App {
	t.Helper()
	a := testApp(t)
	savePickerProvider(t, a, "local", "OpenAI", []model.Model{
		{ID: "GPT-5.4", ReasoningLevels: []string{"low", "medium", "high", "xhigh"}},
		{ID: "GPT-5.3 Codex"},
		{ID: "GPT-5.2"},
		{ID: "GPT-5.1 Codex Mini"},
	})
	a.apply(desktopSnapshot(t, a.service))
	a.state.Settings.Appearance.Mode = appearance
	a.state.Settings.Appearance.ThemeID = "gcode-" + appearance
	a.state.Settings.Appearance.Surface = "opaque"
	a.modelID = ""
	a.restoreModelSelection()
	a.setModelMenu(true)
	a.setEffortMenu(false)
	a.modelCursor = 0
	return a
}

func TestModelPickerSupplierNamesAndSeparateCards(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			a := modelListSurfaceTestApp(t, appearance)
			a.state.Models[0].Label = "deepseek-v4.1-flash-long-model-name"
			tt := ui.NewTester(a.View, 900, 600)
			tt.Advance(time.Second)
			panel, panelOK := tt.Find("Model picker")
			settings, settingsOK := tt.Find("Model management")
			provider, providerOK := tt.Find("OpenAI")
			row, rowOK := tt.Find("GPT-5.3 Codex")
			if !panelOK || !settingsOK || !providerOK || !rowOK {
				t.Fatalf("missing picker controls: %v", tt.Texts())
			}
			trigger, triggerOK := tt.Find("Select model")
			if !triggerOK || provider.W+10 < trigger.W {
				t.Fatalf("supplier card is narrower than trigger: provider=%+v trigger=%+v", provider, trigger)
			}
			if settings.Y < provider.Y+provider.H || !(row.X > provider.X+provider.W || row.X+row.W < provider.X) || settings.Y+settings.H > panel.Y+panel.H {
				t.Fatalf("invalid supplier/model cards: panel=%+v management=%+v provider=%+v row=%+v", panel, settings, provider, row)
			}
			if !tt.HasText("OpenAI") {
				t.Fatal("supplier name must be visible")
			}
			if _, ok := tt.Find("Search models"); ok {
				t.Fatal("small catalog should remain a plain menu")
			}
			for _, text := range tt.Texts() {
				if strings.Contains(text, "Ctrl+") && text != paletteShortcut("Mod+N") {
					t.Fatalf("unwanted text %q", text)
				}
			}
			if _, ok := tt.Find("Favorites"); ok {
				t.Fatal("favorites remains")
			}
			if _, ok := tt.Find("Edit model GPT-5.2"); ok {
				t.Fatal("per-model settings button remains")
			}
			writeModelSurfaceEvidence(t, "supplier-cards-"+appearance, tt, map[string]any{"scope": "implementation layout regression; no pixel parity claim"})
			tt.Key(ui.Cmd, ui.KeyF)
			tt.Type("5.3")
			tt.Key(0, ui.KeyEnter)
			if a.modelID != "local/GPT-5.3 Codex" || a.modelMenuOpen() {
				t.Fatal("search selection did not commit and dismiss")
			}
		})
	}
}

func TestModelPickerProviderScrollKeepsSettingsFixed(t *testing.T) {
	a := testApp(t)
	for index := 0; index < 30; index++ {
		id := fmt.Sprintf("provider-%02d", index)
		savePickerProvider(t, a, id, id, []model.Model{{ID: id + " model"}})
	}
	a.apply(desktopSnapshot(t, a.service))
	tt := ui.NewTester(a.View, 900, 600)
	if err := openTestModelList(tt, "Select model"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	settings, _ := tt.Find("Model management")
	panel, _ := tt.Find("Model picker")
	first, _ := tt.Find("provider-00")
	tt.Scroll(ui.Point{X: first.X + first.W/2, Y: first.Y + first.H/2}, 0, 2000)
	last, ok := tt.Find("provider-29")
	if !ok || last.Y < panel.Y || last.Y+last.H > settings.Y {
		t.Fatalf("last provider did not scroll into the middle rail: %+v", last)
	}
	if got, _ := tt.Find("Model management"); got != settings {
		t.Fatal("provider scroll moved settings entry")
	}
}

func TestSmallModelMenuKeyboardSelection(t *testing.T) {
	a := modelListSurfaceTestApp(t, "light")
	tt := ui.NewTester(a.View, 900, 600)
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if a.modelID != "local/GPT-5.3 Codex" || a.modelMenuOpen() {
		t.Fatalf("plain menu keyboard selection failed: model=%s open=%v", a.modelID, a.modelMenuOpen())
	}
}

func TestModelCatalogMenuFollowsTriggerWhenFlipped(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		for _, y := range []float32{20, 530} {
			t.Run(fmt.Sprintf("%s/y%g", mode, y), func(t *testing.T) {
				a := modelSurfaceTestApp(t, mode)
				a.state.Models = nil
				a.modelID = ""
				a.state.ModelCatalog = contracts.ModelCatalogState{State: contracts.CatalogLoading}
				a.setEffortMenu(false)
				tt := ui.NewTester(func() {
					ui.Current().SetTheme(design.Palette("gcode-"+mode, mode == "dark").UI())
					ui.Row().Style(s.Position(s.Absolute), s.Left(390), s.Top(y)).Children(func() {
						a.centralControls().modelTrigger()
					})
				}, 900, 600)
				t.Cleanup(tt.Close)
				if err := tt.Click("Select model"); err != nil {
					t.Fatal(err)
				}
				tt.Advance(time.Second)
				trigger, found := tt.Find("Select model")
				item, ok := tt.Find("Model management")
				if !found || !ok || !tt.HasText("Loading models") {
					t.Fatalf("missing catalog menu: %v", tt.Texts())
				}
				gap := trigger.Y - item.Y - item.H
				if y < 300 {
					gap = item.Y - trigger.Y - trigger.H
				}
				if math.Abs(float64(gap-6-design.Controls().PopupPadding)) > 1 {
					t.Fatalf("menu detached from trigger: gap=%g trigger=%+v item=%+v", gap, trigger, item)
				}
			})
		}
	}
}

func TestModelMenuTracksButtonAcrossComposerLayouts(t *testing.T) {
	for _, hero := range []bool{true, false} {
		for _, draft := range []string{"", strings.Repeat("A longer draft\n", 20)} {
			a := modelListSurfaceTestApp(t, "light")
			a.state.Models = a.state.Models[:1]
			a.draft = draft
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(a.palette.UI())
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20), s.Justify(s.End)).Children(func() {
					a.nativeComposerSurface(composerSurfaceProps{
						draft: &a.draft, input: &a.composer, surface: &a.composerSurface,
						controls: a.centralControls(), hero: func() bool { return hero }, widthHint: 736,
						inputLabel: "Draft", attachLabel: "Attach", sendLabel: "Send", stopLabel: "Stop",
						onSend: func(string, string) bool { return false }, onChooseAttach: func() {},
					})
				})
			}, 900, 700)
			tt.Advance(time.Second)
			panel, ok := tt.Find("Model picker")
			provider, _ := tt.Find("OpenAI")
			model, _ := tt.Find("Select model GPT-5.4")
			trigger, triggerOK := tt.Find("Select model")
			if !ok || !triggerOK || math.Abs(float64(trigger.Y-panel.Y-panel.H-6)) > 1 ||
				math.Abs(float64(model.Y-provider.Y)) > 1 {
				t.Fatalf("hero=%t draft=%d: menu=%+v trigger=%+v provider=%+v model=%+v", hero, len(draft), panel, trigger, provider, model)
			}
		}
	}
}

func TestModelSubmenuUsesAvailableSideAndKeepsSupplierCentered(t *testing.T) {
	for _, x := range []float32{380, 900} {
		a := modelListSurfaceTestApp(t, "light")
		tt := ui.NewTester(func() {
			c := ui.Current()
			c.SetTheme(a.palette.UI())
			ui.Row().Style(s.Position(s.Absolute), s.Left(x), s.Top(450)).Children(func() {
				a.centralControls().modelTrigger()
			})
		}, 1100, 600)
		tt.Advance(time.Second)
		panel, _ := tt.Find("Model picker")
		trigger, _ := tt.Find("Select model")
		provider, _ := tt.Find("OpenAI")
		model, _ := tt.Find("Select model GPT-5.4")
		providerCenter := provider.X + provider.W/2
		providerWidth := provider.W + 8 // the card's 4 DIP padding on each side
		wantLeft := trigger.X+trigger.W/2+panel.W-providerWidth/2 > 1100-8
		if (model.X < provider.X) != wantLeft {
			t.Fatalf("wrong submenu side at x=%g: provider=%+v model=%+v", x, provider, model)
		}
		if math.Abs(float64(providerCenter-trigger.X-trigger.W/2)) > 1 {
			t.Fatalf("supplier menu is not centered on trigger at x=%g: panel=%+v trigger=%+v", x, panel, trigger)
		}
	}
}

func TestModelSubmenuHeightDoesNotMoveProviders(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, x := range []float32{40, 680} {
			t.Run(fmt.Sprintf("%s/x-%g", appearance, x), func(t *testing.T) {
				a := testApp(t)
				for index, count := range []int{1, 2, 20} {
					id := fmt.Sprintf("provider-%d", index)
					name := id
					if index == 0 {
						id = "local"
					}
					models := make([]model.Model, count)
					for i := range models {
						models[i].ID = fmt.Sprintf("%s/model-%02d", name, i)
					}
					savePickerProvider(t, a, id, name, models)
				}
				a.apply(desktopSnapshot(t, a.service))
				a.state.Settings.Appearance.Mode = appearance
				a.state.Settings.Appearance.ThemeID = "gcode-" + appearance
				a.modelID = "local/provider-0/model-00"
				a.setModelMenu(true)
				tt := ui.NewTester(func() {
					c := ui.Current()
					c.SetTheme(a.palette.UI())
					c.DisableAnimations()
					c.Root().Style(s.Background(a.palette.Shell))
					// Leave the two management actions above the bottom anchor while the long submenu extends past the rail.
					ui.Row().Style(s.Position(s.Absolute), s.Left(x), s.Top(346)).Children(func() {
						a.centralControls().modelTrigger()
					})
				}, 900, 380)
				tt.Advance(time.Second)
				first, _ := tt.Find("provider-0")
				settings, _ := tt.Find("Model management")
				last, _ := tt.Find("provider-2")
				if gap := settings.Y - last.Y - last.H; gap < 0 || gap > 12 {
					t.Fatalf("unexpected blank space before model management: %g", gap)
				}
				for _, index := range []int{2, 1, 0, 2} {
					label := fmt.Sprintf("provider-%d", index)
					row, ok := tt.Find(label)
					if !ok {
						t.Fatalf("missing provider %s", label)
					}
					tt.MoveTo(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
					tt.Advance(100 * time.Millisecond)
					if got, _ := tt.Find("provider-0"); got != first {
						t.Fatalf("browsing %s moved providers: before=%+v after=%+v", label, first, got)
					}
					if got, _ := tt.Find("Model management"); got != settings {
						t.Fatalf("browsing %s moved management: before=%+v after=%+v", label, settings, got)
					}
					model, ok := tt.Find("Select model " + label + "/model-00")
					trigger, _ := tt.Find("Select model")
					if !ok || model.Y < 8 || model.Y+model.H > trigger.Y-6 || !(model.X > row.X+row.W || model.X+model.W < row.X) {
						t.Fatalf("invalid independent submenu: model=%+v provider=%+v trigger=%+v", model, row, trigger)
					}
					if index == 1 && math.Abs(float64(model.Y-row.Y)) > 1 {
						t.Fatalf("submenu did not align to browsed provider: model=%+v provider=%+v", model, row)
					}
					if index == 2 {
						writeModelSurfaceEvidence(t, fmt.Sprintf("independent-submenu-%s-x-%g", appearance, x), tt, map[string]any{"provider": first, "settings": settings, "firstModel": model, "trigger": trigger})
					}
				}
				middle, _ := tt.Find("provider-1")
				submenu, _ := tt.Find("Select model provider-2/model-00")
				diagonal := middle.Center()
				if submenu.X > last.X {
					diagonal.X += middle.W * .38
				} else {
					diagonal.X -= middle.W * .38
				}
				tt.MoveTo(last.Center())
				tt.MoveTo(diagonal)
				tt.Advance(100 * time.Millisecond)
				tt.MoveTo(submenu.Center())
				tt.Advance(350 * time.Millisecond)
				if _, ok := tt.Find("Select model provider-2/model-00"); !ok {
					t.Fatal("diagonal movement through another provider closed the submenu")
				}
				tt.MoveTo(last.Center())
				tt.MoveTo(diagonal)
				tt.Advance(350 * time.Millisecond)
				if _, ok := tt.Find("Select model provider-1/model-00"); !ok {
					t.Fatal("stationary pointer never activated its provider")
				}
				tt.MoveTo(last.Center())
				tt.Frame()
				tt.Key(0, ui.KeyTab)
				tt.Key(0, ui.KeyEnd)
				tt.Key(0, ui.KeyEnter)
				if a.modelID != "provider-2/provider-2/model-19" || a.modelMenuOpen() {
					t.Fatal("scrolled submenu keyboard selection failed")
				}
				a.setModelMenu(true)
				a.centralControls().modelCursor = 0
				tt.Frame()
				a.centralControls().revealModelCursor()
				tt.Frame()
				tt.Advance(100 * time.Millisecond)
				model, ok := tt.Find("Select model provider-2/model-00")
				panel, _ := tt.Find("Model picker")
				if !ok || model.Y >= panel.Y {
					t.Fatalf("fixture must exercise the submenu outside the provider overlay bounds: model=%+v overlay=%+v", model, panel)
				}
				tt.MoveTo(ui.Point{X: model.X + model.W/2, Y: model.Y + model.H/2})
				tt.ClickAt(ui.Point{X: model.X + model.W/2, Y: model.Y + model.H/2})
				if a.modelID != "provider-2/provider-2/model-00" || a.modelMenuOpen() {
					t.Fatal("pointer click outside the provider overlay bounds did not select the submenu model")
				}
			})
		}
	}
}
