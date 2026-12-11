package desktop

import (
	"context"
	"fmt"
	"gcode/internal/assets"
	"gcode/internal/mock"
	"math"
	"strings"
	"testing"

	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func largeTable(t testing.TB) transcriptTableData {
	t.Helper()
	var s strings.Builder
	s.WriteString("| Name | Value |\n|---|---|\n")
	for i := range 1000 {
		fmt.Fprintf(&s, "| Row %04d | Value %04d |\n", i, i)
	}
	return parsedTranscriptTable(t, s.String())
}

func TestTranscriptTableVirtualRowsKeepHeightAndSelection(t *testing.T) {
	a := testApp(t, "default")
	a.palette = design.Palette("gcode", false)
	table := largeTable(t)
	var rows transcriptTableRowsState
	// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
	scroll := ui.NewScrollState()
	width := float32(180)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.DisableAnimations()
		c.SetTheme(a.palette.UI())
		a.prepareTranscriptMarkdown()
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Selectable().Children(func() {
			ui.ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill)).TrackScroll(scroll).Children(func() { a.transcriptTableRows(table, []float32{width, width}, true, &rows) })
		})
	}, 400, 300)
	tt.Frame()
	if !rows.ready || rows.built > 30 {
		t.Fatalf("not virtualized after measurement: ready=%t built=%d", rows.ready, rows.built)
	}
	height := scroll.MaxY()
	if height < 30000 {
		t.Fatalf("lost natural table height: %v", height)
	}
	first, ok := tt.Find("Row 0000")
	if !ok {
		t.Fatal("first row missing")
	}
	last, ok := tt.Find("Value 0002")
	if !ok {
		t.Fatal("selection end missing")
	}
	tt.Press(ui.Point{X: first.X + 1, Y: first.Y + first.H/2}, 0)
	tt.MoveTo(ui.Point{X: last.X + last.W - 13, Y: last.Y + last.H/2})
	tt.Release(ui.Point{X: last.X + last.W - 13, Y: last.Y + last.H/2})
	tt.Key(ui.Cmd, ui.KeyC)
	selection := tt.Clipboard()
	if !strings.Contains(selection, "Row 0001") {
		t.Fatalf("cross-row selection missing: %q", selection)
	}
	for _, y := range []float32{12000, 25000, 5000, 0} {
		scroll.ScrollTo(scroll.X(), y)
		// Layout updates the table bounds before its visible rows are rebuilt.
		tt.Frame()
		tt.Frame()
		if rows.built > 30 || math.Abs(float64(scroll.MaxY()-height)) > 1 {
			t.Fatalf("jump %v built=%d height=%v want=%v", y, rows.built, scroll.MaxY(), height)
		}
		row := max(0, rows.first+2)
		if row > 0 && row < len(table.rows) && !tt.HasText(table.rows[row][0].text) {
			t.Fatalf("jump %v left visible row %d unbuilt", y, row)
		}
	}
	scroll.ScrollTo(scroll.X(), 20000)
	tt.Frame()
	tt.Frame()
	if tt.HasText("Row 0001") {
		t.Fatal("selected row remained built")
	}
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); got != selection {
		t.Fatalf("selection changed after culling: %q -> %q", selection, got)
	}
	scroll.ScrollTo(scroll.X(), 0)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Row 0001") {
		t.Fatal("old rows did not return")
	}
	tt.SetZoom(1.5)
	tt.Frame()
	if !rows.ready || rows.built > 30 {
		t.Fatalf("zoom did not remeasure/virtualize: ready=%t built=%d", rows.ready, rows.built)
	}
	width = 90
	tt.Resize(200, 300)
	tt.Frame()
	if !rows.ready || rows.built > 30 {
		t.Fatal("narrow resize did not settle")
	}
	if !strings.Contains(table.markdownText(), "Row 0999") || !strings.Contains(table.csvText(), "Value 0999") {
		t.Fatal("copy/export lost offscreen rows")
	}
}

func TestTranscriptTableVirtualRowsInsideListJump(t *testing.T) {
	a := testApp(t, "default")
	a.palette = design.Palette("gcode", false)
	table := largeTable(t)
	var rows transcriptTableRowsState
	// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
	var list *ui.ListElement[int, int]
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.DisableAnimations()
		c.SetTheme(a.palette.UI())
		a.prepareTranscriptMarkdown()
		// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
		list = ui.List([]int{0}, func(i int) int { return i }, func(_ int, _ ui.ListRow) { a.transcriptTableRows(table, []float32{180, 180}, true, &rows) })
		list.Style(style.Width(style.Fill), style.Height(style.Fill))
	}, 400, 300)
	tt.Frame()
	list.ScrollToEnd()
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Row 0999") {
		t.Fatalf("list end jump omitted final row: first=%d last=%d built=%d", rows.first, rows.last, rows.built)
	}
	tt.Frame()
	if rows.built > 30 {
		t.Fatalf("list stayed full after jump: %d", rows.built)
	}
	list.ScrollTo(0, style.Start)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Row 0000") {
		t.Fatal("list start jump omitted first row")
	}
}

func TestTranscriptTableAsyncCellHeightStaysFullyMounted(t *testing.T) {
	for _, source := range []string{"| A | B |\n|---|---|\n| ![image](asset:pending) | text |", "| A | B |\n|---|---|\n| $x^2$ | text |"} {
		a := testApp(t, "default")
		a.palette = design.Palette("gcode", false)
		a.state.Settings.Appearance.RenderMath = true
		table := parsedTranscriptTable(t, source)
		var rows transcriptTableRowsState
		tt := ui.NewTester(func() {
			c := ui.Current()
			c.SetTheme(a.palette.UI())
			a.prepareTranscriptMarkdown()
			a.transcriptTableRows(table, []float32{180, 180}, true, &rows)
		}, 400, 300)
		tt.Frame()
		if !rows.dynamic || rows.built != len(table.rows) {
			t.Fatalf("asynchronous cell culled: dynamic=%t built=%d", rows.dynamic, rows.built)
		}
	}
}

func BenchmarkTranscriptTableWarmRows(b *testing.B) {
	if err := assets.RegisterFonts(); err != nil {
		b.Fatal(err)
	}
	for _, full := range []bool{true, false} {
		b.Run(fmt.Sprintf("full=%t", full), func(b *testing.B) {
			backend, err := mock.New(mock.Options{Scenario: "default", Instant: true})
			if err != nil {
				b.Fatal(err)
			}
			a, err := NewWithOptions(backend, Options{})
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(a.Close)
			snapshot, err := backend.Snapshot(context.Background())
			if err != nil {
				b.Fatal(err)
			}
			a.state = snapshot
			a.palette = design.Palette("gcode", false)
			table := largeTable(b)
			var rows transcriptTableRowsState
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.DisableAnimations()
				c.SetTheme(a.palette.UI())
				a.prepareTranscriptMarkdown()
				ui.ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
					a.transcriptTableRows(table, []float32{180, 180}, true, &rows)
					if full {
						rows.dynamic = true
					}
				})
			}, 400, 300)
			tt.Frame()
			b.ReportMetric(float64(rows.built), "rows/frame")
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				tt.Frame()
			}
			b.ReportMetric(float64(rows.built), "rows/frame")
		})
	}
}

func TestTranscriptTableVirtualRowsFollowStreamingTail(t *testing.T) {
	a := testApp(t, "default")
	a.palette = design.Palette("gcode", false)
	table := largeTable(t)
	source := ui.NewSignal(table.markdownText() + "\nTail\n")
	// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.DisableAnimations()
		c.SetTheme(a.palette.UI())
		a.prepareTranscriptMarkdown()
		// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
		ui.List([]int{0}, func(i int) int { return i }, func(_ int, _ ui.ListRow) { markdown.View(source, &a.md) }).FollowEnd().Style(style.Width(style.Fill), style.Height(style.Fill))
	}, 400, 300)
	tt.Frame()
	for i := range 4 {
		source.Set(source.Peek() + fmt.Sprintf("\nTail %d\n", i))
		tt.Frame()
		if !tt.HasText("Row 0999") || !tt.HasText(fmt.Sprintf("Tail %d", i)) {
			t.Fatalf("following changed tail omitted final table row at update %d", i)
		}
	}
}
