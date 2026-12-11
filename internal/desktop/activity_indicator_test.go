package desktop

import (
	"context"
	"fmt"
	"math"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"

	"github.com/egoist/mygo/plugins/loading"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The indicator slot is the shared control size: the trunk under a running
// group starts at the slot's center whichever indicator is chosen, and the
// settings preview draws at the same size. The choices come from MyGo.
func TestActivityIndicatorSlotAndChoices(t *testing.T) {
	if activityGlyphSize != design.Controls().IndicatorSize || activityGlyphSize != 12 {
		t.Fatalf("indicator slot %v left the shared control size %v", activityGlyphSize, design.Controls().IndicatorSize)
	}
	all := loading.All()
	options := activityIndicatorOptions()
	if len(options) != len(all) || options[0] != (settingOption{"Slide", "Slide"}) {
		t.Fatalf("choices = %+v", options)
	}
	i := 1
	for _, spinner := range all {
		if spinner.Name == "Slide" {
			continue
		}
		if options[i] != (settingOption{spinner.Name, spinner.Name}) {
			t.Fatalf("choice %d = %+v, want the plugin's %q", i, options[i], spinner.Name)
		}
		i++
	}
	if got := contracts.DefaultSettings().Appearance.ActivityIndicator; got != "Slide" {
		t.Fatalf("default indicator = %q, want Slide", got)
	}
	for _, name := range []string{"", "No such indicator"} {
		if got := activitySpinner(name).Name; got != "Slide" {
			t.Fatalf("indicator for %q = %q, want Slide", name, got)
		}
	}
}

// A running tool group shows the chosen indicator in front of its status, in
// a fixed slot so the caption and trunk keep their positions across choices.
func TestTranscriptActivityIndicatorFollowsAppearance(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark-%t", dark), func(t *testing.T) {
			a := testApp(t, "default")
			a.state.Settings.Appearance.ReduceMotion = true
			started := time.Date(2026, 11, 27, 8, 0, 0, 0, time.UTC)
			a.now = func() time.Time { return started.Add(17 * time.Second) }
			for i := range a.state.Sessions {
				if a.state.Sessions[i].ID == "chat-0" {
					a.state.Sessions[i].Status = contracts.Working
				}
			}
			m := activityFixture()
			m.Streaming = true
			m.Blocks = []contracts.Block{m.Blocks[0], m.Blocks[1]}
			a.state.Runs = []contracts.Run{{ID: m.TurnID, SessionID: m.SessionID, Status: runStatusRunning, StartedAt: started}}
			a.state.Messages[m.SessionID] = []contracts.Message{m}
			tt := transcriptTester(t, a, &m, 760, 700, dark)
			const caption = "Reading README.md…"
			if countExactLabels(tt.Texts(), caption) != 1 {
				t.Fatalf("status missing: %v", tt.Texts())
			}
			if !tt.HasText("Working") {
				t.Fatal("default indicator missing its accessible label")
			}
			want, _ := tt.Find(caption)
			header, headerOK := tt.Find(activityLabel(t, a, m.SessionID) + ": " + caption)
			railX := want.X - activityTextGap - activityGlyphSize/2
			if !headerOK || math.Abs(float64(header.X+activityTrunkX-railX)) > .01 {
				t.Fatalf("trunk must start at the status slot's center: header=%+v caption=%+v", header, want)
			}
			for _, s := range loading.All() {
				a.state.Settings.Appearance.ActivityIndicator = s.Name
				tt.Frame()
				got, ok := tt.Find(caption)
				if !ok || got != want {
					t.Fatalf("%s moved the caption: %+v want %+v", s.Name, got, want)
				}
				indicator, ok := tt.Find("Working")
				if !ok {
					t.Fatalf("%s did not draw its indicator: %v", s.Name, tt.Texts())
				}
				if indicator.H != activityGlyphSize || math.Abs(float64(indicator.X+indicator.W/2-railX)) > .01 {
					t.Fatalf("%s left the slot: %+v caption %+v", s.Name, indicator, want)
				}
				if indicator.Y < header.Y-.01 || indicator.Y+indicator.H > header.Y+header.H+.01 {
					t.Fatalf("%s left the status row: %+v header %+v", s.Name, indicator, header)
				}
				painted := false
				for try := 0; try < 4 && !painted; try++ {
					painted = indicatorPaintsIn(tt, indicator, a.palette.Background)
					if !painted {
						tt.Advance(250 * time.Millisecond)
					}
				}
				if !painted {
					t.Fatalf("%s painted nothing in its slot %+v", s.Name, indicator)
				}
			}
			a.state.Settings.Appearance.ActivityIndicator = "No such indicator"
			tt.Frame()
			if !tt.HasText("Working") {
				t.Fatal("an unknown indicator name did not render the fallback")
			}
			if got, _ := tt.Find(caption); got != want {
				t.Fatalf("the fallback moved the caption: %+v want %+v", got, want)
			}
		})
	}
}

// indicatorPaintsIn reports whether anything in r differs from the background.
func indicatorPaintsIn(tt *ui.Tester, r ui.Rect, background style.Color) bool {
	frame := tt.Image()
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			p := frame.RGBAAt(x, y)
			if absChannel(p.R, background.R) > 3 || absChannel(p.G, background.G) > 3 || absChannel(p.B, background.B) > 3 {
				return true
			}
		}
	}
	return false
}

func TestAppearanceActivityIndicatorSelectionPersists(t *testing.T) {
	app, backend := settingsTestApp(t)
	app.section = "Appearance"
	app.palette = design.Palette("gcode-dark", true)
	tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(app.palette.UI()); app.settingsView() }, 1000, 1400)
	if !tt.HasText("Loading indicator") {
		t.Fatal("appearance page lost the loading indicator row")
	}
	if err := tt.Click("Choose Loading indicator"); err != nil {
		t.Fatal(err)
	}
	for _, option := range activityIndicatorOptions() {
		if !tt.HasText(option.label) {
			t.Fatalf("indicator option %q missing", option.label)
		}
	}
	if err := tt.Click("Arc"); err != nil {
		t.Fatal(err)
	}
	if app.state.Settings.Appearance.ActivityIndicator != "Arc" {
		t.Fatalf("selection did not reach app state: %q", app.state.Settings.Appearance.ActivityIndicator)
	}
	snapshot, err := backend.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Settings.Appearance.ActivityIndicator != "Arc" {
		t.Fatalf("selection was not persisted: %q", snapshot.Settings.Appearance.ActivityIndicator)
	}
	tt.Frame()
	if !tt.HasText("Arc") {
		t.Fatal("trigger did not show the chosen indicator")
	}
	if err := tt.Click("Choose Loading indicator"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Slide"); err != nil {
		t.Fatal(err)
	}
	if app.state.Settings.Appearance.ActivityIndicator != "Slide" {
		t.Fatalf("Slide selection did not persist: %q", app.state.Settings.Appearance.ActivityIndicator)
	}
}

func TestAppearanceActivityIndicatorChineseNarrowPage(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.state.Settings.General.Language = "zh-CN"
	app.OpenRoute("settings/Appearance")
	// Narrow, and tall enough to reach the row at the end of the motion card.
	tt := ui.NewTester(app.View, 700, 1600)
	tt.SetLocale(app.state.Settings.General.Language)
	if !tt.HasText("加载图标") || !tt.HasText("滑动") {
		t.Fatalf("Chinese appearance page lost the loading indicator row: %v", tt.Texts())
	}
	if err := tt.Click("选择加载图标"); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"滑动", "弧线", "弹跳圆点", "经典 v2", "波浪"} {
		r, ok := tt.Find(label)
		if !ok || r.X < -1 || r.X+r.W > 701 {
			t.Fatalf("indicator option %q overflows the narrow page: %+v", label, r)
		}
	}
	if err := tt.Click("弧线"); err != nil {
		t.Fatal(err)
	}
	if app.state.Settings.Appearance.ActivityIndicator != "Arc" {
		t.Fatalf("Chinese selection did not persist: %q", app.state.Settings.Appearance.ActivityIndicator)
	}
}
