package workbench

import (
	"fmt"
	"gcode/internal/assets"
	"math"
	"testing"

	"gcode/internal/design"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestTabTooltipUsesDetachedSystemFontAndSnappedLineBox(t *testing.T) {
	if err := assets.RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	for _, close := range []bool{false, true} {
		for _, scale := range []float32{1, 1.25, 2} {
			for _, rootFont := range []string{"Geist", "monospace"} {
				t.Run(fmt.Sprintf("close%t-scale%g-root%s", close, scale, rootFont), func(t *testing.T) {
					s := New(nil, nil)
					defer s.Close()
					s.snapshot.Settings.Appearance.Mode = "dark"
					text := "Tab02.txt"
					owner := &tabTooltipOwner{phase: tabTooltipVisible, text: text, x: 20, y: 20, close: close}
					s.tabTooltip.owners = []*tabTooltipOwner{owner}
					size := design.TextCaption
					wantHeight := tabTooltipLineHeight(size, scale)
					tt := newTabTooltipTestWindow(s, func() {
						c := ui.Current()
						c.SetTheme(s.palette().UI())
						c.Root().Style(style.Font(rootFont), style.FontSize(25), style.FontWeight(700), style.LineHeight(3))
						ui.Text(text).Label("independent typography control").Style(style.Position(style.Absolute), style.Left(20), style.Top(100), style.Font(tabTooltipFontFamily()), style.FontSize(size), style.FontWeight(400), style.FixedLineHeight(wantHeight), style.FontFeatures(design.ReferenceFontFeatures())).Lang(c.Locale())

						s.renderTabTooltip(tabTooltipPass{visible: owner})
					}, 500, 200)
					defer tt.Close()
					tt.SetScale(scale)
					tt.Frame()
					card, ok := tt.card(close)
					if !ok {
						t.Fatal("production tooltip card missing")
					}
					control, ok := tt.Find("independent typography control")
					if !ok {
						t.Fatal("independent text control missing")
					}
					// The production card's measured natural content must equal a
					// separately styled control, despite arbitrary owner typography.
					if math.Abs(float64(card.W-float32(math.Ceil(float64(control.W)))-20)) > .0001 || math.Abs(float64(card.H-control.H-14)) > .0001 {
						t.Fatalf("tooltip inherited owner font or unsnapped line box: card%+v control%+v; wanted content H%g", card, control, wantHeight)
					}
					if math.Abs(float64(control.H-wantHeight)) > .0001 {
						t.Fatalf("independent line control H%g, want%g", control.H, wantHeight)
					}
				})
			}
		}
	}
}
