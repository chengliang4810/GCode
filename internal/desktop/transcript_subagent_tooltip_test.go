package desktop

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

func TestSubagentTooltipOnlyWhenTitleIsTruncated(t *testing.T) {
	const task = "Implement the desktop call trajectory toggle"
	for _, theme := range []string{"dark", "light"} {
		t.Run(theme, func(t *testing.T) {
			a := testApp(t, "default")
			tt := ui.NewTester(func() {
				viewTheme := ui.LightTheme()
				if theme == "dark" {
					viewTheme = ui.DarkTheme()
				}
				ui.Themed(viewTheme).Children(func() {
					ui.Column().Style(s.Padding(40, 12)).Children(func() {
						a.transcriptSubagent(contracts.Subagent{Name: "Worker", Task: task})
					})
				})
			}, 600, 200)
			assertTip := func(want bool) {
				t.Helper()
				tt.Advance(time.Second)
				count := 0
				for _, text := range tt.Texts() {
					if text == task {
						count++
					}
				}
				if (count > 1) != want {
					t.Fatalf("tooltip expected %v, texts %q", want, tt.Texts())
				}
			}
			tt.MoveTo(ui.Point{X: 75, Y: 55})
			assertTip(false)
			tt.Resize(200, 200)
			assertTip(true)
			tt.Resize(600, 200)
			assertTip(false)
		})
	}
}
