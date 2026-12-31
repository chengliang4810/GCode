package desktop

import (
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func BenchmarkActivityDetailTenThousandLinesColdCache(b *testing.B) {
	source := activityDetailSource{output: strings.Repeat("short\n", 10000)}
	font := activityDetailFont{body: "Geist", code: "Geist Mono", size: 13}
	b.ReportAllocs()
	for b.Loop() {
		var cache activityDetailsCache
		cache.get(activityDetailKey{block: "large"}, source, font)
	}
}

func BenchmarkActivityDetailTenThousandLinesOpen(b *testing.B) {
	a := testApp(b)
	a.palette = design.Palette("gcode", false)
	block := contracts.Block{ID: "large", Kind: "tool", Tool: &contracts.ToolCall{
		Command: "build", Output: strings.Repeat("short\n", 10000),
	}}
	view := func() {
		ui.Current().SetTheme(a.palette.UI())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			a.activityTextDetail(block, false)
		})
	}
	b.Run("NewWindow", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			a.activityDetails = activityDetailsCache{}
			tt := ui.NewTester(view, 480, 700)
			tt.Frame()
			tt.Close()
		}
	})
	b.Run("SameWindow", func(b *testing.B) {
		visible := ui.NewSignal(true)
		tt := ui.NewTester(func() { ui.Show(visible.Get, view) }, 480, 700)
		defer tt.Close()
		b.ReportAllocs()
		for b.Loop() {
			visible.Set(false)
			tt.Frame()
			a.activityDetails = activityDetailsCache{}
			visible.Set(true)
			tt.Frame()
		}
		if len(a.activityDetails.entries) != 1 || !tt.HasText("short") {
			b.Fatal("tool output did not remount")
		}
	})
}

func BenchmarkActivityDetailTenThousandLinesWarmCache(b *testing.B) {
	source := activityDetailSource{output: strings.Repeat("short\n", 10000)}
	font := activityDetailFont{body: "Geist", code: "Geist Mono", size: 13}
	var cache activityDetailsCache
	key := activityDetailKey{block: "large"}
	cache.get(key, source, font)
	b.ReportAllocs()
	for b.Loop() {
		cache.get(key, source, font)
	}
}
