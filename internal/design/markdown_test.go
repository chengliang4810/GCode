package design

import (
	"fmt"
	"math"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func TestTranscriptCodeContrastOnGlass(t *testing.T) {
	for _, variant := range Themes() {
		t.Run(variant.ID, func(t *testing.T) {
			p := Palette(variant.ID, variant.Appearance == "dark")
			code := markdown.DefaultCodeColors()
			code.Text = p.Text
			original := *code
			theme := &markdown.Theme{CodeColors: code, Muted: p.TranscriptSecondary()}
			p.FrostedReplyCode(theme, "frosted")
			if *code != original {
				t.Fatal("reply changed user code colors")
			}
			for _, backdrop := range []s.Color{s.Hex("#000000"), s.Hex("#ffffff")} {
				fill := theme.CodeBlockBackground.Over(Glass(p, "frosted", true).Over(backdrop))
				check := func(name string, ink s.Color) {
					if ratio := contrast(ink, fill); ratio < 4.5 {
						t.Errorf("%s over %v contrast %.2f", name, fill, ratio)
					}
				}
				check("code", theme.CodeColors.Text)
				check("language", theme.Muted)
				for i, token := range theme.CodeColors.Tokens {
					if token.Color.IsSet() {
						check(fmt.Sprint(i), token.Color)
					}
				}
			}
		})
	}
}

func TestTranscriptCodeTabStopsPreserveSource(t *testing.T) {
	for _, test := range []struct {
		language string
		spaces   int
	}{
		{"go", 4}, {"js", 2}, {"ts", 2}, {"json", 2}, {"unknown", 4},
	} {
		t.Run(test.language, func(t *testing.T) {
			const suffix = "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"
			line := "\t" + suffix
			source := fmt.Sprintf("```%s\n%s\n```", test.language, line)
			var expected float32
			tt := ui.NewTester(func() {
				c := ui.Current()
				font := markdown.DefaultTheme(c.Theme())
				font.CodeFont = "monospace"
				options := &markdown.Options{Theme: font, CodeBlock: MarkdownCodeBlock}
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { markdown.View(source, options) })
				expected = ui.ShapeText(
					strings.Repeat(" ", test.spaces)+suffix,
					s.Of(s.Font(font.CodeFont), s.FontSize(font.FontSize*font.CodeSize)),
					0,
				).Width
			}, 1400, 220)
			code, ok := tt.Find(line)
			if !ok {
				t.Fatalf("code did not retain source tabs: %v", tt.Texts())
			}
			if math.Abs(float64(code.W-expected)) > 1 {
				t.Fatalf("%s tab layout width=%v, want %v (%d spaces)", test.language, code.W, expected, test.spaces)
			}
			tt.ClickAt(ui.Point{X: code.X + code.W/2, Y: code.Y + code.H/2})
			tt.Command("selectAll")
			tt.Command("copy")
			if got := tt.Clipboard(); got != line {
				t.Fatalf("selected code copied %q, want original %q", got, line)
			}
			advance := expected / float32(len(suffix)+test.spaces)
			y := code.Y + code.H/2
			end := ui.Point{X: code.X + advance*float32(test.spaces+2) + advance/8, Y: y}
			tt.Press(ui.Point{X: code.X + advance/4, Y: y}, 0)
			tt.MoveTo(end)
			tt.Release(end)
			tt.Command("copy")
			if got := tt.Clipboard(); got != "\txx" {
				t.Fatalf("partial code selection copied %q, want original tab and two letters", got)
			}
			if err := tt.Click("Copy code"); err != nil {
				t.Fatal(err)
			}
			if got := tt.Clipboard(); got != line+"\n" {
				t.Fatalf("code button copied %q, want original line", got)
			}
		})
	}
}

func TestTranscriptCodeCopyDisclosure(t *testing.T) {
	for _, mode := range []string{"pointer", "touch"} {
		t.Run(mode, func(t *testing.T) {
			p := Palette("gcode-dark", true)
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(p.UI())
				c.Root().Style(s.Background(p.Background))
				th := markdown.DefaultTheme(p.UI())
				th.CodeBlockBackground = p.TranscriptCodeSurface()
				th.Muted = p.TranscriptSecondary()
				opt := &markdown.Options{Theme: th, CodeBlock: func(b *markdown.CodeBlockView) { TranscriptCodeBlock(b, th) }}
				markdown.View("```go\n\tprintln(1)\n```", opt)
			}, 360, 200)
			defer tt.Close()
			if mode == "touch" {
				tt.SetPreferences(ui.Preferences{Pointer: ui.PointerCoarse, NoHover: true})
			}
			tt.MoveTo(ui.Point{X: 340, Y: 180})
			button, ok := tt.Find("Copy code")
			if !ok {
				t.Fatal("missing accessible button")
			}
			visible := func() bool {
				im := tt.Image()
				for y := int(button.Y) + 2; y < int(button.Y+button.H)-2; y++ {
					for x := int(button.X) + 2; x < int(button.X+button.W)-2; x++ {
						if im.RGBAAt(x, y).R > 90 {
							return true
						}
					}
				}
				return false
			}
			if visible() != (mode == "touch") {
				t.Fatal("wrong idle copy button visibility")
			}
			if mode == "pointer" {
				tt.SetPreferences(ui.Preferences{Pointer: ui.PointerCoarse})
				if !visible() {
					t.Fatal("switching to a coarse pointer did not reveal copy")
				}
				tt.SetPreferences(ui.Preferences{})
				if visible() {
					t.Fatal("switching back to a mouse left copy visible")
				}
				if err := tt.Hover("go"); err != nil {
					t.Fatal(err)
				}
				if !visible() {
					t.Fatal("hover did not reveal copy")
				}
				tt.MoveTo(ui.Point{X: 340, Y: 180})
				tt.Key(0, ui.KeyTab)
				if !tt.Focused("Copy code") || !visible() {
					t.Fatal("keyboard focus did not reveal copy")
				}
			}
			if current, ok := tt.Find("Copy code"); !ok || current != button {
				t.Fatal("copy reveal shifted the header")
			}
			if err := tt.Click("Copy code"); err != nil {
				t.Fatal(err)
			}
			if got := tt.Clipboard(); got != "\tprintln(1)\n" {
				t.Fatalf("code was changed on copy: %q", got)
			}
		})
	}
}
