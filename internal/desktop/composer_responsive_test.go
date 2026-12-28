package desktop

import (
	"fmt"
	"testing"

	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestComposerCompactReservesScaledLineHeight(t *testing.T) {
	for _, fontSize := range []float32{14, 20, 30, 40} {
		t.Run(fmt.Sprint(fontSize), func(t *testing.T) {
			a := testApp(t)
			a.palette = design.Palette("gcode", false)
			var wantControl float32
			tt := ui.NewTester(func() {
				c := ui.Current()
				theme := a.palette.UI()
				theme.FontSize = fontSize
				c.SetTheme(theme)
				wantControl = composerControlHeight()
				ui.Column().Style(s.Width(736)).Children(func() {
					a.nativeComposerSurface(composerSurfaceProps{
						draft: &a.draft, input: &a.composer, surface: &a.composerSurface,
						controls: a.centralControls(), width: func() float32 { return 736 },
						inputLabel: "Draft", attachLabel: "Attach", sendLabel: "Send", stopLabel: "Stop",
						onSend: func(string, string) bool { return false }, onChooseAttach: func() {},
					})
				})
			}, 900, 700)
			tt.Frame()
			surface := a.composerSurface
			input, ok := tt.Find("Draft")
			if !ok {
				t.Fatal("composer input is missing")
			}
			wantInput := max(composerCompactHeight-2, fontSize*1.625)
			if input.H+0.5 < wantInput || surface.H+0.5 < wantInput+2 {
				t.Fatalf("font %g clipped compact composer: input=%+v surface=%+v want input >= %g", fontSize, input, surface, wantInput)
			}
			for _, label := range []string{"Select model", "Select reasoning effort"} {
				button, ok := tt.Find(label)
				if !ok || button.H+0.5 < wantControl {
					t.Fatalf("font %g clipped composer control %q: bounds=%+v want height >= %g", fontSize, label, button, wantControl)
				}
			}
		})
	}
}
