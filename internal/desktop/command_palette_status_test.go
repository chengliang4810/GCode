package desktop

import (
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestCommandPaletteTruncationIsAccessible(t *testing.T) {
	a := testApp(t, "default")
	a.paletteVisibility().Set(true)
	a.commands.result = contracts.WorkspaceSearchResult{Truncated: true}
	view := ui.NewTester(a.View, 900, 700)
	if _, ok := view.AccessByRole(ui.RoleStatus, "Search reached its limit; narrow the query."); !ok {
		t.Fatal("missing accessible truncation status")
	}
}

func TestCommandPaletteSearchStatusStates(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		for _, test := range []struct {
			name, query, err, want string
			tab                    int
			loading                bool
		}{
			{"recent-files-loading", "", "", "Searching…", 3, true},
			{"query-loading", "zzzz-no-match", "", "Searching…", 0, true},
			{"query-error", "zzzz-no-match", "workspace search is unavailable", "Search unavailable", 0, false},
			{"no-recent-files", "", "", "No recent files", 3, false},
			{"no-matches", "zzzz-no-match", "", "No results", 0, false},
			{"short-file-query", " 文 ", "", "Enter at least two characters to search files.", 3, false},
			{"file-query-no-matches", "zzzz-no-match", "", "No results", 3, false},
		} {
			t.Run(mode+"/"+test.name, func(t *testing.T) {
				a := testApp(t, "default")
				a.selectSession("chat-0")
				a.paletteVisibility().Set(true)
				a.paletteQuery = test.query
				a.state.Settings.Appearance.Mode = mode
				a.state.Settings.Appearance.ThemeID = "gcode-" + mode
				a.commands = commandPaletteState{tab: test.tab, loading: test.loading, error: test.err}
				view := ui.NewTester(a.View, 900, 700)
				captureFrostEvidence(t, view, "palette-"+mode+"-"+test.name)
				for _, status := range []string{"Searching…", "Search unavailable", "No recent files", "No results"} {
					if view.HasText(status) != (status == test.want) {
						t.Fatalf("want %q only, status %q has incorrect visibility: %v", test.want, status, view.Texts())
					}
				}
				if _, ok := view.AccessByRole(ui.RoleStatus, test.want); !ok {
					t.Fatalf("missing accessible search status %q", test.want)
				}
				if test.err != "" && !view.HasText(test.err) {
					t.Fatalf("error detail is missing: %v", view.Texts())
				}
			})
		}
	}
}
