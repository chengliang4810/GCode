package desktop

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestDarkThemeRevealsFromTrigger(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(fmt.Sprint(reduced), func(t *testing.T) {
			app, _ := settingsTestApp(t)
			p := &app.state.Settings.Appearance
			p.Mode, p.ThemeID, p.MotionPreference, p.ReduceMotion = "light", "", "full", reduced
			app.navigate("settings/Appearance")
			tt := ui.NewTester(app.View, 1100, 800)
			t.Cleanup(tt.Close)
			tt.Advance(time.Second)
			trigger, ok := tt.Find("Appearance Dark")
			if !ok {
				t.Fatal("missing theme trigger")
			}
			prior := tt.Image()
			if err := tt.Click("Appearance Dark"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Advance(115 * time.Millisecond)
			during := tt.Image()
			tt.Advance(400 * time.Millisecond)
			final := tt.Image()
			var inside, outside, near, far, oldText, readable int
			center := trigger.Center()
			for y := 20; y < 780; y += 5 {
				for x := 5; x < 1095; x += 5 {
					before := int(prior.RGBAAt(x, y).G)
					after := int(final.RGBAAt(x, y).G)
					mid := int(during.RGBAAt(x, y).G)
					dx, dy := float32(x)-center.X, float32(y)-center.Y
					d2 := dx*dx + dy*dy
					if d2 > 650*650 && before < 75 && after > 170 {
						oldText++
						if mid < 125 {
							readable++
						}
					}
					if before-after < 110 {
						continue
					}
					switch {
					case d2 < 110*110:
						near++
						if mid < (before+after)/2 {
							inside++
						}
					case d2 > 650*650:
						far++
						if mid < (before+after)/2 {
							outside++
						}
					}
				}
			}
			if near < 40 || far < 40 || inside*10 < near*8 || (outside*2 > far) != reduced {
				t.Fatalf("dark pixels near=%d/%d far=%d/%d reduced=%v", inside, near, outside, far, reduced)
			}
			if oldText < 5 || (readable*2 > oldText) == reduced {
				t.Fatalf("outgoing text contrast=%d/%d reduced=%v", readable, oldText, reduced)
			}
			if radio, ok := tt.AccessByRole(ui.RoleRadio, "Appearance Dark"); !ok || !radio.Checked || !radio.Focused {
				t.Fatalf("theme lost focus: %+v", radio)
			}
		})
	}
}
