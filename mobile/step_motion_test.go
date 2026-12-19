package main

import (
	"bytes"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 步骤行的动画以 Start（run 的开始时间）为相位起点：行被流式更新重建时，
// 同一时刻画出的画面应与从未重建时一致，而不是从动画开头重来。
func TestStepMotionKeepsPhaseAcrossRebuild(t *testing.T) {
	origin := time.Unix(1_000_000, 0)
	for _, tc := range []struct {
		name   string
		motion stepMotion
		glyph  string
		// shift is half a cycle of this motion: a Start that far off paints
		// a different frame.
		shift time.Duration
	}{
		{name: "pending", motion: stepMotionPending, glyph: "terminal", shift: 1200 * time.Millisecond},
		{name: "terminal", motion: stepMotionTerminal, glyph: "terminal", shift: 550 * time.Millisecond},
		{name: "writing", motion: stepMotionWriting, glyph: "pen", shift: 550 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			options := func(k tokens) stepOptions {
				return stepOptions{
					Label: "Run", Detail: "go test ./...", Accessible: "Run: go test ./...",
					Rail: stepStandalone, Glyph: icon(tc.glyph), Motion: tc.motion, Start: origin,
				}
			}
			steady := ui.NewTester(func() {
				k := phoneTokens(ui.Current().Theme())
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					stepRow(k, options(k))
				})
			}, 320, 120)
			rebuild := ui.NewSignal(0)
			rebuilt := ui.NewTester(func() {
				k := phoneTokens(ui.Current().Theme())
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					ui.Dynamic(func() {
						rebuild.Get()
						stepRow(k, options(k))
					})
				})
			}, 320, 120)
			shifted := ui.NewTester(func() {
				k := phoneTokens(ui.Current().Theme())
				o := options(k)
				o.Start = origin.Add(tc.shift)
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					stepRow(k, o)
				})
			}, 320, 120)
			for i := range 40 {
				if i%5 == 0 {
					rebuild.Set(i + 1)
				}
				steady.Advance(16 * time.Millisecond)
				rebuilt.Advance(16 * time.Millisecond)
				shifted.Advance(16 * time.Millisecond)
			}
			steadyCrop := stepCrop(t, steady, "Run: go test ./...")
			if !bytes.Equal(steadyCrop, stepCrop(t, rebuilt, "Run: go test ./...")) {
				t.Fatal("rebuilding the step row restarted its motion")
			}
			if bytes.Equal(steadyCrop, stepCrop(t, shifted, "Run: go test ./...")) {
				t.Fatal("a Start half a cycle on painted the same frame")
			}
		})
	}
}

// stepCrop returns the pixels of the step row labeled label.
func stepCrop(t *testing.T, tt *ui.Tester, label string) []byte {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("step row %q missing: %v", label, tt.Texts())
	}
	img := tt.Image()
	var out []byte
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		off := img.PixOffset(int(r.X), y)
		out = append(out, img.Pix[off:off+int(r.W)*4]...)
	}
	return out
}
