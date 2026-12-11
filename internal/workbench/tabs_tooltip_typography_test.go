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
					s, _, _ := testWorkspace(t)
					text := "Tab02.txt"
					owner := &tabTooltipOwner{phase: tabTooltipVisible, text: text, x: 20, y: 20, close: close}
					s.tabTooltip.owners = []*tabTooltipOwner{owner}
					size := design.TextCaption
					wantHeight := tabTooltipLineHeight(size, scale)
					tt := newTabTooltipTestWindow(s, func() {
						c := ui.Current()
						c.SetTheme(s.palette().UI())
						// TODO(mygo 1.0): .Font(rootFont) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Font(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						c.Root().Style(style.Font(rootFont), style.FontSize(25), style.FontWeight(700), style.LineHeight(3))
						// TODO(mygo 1.0): .FixedLineHeight(wantHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FixedLineHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .FontFeatures() is gone: s.Columns(…) or s.Rows(…) in the element's Style make it a grid
						ui.Text(text).Label("independent typography control").Style(style.Position(style.Absolute), style.Left(20), style.Top(100), style.Font(tabTooltipFontFamily()), style.FontSize(size), style.FontWeight(400), style.FixedLineHeight(wantHeight), style.FontFeatures(design.ReferenceFontFeatures())).Lang(c.Locale())

						s.renderTabTooltip(tabTooltipPass{visible: owner})
					}, 500, 200)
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
