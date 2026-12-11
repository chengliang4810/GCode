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
