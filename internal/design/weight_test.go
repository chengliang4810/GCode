package design

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Visual weight: what a page wants read first must be the strongest ink on
// it, then the body, then the secondary status. The order holds in every
// theme, so a reader scanning the page meets the same hierarchy everywhere.
func TestTextHierarchyKeepsItsWeightOrder(t *testing.T) {
	for _, variant := range Themes() {
		palette := Palette(variant.ID, variant.Appearance == "dark")
		for _, surface := range []struct {
			name    string
			element ui.Color
		}{
			{"background", palette.Background},
			{"card", palette.Card},
			{"dialog", palette.Dialog},
		} {
			text := contrast(palette.Text, surface.element)
			muted := contrast(palette.Muted, surface.element)
			faint := contrast(palette.Faint, surface.element)
			if text <= muted || muted <= faint {
				t.Errorf("%s on %s: text %g, muted %g, faint %g — want text > muted > faint",
					variant.ID, surface.name, text, muted, faint)
			}
		}
	}
}
