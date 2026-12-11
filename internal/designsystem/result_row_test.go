package designsystem

import (
	"testing"

	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestResultRowsFitLargeText(t *testing.T) {
	for _, variant := range []ResultRowVariant{CommandPaletteResultRow, ProjectPickerResultRow} {
		for _, theme := range []*ui.Theme{ui.LightTheme(), ui.DarkTheme()} {
			theme.FontSize = design.UIFontSize * 2
			var textSize float32
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(theme)
				textSize = design.TextSize(design.TextBase)
				// TODO(mygo 1.0): ResultRow no longer takes a context: give the key to the element it makes with .Key
				ResultRow(variant, 0, false, theme.SurfacePressed, theme.SurfaceHover).
					Label("Result").Children(func() {
					// TODO(mygo 1.0): .FontSize(textSize) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text("Result").Style(s.FontSize(textSize))
				})
			}, 320, 120)
			tt.Frame()
			row, ok := tt.AccessByRole(ui.RoleButton, "Result")
			if !ok {
				t.Fatal("result row is missing from accessibility tree")
			}
			if row.Bounds.H < textSize+2*design.ResultRow().PaddingY {
				t.Fatalf("variant %v clips large text: height=%g text=%g", variant, row.Bounds.H, textSize)
			}
		}
	}
}
