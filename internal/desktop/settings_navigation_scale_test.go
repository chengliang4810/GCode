package desktop

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"testing"

	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSettingsNavigationLabelsStayInRowsWhenScaled(t *testing.T) {
	for _, fontSize := range []float32{design.UIFontSize, 28} {
		for _, height := range []int{600, 1100, 1400} {
			t.Run(fmt.Sprintf("%g/%d", fontSize, height), func(t *testing.T) {
				a := testApp(t)
				var sections []string
				var width float32
				var lineHeight float32
				tt := ui.NewTester(func() {
					c := ui.Current()
					sections = a.sections()
					if height == 600 || (height == 1100 && fontSize > design.UIFontSize) {
						// These are the rows visible in the real 900×600
						// settings window; later rows use the same row contract.
						sections = sections[:7]
					}
					theme := a.palette.UI()
					theme.FontSize = fontSize
					c.SetTheme(theme)
					lineHeight = design.TextSize(design.TextBase) * 1.5
					width = 255
					ui.Column().Style(s.Width(width), s.Height(s.Fill)).Children(func() {
						a.settingsNavigation()
					})
				}, 255, float32(height))

				type labeledRect struct {
					section string
					rect    ui.Rect
				}
				rows := make([]labeledRect, 0, len(sections))
				for _, section := range sections {
					rect, ok := tt.Find(section)
					if !ok || !tt.HasText(section) {
						t.Fatalf("settings navigation label %q is missing", section)
					}
					if rect.X < -.5 || rect.X+rect.W > width+.5 || rect.Y < -.5 || rect.Y+rect.H > float32(height)+.5 {
						t.Fatalf("settings navigation label %q escapes sidebar: %+v", section, rect)
					}
					rows = append(rows, labeledRect{section: section, rect: rect})
				}
				sort.Slice(rows, func(i, j int) bool { return rows[i].rect.Y < rows[j].rect.Y })
				for i := 1; i < len(rows); i++ {
					previous, current := rows[i-1], rows[i]
					if current.rect.Y < previous.rect.Y+previous.rect.H-.5 {
						t.Fatalf("scaled settings navigation labels overlap: %q=%+v, %q=%+v", previous.section, previous.rect, current.section, current.rect)
					}
				}
				general, ok := tt.Find("General")
				wantRowHeight := max(design.Controls().NavigationHeight, lineHeight)
				if !ok || math.Abs(float64(general.H-wantRowHeight)) > 1 {
					t.Fatalf("unexpected navigation geometry at %gpx: %+v", fontSize, general)
				}
				if fontSize > design.UIFontSize {
					viewport, ok := tt.Find("Settings navigation")
					if !ok {
						t.Fatal("settings navigation viewport is missing")
					}
					for _, section := range []string{"Personalization"} {
						row, ok := tt.Find(section)
						// Find reports the visible part of a row at the scroll edge.
						if !ok || row.Y+row.H >= viewport.Y+viewport.H-.5 {
							tt.Scroll(ui.Point{X: viewport.X + viewport.W/2, Y: viewport.Y + viewport.H/2}, 0, viewport.H/2)
							tt.Frame()
							row, ok = tt.Find(section)
						}
						if !ok || row.H <= general.H+1 {
							t.Fatalf("scaled %q did not grow naturally: row=%+v general=%+v", section, row, general)
						}
					}
					if err := tt.Click("Personalization"); err != nil || !tt.Focused("Personalization") {
						t.Fatalf("scaled navigation lost keyboard focus: err=%v focused=%v", err, tt.Focused("Personalization"))
					}
				}
				if height < 1400 {
					viewport, ok := tt.Find("Settings navigation")
					if !ok {
						t.Fatal("missing navigation")
					}
					for range 5 {
						tt.Scroll(ui.Point{X: viewport.X + viewport.W/2, Y: viewport.Y + viewport.H/2}, 0, viewport.H/2)
						tt.Frame()
					}
					last, ok := tt.Find("About")
					if !ok || last.Y < viewport.Y-.5 || last.Y+last.H > viewport.Y+viewport.H+1 {
						t.Fatalf("last section unreachable: %+v vs %+v", last, viewport)
					}
				}
			})
		}
	}
}

func TestSettingsNavigationUsesGlobalInstructions(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := testApp(t)
		a.palette = design.Palette("gcode", dark)
		if sections := a.sections(); !slices.Contains(sections, "Memory") || !slices.Contains(sections, "Personalization") {
			t.Fatalf("unexpected settings sections: %v", sections)
		}
		a.selectSettingsSection("Personalization")
		tt := ui.NewTester(func() {
			c := ui.Current()
			c.SetTheme(a.palette.UI())
			a.settingsView()
		}, 480, 640)
		if tt.HasText("Auto memory") || !tt.HasText("Global instructions") {
			t.Fatal("Personalization should show global instructions without the memory setting")
		}
	}
}
