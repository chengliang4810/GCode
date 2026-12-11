package desktop

import (
	"fmt"
	"math"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestDesktopThemeAppliesSystemTextScaleAfterAppFont(t *testing.T) {
	for _, test := range []struct {
		name         string
		scale        float32
		base, factor float32
	}{
		{name: "usual", scale: 1, base: 14, factor: 1},
		{name: "large", scale: 1.5, base: 14, factor: 1.5},
		{name: "large-app-font", scale: 1.5, base: 20, factor: 1.5},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := testApp(t, "default")
			a.state.Settings.Appearance.FontSize = float64(test.base)
			var got float32
			ui.NewTesterWith(func() {
				c := ui.Current()
				a.View()
				got = c.Theme().FontSize
			}, 900, 600, ui.TesterOptions{Preferences: ui.Preferences{TextScale: test.scale}})
			want := test.base * test.factor
			if math.Abs(float64(got-want)) > .001 {
				t.Fatalf("effective UI font size = %g, want %g", got, want)
			}
		})
	}
}

func TestTranscriptActivityRowsGrowForLargeInterfaceText(t *testing.T) {
	for _, fontSize := range []float32{14, 20, 28} {
		t.Run(fmt.Sprint(fontSize), func(t *testing.T) {
			a := testApp(t, "default")
			a.palette = design.Palette("gcode", false)
			tool := contracts.ToolCall{Kind: contracts.ToolReadFile, Path: "a-long-file-name.md", Status: "completed", ReadLines: 12}
			block := contracts.Block{ID: "scaled-read", Kind: "tool", Tool: &tool}
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.DisableAnimations()
				theme := a.palette.UI()
				theme.FontSize = fontSize
				c.SetTheme(theme)
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					a.activityItem("scaled-read", block, false, false, func() activityRowMotion { return activityRowMotion{settled: true} })
				})
			}, 480, 160)
			row, ok := tt.Find("Read: a-long-file-name.md")
			if !ok {
				t.Fatal("scaled read row is missing")
			}
			wantHeight := max(activityRowHeight, fontSize*1.5+8)
			if row.H+0.5 < wantHeight {
				t.Fatalf("activity row height = %g, want at least %g", row.H, wantHeight)
			}
			label, ok := tt.Find("Read")
			if !ok || label.Y < row.Y-0.5 || label.Y+label.H > row.Y+row.H+0.5 {
				t.Fatalf("scaled label escaped row: row=%+v label=%+v", row, label)
			}
		})
	}
}
