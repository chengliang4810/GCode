package desktop

import (
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func TestProjectPickerTruncationChineseNarrowWindow(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			a := testApp(t, "default")
			a.state.Settings.General.Language = "zh-CN"
			a.state.Settings.Appearance.Mode = theme
			a.refreshBackground()
			a.service = &truncatedDirectoryService{Service: a.service, listing: contracts.DirectoryListing{
				DeviceID: "local", Path: "/host", Home: "/host", Parent: "/", Truncated: true,
			}}
			a.openNewProject()
			a.projectBrowse("/host")
			tt := ui.NewTester(a.View, 560, 880)
			tt.SetLocale(a.state.Settings.General.Language)
			for _, text := range []string{"部分列表", "文件夹列表不完整", "输入完整路径可直接浏览。"} {
				if !tt.HasText(text) {
					t.Fatalf("missing localized truncation hint: %s", text)
				}
			}
		})
	}
}

func TestProjectPickerResultFitsLargeText(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			a := testApp(t, "default")
			a.state.Settings.Appearance.Mode = mode
			a.refreshBackground()
			a.openNewProject()
			rows := a.projectPickerRows()
			if len(rows) == 0 {
				t.Fatal("project picker has no device rows")
			}
			var textSize float32
			tt := ui.NewTester(func() {
				c := ui.Current()
				theme := a.palette.UI()
				theme.FontSize = design.UIFontSize * 2
				c.SetTheme(theme)
				textSize = design.TextSize(design.TextBase)
				a.newProjectDialog()
			}, 900, 600)
			tt.Frame()
			label := "Project folder: " + rows[0].title
			row, ok := tt.AccessByRole(ui.RoleButton, label)
			if !ok {
				t.Fatalf("project row %q missing", label)
			}
			if row.Bounds.H < textSize+2*design.ResultRow().PaddingY {
				t.Fatalf("project row clips large text: height=%g text=%g", row.Bounds.H, textSize)
			}
			if err := tt.Click(label); err != nil {
				t.Fatalf("large-text project row is not clickable: %v", err)
			}
			if a.newProject.step != 1 {
				t.Fatalf("device choice did not open locations: step=%d", a.newProject.step)
			}
		})
	}
}
