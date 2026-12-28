package desktop

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestBrowserTranscriptDetail(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 160, 90))); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{false, true} {
		a := testApp(t)
		a.palette = design.Palette("gcode", dark)
		block := contracts.Block{Kind: "tool", ID: "shot", Tool: &contracts.ToolCall{
			Name: "browser_screenshot", Status: "completed", Args: "private input", Output: "private output",
		}, Attachment: &contracts.Attachment{Name: "screenshot.png", Width: 160, Height: 90, AssetRef: "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())}}
		tt := ui.NewTester(func() {
			ui.Current().SetTheme(a.palette.UI())
			if strings.Contains(readableDetailSource(block, false).output, "private") {
				t.Fatal("browser payload leaked")
			}
			ui.Column().Style(s.Width(s.Fill)).Children(func() { a.activityTextDetail(block, false) })
		}, 320, 260)
		if !tt.HasText("screenshot.png") || strings.Contains(strings.Join(tt.Texts(), " "), "private") || !hasMedia(block.Attachment.AssetRef) {
			t.Fatalf("missing screenshot or raw tool payload: %v", tt.Texts())
		}
	}
}
