package desktop

import (
	"encoding/json"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestIndependentReasoningPopupGeometry(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			a := modelSurfaceTestApp(t, appearance)
			tt := ui.NewTester(a.View, 900, 600)
			panel, ok := tt.Find("Reasoning picker")
			if !ok || panel.X < 0 || panel.Y < 0 || panel.X+panel.W > 900 || panel.Y+panel.H > 600 {
				t.Fatalf("effort popup bounds %+v", panel)
			}
			if _, ok := tt.Find("Model picker"); ok {
				t.Fatal("effort popup contains model list")
			}
			if _, ok := tt.Find("Context window"); ok {
				t.Fatal("reasoning duplicated model options")
			}
			if _, ok := tt.Find("Reasoning effort"); !ok {
				t.Fatal("independent reasoning slider missing")
			}
			writeModelSurfaceEvidence(t, "effort-"+appearance, tt, map[string]any{"scope": "implementation layout", "popup": panel})
		})
	}
}

func TestModelTriggerOpenAndHoverWash(t *testing.T) {
	for _, tc := range []struct {
		appearance string
		idle, wash color.RGBA
	}{
		{"dark", color.RGBA{13, 13, 13, 255}, color.RGBA{40, 40, 40, 255}},
		{"light", color.RGBA{243, 243, 245, 255}, color.RGBA{229, 229, 231, 255}},
	} {
		t.Run(tc.appearance, func(t *testing.T) {
			a := modelSurfaceTestApp(t, tc.appearance)
			a.setModelMenu(true)
			a.setEffortMenu(false)
			tt := ui.NewTester(func() {
				c := ui.Current()
				a.palette = design.Palette("gcode-"+tc.appearance, tc.appearance == "dark")
				c.SetTheme(a.palette.UI())
				c.DisableAnimations()
				// TODO(mygo 1.0): .Background(a.palette.Shell) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				c.Root().Style(s.Background(a.palette.Shell), s.Font("Geist"), s.FontSize(13))
				design.ApplyReferenceTypography()
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24), s.Justify(s.End)).Children(func() { a.centralControls().modelTrigger() })
			}, 840, 560)
			anchor, ok := tt.Find("Select model")
			if !ok {
				t.Fatal("production trigger missing")
			}
			x, y := int(anchor.X+3), int(anchor.Y+anchor.H/2)
			check := func(state string, want color.RGBA) {
				t.Helper()
				pixel := tt.Image().RGBAAt(x, y)
				// The open card's soft shadow can reach the neighboring chip.
				if absChannel(pixel.R, want.R) > 2 || absChannel(pixel.G, want.G) > 2 || absChannel(pixel.B, want.B) > 2 {
					t.Fatalf("%s trigger wash = %v, want %v", state, pixel, want)
				}
			}
			check("open without pointer", tc.wash)
			a.setModelMenu(false)
			tt.Frame()
			check("closed without pointer", tc.idle)
			tt.MoveTo(ui.Point{X: float32(x), Y: float32(y)})
			tt.Advance(200 * time.Millisecond)
			check("closed with pointer", tc.wash)
			tt.MoveTo(ui.Point{X: 800, Y: 40})
			tt.Advance(200 * time.Millisecond)
			check("pointer left", tc.idle)
		})
	}
}

func TestModelRowsOnlyPaintBackgroundOnPointerHover(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			a := modelSurfaceTestApp(t, appearance)
			a.setModelMenu(true)
			a.setEffortMenu(false)
			a.modelProvider, a.modelID = "claude", "gpt-5.4"
			a.modelCursor = 0
			tt := ui.NewTester(func() {
				c := ui.Current()
				a.palette = design.Palette("gcode-"+appearance, appearance == "dark")
				c.SetTheme(a.palette.UI())
				c.DisableAnimations()
				// TODO(mygo 1.0): .Background(a.palette.Shell) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				c.Root().Style(s.Background(a.palette.Shell), s.Font("Geist"), s.FontSize(13))
				// Leave space above the provider rail for the independent model card.
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(280, 20, 20, 20)).Children(func() {
					a.centralControls().modelListPanel(400, 180, 240, false)
				})
			}, 700, 500)
			rows := a.modelRows()
			if len(rows) < 2 {
				t.Fatal("fixture needs two rows for keyboard navigation")
			}
			row, ok := tt.Find("Select model " + rows[0].model.Label)
			if !ok {
				t.Fatal("model row missing")
			}
			x, y := int(row.X+3), int(row.Y+row.H/2)
			idle := tt.Image().RGBAAt(x, y)
			plane := tt.Image().RGBAAt(x, int(row.Y-2))
			if idle != plane {
				t.Fatalf("keyboard cursor painted an unhovered row: row=%v plane=%v", idle, plane)
			}
			a.modelID = rows[0].model.ID
			tt.Frame()
			if got := tt.Image().RGBAAt(x, y); got != idle {
				t.Fatalf("committed model painted an unhovered row: %v, want %v", got, idle)
			}
			tt.MoveTo(ui.Point{X: float32(x), Y: float32(y)})
			if got := tt.Image().RGBAAt(x, y); got == idle {
				t.Fatal("pointer hover did not change the row background")
			}
			tt.MoveTo(ui.Point{X: 680, Y: 480})
			if got := tt.Image().RGBAAt(x, y); got != idle {
				t.Fatalf("pointer departure retained row background: %v, want %v", got, idle)
			}
			tt.Key(0, ui.KeyDown)
			if a.modelCursor != 1 || a.modelID != rows[0].model.ID {
				t.Fatal("keyboard navigation failed or committed the model early")
			}
			tt.Key(0, ui.KeyEnter)
			if a.modelID != rows[1].model.ID || a.modelMenuOpen() {
				t.Fatal("keyboard selection did not commit and close")
			}
		})
	}
}

func TestModelPopupRetainsTriggerTypographyAcrossOverlayRoot(t *testing.T) {
	a := modelSurfaceTestApp(t, "dark")
	var outsideWidth float32
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(a.palette.UI())
		c.Root().Style(s.Font("Geist"), s.FontSize(13), s.FontWeight(400))
		// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
		outsideWidth = c.ShapeText("Outside", s.Of(s.Font("Geist"), s.FontSize(13), s.FontWeight(400)), 0).Width
		ui.Row().Children(func() { ui.Text("Outside").Style(s.FontSize(13)) })
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24), s.Justify(s.End)).Children(func() { a.centralControls().reasoningTrigger() })
	}, 840, 560)
	box, ok := tt.Find("Outside")
	if !ok || math.Abs(float64(box.W-outsideWidth)) > 1 {
		t.Fatal("popup altered typography outside its overlay")
	}
	if _, ok := tt.Find("Reasoning picker"); !ok {
		t.Fatal("independent reasoning popup is missing")
	}
}

func absChannel(a, b uint8) int { return int(math.Abs(float64(a) - float64(b))) }

func modelSurfaceTestApp(t *testing.T, appearance string) *App {
	t.Helper()
	a := testApp(t, "default")
	a.state.Settings.Appearance.Surface = "opaque"
	a.state.Settings.Appearance.Mode = appearance
	a.state.Settings.Appearance.ThemeID = "gcode-" + appearance
	a.state.Settings.ModelPicker.ProviderID = "openai"
	a.state.Settings.ModelPicker.Selections = map[string]contracts.ModelSelection{"openai": {ModelID: "gpt-5.4", Reasoning: "High"}}
	for i := range a.state.Models {
		if a.state.Models[i].ID == "gpt-5.4" {
			a.state.Models[i].Options = []contracts.ModelOption{
				{ID: "serviceTier", Label: "Service tier", Choices: []string{"standard", "fast"}, DefaultChoice: "standard", ChoiceLabels: map[string]string{"standard": "Standard", "fast": "Fast"}},
				{ID: "contextWindow", Label: "Context window", Choices: []string{"standard", "1m"}, DefaultChoice: "standard", ChoiceLabels: map[string]string{"standard": "Standard", "1m": "1M tokens"}},
			}
		}
	}
	a = modelSnapshotApp(t, a.state)
	a.setModelMenu(false)
	a.setEffortMenu(true)
	return a
}

func imagePoint(x, y float32) [2]int {
	return [2]int{int(math.Round(float64(x))), int(math.Round(float64(y)))}
}

func writeModelSurfaceEvidence(t *testing.T, name string, tt *ui.Tester, evidence map[string]any) {
	t.Helper()
	dir := os.Getenv("GCODE_MODEL_SURFACE_EVIDENCE")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	data, err := json.MarshalIndent(evidence, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".json"), append(data, '\n'), 0644); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, name+".png"))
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
