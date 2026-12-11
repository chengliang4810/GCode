package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Hover intent: a pointer that crosses a row on its way elsewhere must not
// open the row's hover card; only a pointer that rests there does.
func TestHoverCardWaitsForIntent(t *testing.T) {
	a := testApp(t, "default")
	tt := ui.NewTester(a.View, 1320, 880)
	row, ok := tt.Find("Fix authentication redirects")
	if !ok {
		t.Fatal("row not found")
	}
	tt.MoveTo(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
	tt.Frame()
	if _, shown := tt.Find("fieldnotes/fix-authentication-redirects"); shown {
		t.Fatal("hovering for one frame already opened the card")
	}
	tt.MoveTo(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
	tt.Advance(200_000_000)
	tt.Frame()
	if _, shown := tt.Find("fieldnotes/fix-authentication-redirects"); shown {
		t.Fatal("a passing pointer opened the card")
	}
	tt.Advance(700_000_000)
	tt.Frame()
	if _, shown := tt.Find("fieldnotes/fix-authentication-redirects"); !shown {
		t.Fatal("a resting pointer never opened the card")
	}
}
