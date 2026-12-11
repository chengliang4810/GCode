package workbench

import (
	"fmt"
	"image/color"
	"testing"

	"gcode/internal/assets"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestTabStripChipWashKeepsSourceFloatAndBackdrop(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, glass := range []bool{false, true} {
			for _, scale := range []float32{1, 2} {
				for _, base := range []style.Color{style.RGB(13, 13, 13), style.RGB(70, 80, 90), style.Transparent} {
					t.Run(fmt.Sprintf("dark%t-glass%t-scale%g-base%v", dark, glass, scale, base), func(t *testing.T) {
						s, _, snapshot := testWorkspace(t)
						snapshot.Settings.Appearance.Mode, snapshot.Settings.Appearance.ThemeID = "light", "gcode-light"
						if dark {
							snapshot.Settings.Appearance.Mode, snapshot.Settings.Appearance.ThemeID = "dark", "gcode-dark"
						}
						snapshot.Settings.Appearance.Surface = "opaque"
						if glass {
							snapshot.Settings.Appearance.Surface = "frosted"
						}
						s.Update(snapshot)
						s.choose("history", "first", "Selected")
						s.choose("history", "second", "Hovered")
						s.selectTab(0)
						tt := ui.NewTester(func() {
							c := ui.Current()
							c.SetTheme(s.palette().UI())
							// TODO(mygo 1.0): .Background(base) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							c.Root().Style(style.Background(base))
							ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { s.TabStrip(false) })
						}, 360, 80)
						tt.SetScale(scale)
						tt.SetVibrancy(glass)
						backdrop := tt.Image().RGBAAt(int(350*scale), int(60*scale))
						for _, test := range []struct {
							label string
							alpha float32
						}{{"Selected", .10}, {"Hovered", .06}} {
							chip, ok := tt.Find(test.label)
							if !ok {
								t.Fatalf("missing chip %q", test.label)
							}
							if test.label == "Hovered" {
								tt.MoveTo(ui.Point{X: chip.X + 3, Y: chip.Y + chip.H/2})
							}
							got := tt.Image().RGBAAt(int((chip.X+3)*scale), int((chip.Y+chip.H/2)*scale))
							want := sourceTabWashOver(backdrop, dark, test.alpha)
							if got != want {
								t.Errorf("%s interior wash: got%v want%v from source float over actual backdrop%v", test.label, got, want, backdrop)
							}
							if got := tt.Image().RGBAAt(int(chip.X*scale), int(chip.Y*scale)); got != backdrop {
								t.Errorf("rounded corner painted outside radius6: got%v want%v", got, backdrop)
							}
						}
					})
				}
			}
		}
	}
}

func TestTabStripGenericGlyphOpacityAndForeground(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, scale := range []float32{1, 2} {
			t.Run(fmt.Sprintf("dark%t-scale%g", dark, scale), func(t *testing.T) {
				s, _, snapshot := testWorkspace(t)
				snapshot.Settings.Appearance.Mode, snapshot.Settings.Appearance.ThemeID = "light", "gcode-light"
				if dark {
					snapshot.Settings.Appearance.Mode, snapshot.Settings.Appearance.ThemeID = "dark", "gcode-dark"
				}
				s.Update(snapshot)
				s.choose("history", "first", "Selected")
				s.choose("history", "second", "Inactive")
				s.selectTab(0)
				base := style.RGB(13, 13, 13)
				tt := ui.NewTester(func() {
					c := ui.Current()
					c.SetTheme(s.palette().UI())
					c.Root().Style(style.Background(base))
					ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { s.TabStrip(false) })
				}, 360, 80)
				tt.SetScale(scale)
				for _, test := range []struct {
					label   string
					opacity float32
					plate   color.RGBA
				}{{"Inactive", .7, color.RGBA{13, 13, 13, 255}}, {"Selected", 1, sourceTabWashOver(color.RGBA{13, 13, 13, 255}, dark, .10)}} {
					chip, _ := tt.Find(test.label)
					reference := ui.NewTester(func() {
						c := ui.Current()
						// TODO(mygo 1.0): .Background(style.RGB(test.plate.R, test.plate.G, test.plate.B)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						c.Root().Style(style.Background(style.RGB(test.plate.R, test.plate.G, test.plate.B)))
						// TODO(mygo 1.0): .TextColor(s.palette().Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .Opacity(test.opacity) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Opacity(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Icon(assets.Icon("git-branch")).Style(style.Width(12), style.Height(12), style.TextColor(s.palette().Muted), style.Opacity(test.opacity))
					}, 12, 12)
					reference.SetScale(scale)
					actual := tt.Image()
					for y := 0; y < int(12*scale); y++ {
						for x := 0; x < int(12*scale); x++ {
							got := actual.RGBAAt(int((chip.X+7)*scale)+x, int((chip.Y+6)*scale)+y)
							if want := reference.Image().RGBAAt(x, y); got != want {
								t.Fatalf("%s generic glyph or background affected foreground: pixel%d,%d got%v want%v", test.label, x, y, got, want)
							}
						}
					}
				}
				before, _ := tt.Find("Inactive")
				if err := tt.Click("Inactive"); err != nil {
					t.Fatal(err)
				}
				if s.active != 1 {
					t.Fatal("chip paint intercepted selection")
				}
				if after, _ := tt.Find("Inactive"); after != before {
					t.Fatal("chip paint changed geometry")
				}
				if err := tt.Click("Close tab Inactive"); err != nil {
					t.Fatal(err)
				}
				if len(s.tabs) != 1 || s.tabs[0].id != "first" {
					t.Fatal("chip paint intercepted close action")
				}
			})
		}
	}
}

func TestTabStripDirtyDotIsSixDIPAndHidesOnHover(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	var id string
	for _, file := range snapshot.Files {
		if !file.ReadOnly && file.Kind != "directory" && file.Kind != "image" {
			id = file.ID
			break
		}
	}
	s.OpenFile(id)
	document := s.documents[id]
	if document == nil {
		t.Fatal("no editable file fixture")
	}
	document.editor.Buffer.Set(document.editor.Buffer.String() + "\nunsaved R15\n")
	tt := tabStripTester(s, 360, false)
	tt.SetScale(2)
	close, ok := tt.Find("Close tab " + s.tabs[0].title)
	if !ok {
		t.Fatal("missing dirty file close slot")
	}
	centerX, centerY := int((close.X+close.W/2)*2), int((close.Y+close.H/2)*2)
	plate := tt.Image().RGBAAt(int((close.X-2)*2), centerY)
	muted := s.palette().Muted
	cut := (int(plate.R) + int(muted.R)) / 2
	var pixels []int
	for x := int(close.X * 2); x < int((close.X+close.W)*2); x++ {
		value := int(tt.Image().RGBAAt(x, centerY).R)
		if muted.R > plate.R && value > cut || muted.R < plate.R && value < cut {
			pixels = append(pixels, x)
		}
	}
	if len(pixels) != 12 || pixels[0] != centerX-6 || pixels[len(pixels)-1] != centerX+5 {
		t.Fatalf("dirty dot center row is not6DIP at2x: %v, center%d", pixels, centerX)
	}
	before := tt.Image().RGBAAt(centerX-5, centerY)
	tt.MoveTo(ui.Point{X: close.X + close.W/2, Y: close.Y + close.H/2})
	if before == tt.Image().RGBAAt(centerX-5, centerY) {
		t.Fatal("dirty dot did not yield its close slot on hover")
	}
	if !document.editor.Buffer.Modified() {
		t.Fatal("hover modified the unsaved buffer")
	}
}

// Source Hsla wash has float luminance and alpha. The base is an actual
// premultiplied rendered pixel, so glass is not flattened onto a Shell guess.
func sourceTabWashOver(base color.RGBA, dark bool, alpha float32) color.RGBA {
	luminance := float32(.10)
	if dark {
		luminance = .92
	}
	channel := func(c uint8) uint8 { return uint8((float32(c)/255*(1-alpha)+luminance*alpha)*255 + .5) }
	return color.RGBA{channel(base.R), channel(base.G), channel(base.B), uint8((float32(base.A)/255*(1-alpha)+alpha)*255 + .5)}
}
