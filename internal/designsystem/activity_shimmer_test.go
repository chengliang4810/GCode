package designsystem

import (
	"bytes"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestActivityShimmerRecolorsTruncatedTextWithoutAddingInk(t *testing.T) {
	background := s.RGB(12, 12, 12)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.Root().Style(s.Background(background))
		label := ui.Text("正在读取很长的文件名称.txt").Style(s.Width(100), s.SingleLine(true), s.TextColor(s.RGB(128, 128, 128)))
		ActivityShimmer(label, s.RGB(255, 255, 255))
	}, 160, 50)
	before := tt.Image()
	tt.Advance(425 * time.Millisecond)
	after := tt.Image()
	if bytes.Equal(before.Pix, after.Pix) {
		t.Fatal("sweep did not recolor the visible text")
	}
	for y := 0; y < before.Bounds().Dy(); y++ {
		for x := 0; x < before.Bounds().Dx(); x++ {
			if before.RGBAAt(x, y).R == background.R && after.RGBAAt(x, y).R > background.R+1 {
				t.Fatalf("sweep added ink outside the original text at (%d, %d)", x, y)
			}
		}
	}
}
