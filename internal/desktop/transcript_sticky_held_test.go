package desktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// A group header only hides the rows that scroll under it while it is held at
// the top of the list. A header still inside the list must stay see-through:
// a group whose rows were clipped away by the list reported a position above
// its own header, and painting there drew a stray band over the conversation.
func TestHeldAtTopOnlyForHeadersAtTheListTop(t *testing.T) {
	const tolerance = transcriptStickyTolerance
	viewport := ui.Rect{X: 0, Y: 0, W: 700, H: 600}
	for _, test := range []struct {
		name          string
		header, group ui.Rect
		want          bool
	}{
		{"new group at the list top", ui.Rect{Y: 0, H: 26}, ui.Rect{Y: 0, H: 26}, false},
		{"header inside the list", ui.Rect{Y: 248, H: 26}, ui.Rect{Y: 248, H: 26}, false},
		{"clipped group above its header", ui.Rect{Y: 248, H: 26}, ui.Rect{Y: 0, H: 26}, false},
		{"held header over a scrolled group", ui.Rect{Y: 0, H: 26}, ui.Rect{Y: -520, H: 2400}, true},
		{"held header inside the top tolerance", ui.Rect{Y: tolerance - 1, H: 26}, ui.Rect{Y: -520, H: 2400}, true},
	} {
		if got := heldAtTop(test.header, test.group, viewport); got != test.want {
			t.Fatalf("%s: heldAtTop=%t, want %t", test.name, got, test.want)
		}
	}
	if heldAtTop(ui.Rect{Y: 0, H: 26}, ui.Rect{Y: -520, H: 2400}, ui.Rect{}) {
		t.Fatal("a header without a list viewport painted a backdrop")
	}
}
