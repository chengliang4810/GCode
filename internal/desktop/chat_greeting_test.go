package desktop

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestComposerGreeting(t *testing.T) {
	a := testApp(t, "default")
	a.selectSession("chat-0")
	var now time.Time
	tt := ui.NewTester(func() { now = ui.Current().Now(); a.View() }, 900, 800)
	greeting := a.t(composerGreetingKey(now.Local().Hour()))
	if _, ok := tt.Find(greeting); ok {
		t.Fatal("greeting is visible in an existing conversation")
	}
	if err := tt.Click("New conversation"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(0)
	heading, ok := tt.Find(greeting)
	if !ok {
		t.Fatal("new conversation greeting is missing")
	}
	input, ok := tt.Find("Message")
	if !ok || heading.Y+heading.H > input.Y {
		t.Fatal("greeting must appear above the input")
	}
}

func TestComposerGreetingCollapsesDuringSend(t *testing.T) {
	for _, tc := range []struct {
		name, theme, language string
		width                 int
	}{
		{"light-narrow", "light", "en", 900},
		{"dark-wide", "dark", "en", 1600},
		{"light-wide-Chinese", "light", "zh-CN", 1600},
		{"dark-narrow-Chinese", "dark", "zh-CN", 900},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t, "default")
			a.state.Settings.Appearance.Mode = tc.theme
			a.state.Settings.Appearance.ThemeID = "gcode-" + tc.theme
			a.state.Settings.Appearance.MotionPreference = "full"
			a.state.Settings.Appearance.ReduceMotion = false
			a.state.Settings.General.Language = tc.language
			a.saveSettings()
			var now time.Time
			tt := ui.NewTester(func() { now = ui.Current().Now(); a.View() }, float32(tc.width), 880)
			tt.SetLocale(tc.language)
			message := a.t("Message")
			greeting := a.t(composerGreetingKey(now.Local().Hour()))
			if err := tt.Click(message); err != nil {
				t.Fatal(err)
			}
			tt.Type("Send with a greeting")
			before, ok := tt.Find(message)
			if !ok {
				t.Fatal("composer is missing")
			}
			tt.Key(0, ui.KeyEnter)
			if _, ok := tt.Find(greeting); !ok {
				t.Fatal("greeting disappeared before its exit animation")
			}
			captureWorkbenchAudit(t, tt, "greeting-send-start-"+tc.name)
			previous := before.Y
			for frame := 0; frame < 40; frame++ {
				tt.Advance(16 * time.Millisecond)
				box, ok := tt.Find(message)
				if !ok || box.Y < previous-.5 {
					t.Fatalf("frame %d: composer jumped upward from %g to %g", frame, previous, box.Y)
				}
				previous = box.Y
				if frame == 3 {
					captureWorkbenchAudit(t, tt, "greeting-send-transition-"+tc.name)
				}
			}
			if _, ok := tt.Find(greeting); ok {
				t.Fatal("greeting remained after docking")
			}
			if !tt.Focused(message) {
				t.Fatal("send animation lost editor focus")
			}
		})
	}
}

func TestComposerGreetingKey(t *testing.T) {
	for _, tc := range []struct {
		name       string
		start, end int
		want       string
	}{
		{name: "overnight", start: 0, end: 4, want: "It's late—remember to take care of yourself."},
		{name: "early morning", start: 5, end: 8, want: "Morning, ready when you are"},
		{name: "morning", start: 9, end: 11, want: "Morning, how can I help?"},
		{name: "noon", start: 12, end: 13, want: "Noon break?"},
		{name: "afternoon", start: 14, end: 17, want: "Good afternoon! Leave the rest to me."},
		{name: "evening", start: 18, end: 22, want: "Evening, nice work today"},
		{name: "late night", start: 23, end: 23, want: "It's late—remember to take care of yourself."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for hour := tc.start; hour <= tc.end; hour++ {
				if got := composerGreetingKey(hour); got != tc.want {
					t.Errorf("hour %d: got %q, want %q", hour, got, tc.want)
				}
			}
		})
	}
}
