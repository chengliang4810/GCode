package desktop

import (
	"fmt"
	"math"
	"runtime"
	"testing"

	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func TestTranscriptTypographyRespectsFontAndLocale(t *testing.T) {
	want := ""
	if runtime.GOOS == "windows" {
		want = "system-ui, Noto Sans SC"
	}
	if got := design.TranscriptFont("system", "zh-Hans"); got != want {
		t.Fatalf("Chinese system font %q, want %q", got, want)
	}
	if design.TranscriptFont("system", "en") != "" || design.TranscriptFont("installed:Example", "zh-Hans") != "Example" {
		t.Fatal("conversation font overrode the selected family or locale")
	}
}

func TestTranscriptTypographySeparatesReplyUserAndCode(t *testing.T) {
	for _, size := range []float32{11, 12, 13, 14, 20} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			app := testApp(t)
			app.state.Settings.Appearance.FontSize = float64(size)
			app.state.Settings.Appearance.CodeFontSize = 17
			app.state.Settings.Appearance.TerminalFontSize = 19
			tt := ui.NewTester(func() {
				c := ui.Current()
				app.View()
				app.prepareTranscriptMarkdown()
				theme := app.md.Theme
				user := app.userMD.Theme
				if theme.FontSize != size+2 || theme.LineHeight != 1.7 || user.FontSize != size || user.LineHeight != 1.75 {
					t.Fatalf("reply %g/%g and user %g/%g at UI %g", theme.FontSize, theme.LineHeight, user.FontSize, user.LineHeight, size)
				}
				if theme.InlineCodeSize != .88 || theme.InlineCodeSize*theme.FontSize < design.MinTextSize || user.InlineCodeSize != 1 {
					t.Fatal("inline code lost its surrounding text scale")
				}
				if math.Abs(float64(theme.FontSize*theme.CodeSize-17)) > .001 || math.Abs(float64(user.FontSize*user.CodeSize-17)) > .001 || theme.CodeLineHeight != 1.6 {
					t.Fatal("UI preference changed independent code size")
				}
				if theme.Text == theme.Strong || theme.Strong != app.palette.Text || user.Text != app.palette.Text || theme.BlockSpacing != .85 {
					t.Fatal("reply hierarchy lost")
				}
				for i, ratio := range []float32{1.3, 1.15, 1.05, 1.05, 1.05, 1.05} {
					h := theme.Headings[i]
					if h.Size != ratio || h.Top != 1.7 || h.Bottom != .4 || h.Color != theme.Strong || h.Weight != 600 {
						t.Fatalf("heading %d lost reading hierarchy: %+v", i+1, h)
					}
				}
				if c.Theme().FontSize != size || design.Controls().IconButtonSize != 28 ||
					app.state.Settings.Appearance.TerminalFontSize != 19 {
					t.Fatal("UI preference must affect text without changing icons or terminal size")
				}
			}, 900, 700)
			tt.Frame()
		})
	}
}
