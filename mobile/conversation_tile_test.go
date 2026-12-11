package main

import (
	"math"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestProjectConversationTileUsesReferenceMosaicGeometry(t *testing.T) {
	names := []string{"A", "B", "C", "D", "E", "F", "G", "H", "I"}
	const width = 320
	for _, tc := range []struct {
		name    string
		columns int
	}{
		{name: "2x2", columns: 2},
		{name: "3x3", columns: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
			k := phoneTokens()
			tt := ui.NewTester(func() {
				// TODO(mygo 1.0): .Background(k.Page) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(k.Page)).Children(func() {
					conversationRow(k, rowOptions{
						Title: "Reference project", Project: true, Tiles: names[:tc.columns*tc.columns],
					})
				})
			}, width, 100)
			tt.SetScale(4)
			row := buttonBox(t, tt, "Reference project")
			left := row.X + k.ListPadding
			top := row.Y + k.ProjectRowPadding
			if want := k.ProjectLeading + 2*k.ProjectRowPadding; row.H != want {
				t.Fatalf("mosaic changed its outer row height: %g, want %g", row.H, want)
			}

			side := (k.ProjectLeading - 2*k.ProjectTileInset - float32(tc.columns-1)*k.ProjectTileGap) / float32(tc.columns)
			color := tileTone(names[0])
			first, pixels := boxOf(tt, width, left, top, left+k.ProjectLeading/2, top+k.ProjectLeading/2, isColor(color))
			close := func(got, want float32) bool { return math.Abs(float64(got-want)) <= 0.5 }
			if pixels == 0 || !close(first.X-left, k.ProjectTileInset) || !close(first.Y-top, k.ProjectTileInset) ||
				!close(first.W, side) || !close(first.H, side) {
				t.Fatalf("first mosaic chip = %+v, want %g DIP square inset %g DIP", first, side, k.ProjectTileInset)
			}
			nextX := left + k.ProjectTileInset + side + k.ProjectTileGap
			lastTop, pixels := boxOf(tt, width, nextX-0.5, top, nextX+side+0.5, top+k.ProjectLeading/2, isColor(tileTone(names[1])))
			if pixels == 0 || !close(lastTop.X, nextX) {
				t.Fatalf("second mosaic chip = %+v, want x=%g after the shared gutter", lastTop, nextX)
			}
		})
	}
}
