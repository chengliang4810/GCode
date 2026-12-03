package designsystem

import (
	"testing"

	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func TestResultRowsFitLargeText(t *testing.T) {
	for _, variant := range []ResultRowVariant{CommandPaletteResultRow, ProjectPickerResultRow} {
		for _, theme := range []*ui.Theme{ui.LightTheme(), ui.DarkTheme()} {
			theme.FontSize = design.UIFontSize * 2
			var textSize float32
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(theme)
				textSize = design.TextSize(c, design.TextBase)
				ResultRow(c.Key("result"), variant, 0, false, theme.SurfacePressed, theme.SurfaceHover).
					Label("Result").Children(func() { ui.Text(c, "Result").FontSize(textSize) })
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
