package desktop

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Information scent: a search result says where it lives, not only what it is
// called. A screen reader hears the same project or branch a sighted reader
// sees in the row's subtitle, so relevance can be judged without opening it.
func TestPaletteResultCarriesWhereTheMatchLives(t *testing.T) {
	a := testApp(t, "default")
	a.toggleCommandPalette()
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	tt.Type("authentication")
	tt.Frame()
	var found string
	for _, info := range tt.AccessAll() {
		if strings.HasPrefix(info.Name, "Command: ") && strings.Contains(strings.ToLower(info.Name), "authentication") {
			found = info.Name
			break
		}
	}
	if found == "" {
		t.Fatalf("no result row in the tree: %v", tt.AccessAll())
	}
	if !strings.Contains(found, "Fieldnotes") {
		t.Fatalf("the result does not say where it lives: %q", found)
	}
}
