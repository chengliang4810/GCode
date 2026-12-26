package desktop

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestProjectPickerTruncatedStatus(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		for _, width := range []int{560, 1320} {
			t.Run(fmt.Sprintf("%s/%d", theme, width), func(t *testing.T) {
				a := pickerApp(t)
				a.state.Devices[0].Name = strings.Repeat("engineering-", 6) + "local"
				a.state.Settings.Appearance.Mode = theme
				a.refreshBackground()
				a.openNewProject()
				a.chooseProjectDevice("local")
				a.newProject.locations.Truncated = true
				tt := ui.NewTester(a.View, float32(width), 880)
				if !tt.HasText("Partial list") {
					t.Fatal("truncated locations were silently presented as complete")
				}
				tt.Key(0, ui.KeyEnter)
				a.newProject.listing.Truncated = true
				a.updateProjectPicker()
				tt.Frame()
				if a.newProject.step != 2 || !tt.HasText("Partial list") {
					t.Fatal("truncated directory status missing or Home navigation blocked")
				}
				if _, ok := tt.Find("Project folder: notes"); !ok {
					t.Fatal("truncation hid available directory rows")
				}
				a.newProject.listing.Entries = nil
				a.updateProjectPicker()
				tt.Frame()
				if !tt.HasText("Folder list is incomplete") || !tt.HasText("Enter a path to browse directly.") || tt.HasText("No folders here") {
					t.Fatal("incomplete empty listing was confused with a known-empty directory")
				}
				if err := tt.Click("Edit path"); err != nil {
					t.Fatal(err)
				}
				if !a.newProject.pathEdit {
					t.Fatal("truncation disabled direct path input")
				}
				a.projectBrowse(t.TempDir())
				tt.Frame()
				if tt.HasText("Partial list") || !tt.HasText("No folders here") {
					t.Fatal("a complete subsequent result retained stale truncation status")
				}
			})
		}
	}
}
