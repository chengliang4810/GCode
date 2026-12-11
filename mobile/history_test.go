package main

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/remote"
)

func TestMobileHistoryDistinguishesLoadingAndEmpty(t *testing.T) {
	a := newApp()
	a.openSession, a.screen = "history", screenTranscript
	a.link.client = &remote.Client{}
	a.link.mirror.state.Sessions = []contracts.Session{{ID: a.openSession}}
	tt := build(t, a)
	loading := a.t("Loading conversation…")
	empty := a.t("This conversation has no messages yet.")
	if !tt.HasText(loading) || tt.HasText(empty) {
		t.Fatalf("unconfirmed history shows %v", tt.Texts())
	}
	a.link.history.watchFailed = true
	a.hostProjectionChanged()
	tt.Frame()
	if tt.HasText(a.t("Conversation data is unavailable")) || tt.HasText(empty) {
		t.Fatalf("failed history shows %v", tt.Texts())
	}
	a.link.historyReceived = a.openSession
	a.hostProjectionChanged()
	tt.Frame()
	if !tt.HasText(empty) || tt.HasText(loading) {
		t.Fatalf("confirmed empty history shows %v", tt.Texts())
	}
}

func TestMobileHistoryKeepsLastReadRowsWhileReopening(t *testing.T) {
	a := newApp()
	a.openSession, a.screen = "gate", screenTranscript
	a.link.client = &remote.Client{}
	a.link.mirror = syntheticMirror(2)
	a.link.mirror.state.Messages[a.openSession][0].Blocks[0].Text = "Last read message"
	a.link.rememberHistoryLocked(a.openSession)
	delete(a.link.mirror.state.Messages, a.openSession)
	a.link.historyReceived = "another-conversation"
	a.link.phase = phaseLost
	tt := build(t, a)
	if !tt.HasText("Last read message") || tt.HasText(a.t("Loading conversation…")) {
		t.Fatalf("cached history did not render immediately: %v", tt.Texts())
	}
}

func TestMobileHistoryPagesEarlierAndReturnsToLatest(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width, height int
		dark          bool
	}{
		{name: "narrow dark", width: 320, height: 700, dark: true},
		{name: "wide light", width: 800, height: 860},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newApp()
			a.language = i18n.English
			a.openSession, a.screen = "gate", screenTranscript
			a.link.client = &remote.Client{}
			a.link.historyReceived = a.openSession
			a.link.mirror = syntheticMirror(transcriptLimit + historyPageSize + 20)
			for i, message := range a.link.mirror.state.Messages[a.openSession] {
				message.Blocks[0].Text = fmt.Sprintf("Historical message %d", i)
			}
			tt := ui.NewTester(func() { a.view() }, float32(tc.width), float32(tc.height))
			tt.SetDark(tc.dark)
			tt.Frame()
			if !tt.HasText("Historical message 319") {
				t.Fatal("history did not start at the newest message")
			}
			// Scroll all the way up using the transcript's actual viewport.
			x := float32(tc.width) - 140
			tt.Scroll(ui.Point{X: x, Y: 280}, 0, -100000)
			before := historyTextY(t, tt, "Historical message 120")
			tt.Frame()
			if start := a.link.history.first[a.openSession]; start == "" {
				t.Fatal("top scroll did not expand history")
			}
			after := historyTextY(t, tt, "Historical message 120")
			if math.Abs(float64(before-after)) > 1 {
				t.Fatalf("older rows moved the visible message from Y=%g to Y=%g", before, after)
			}
			for attempts := 0; attempts < 5 && !tt.HasText("Historical message 0"); attempts++ {
				tt.Scroll(ui.Point{X: x, Y: 280}, 0, -100000)
			}
			if !tt.HasText("Historical message 0") || tt.HasText("Earlier") {
				t.Fatalf("history did not reach the beginning: %v", tt.Texts())
			}
			anchor := historyTextY(t, tt, "Historical message 0")
			message := reply("new-live-reply", a.openSession, "A new live reply")
			a.link.mirror.upsertMessage(contracts.Event{SessionID: a.openSession, Message: &message})
			a.hostProjectionChanged()
			tt.Frame()
			if y := historyTextY(t, tt, "Historical message 0"); math.Abs(float64(y-anchor)) > 1 {
				t.Fatalf("a live reply moved the history viewport from Y=%g to Y=%g", anchor, y)
			}
			label := a.t("Back to latest")
			button, found := tt.AccessByRole(ui.RoleButton, label)
			if !found || icon("arrow-down") == nil {
				t.Fatal("expected an icon-only button with an accessible label")
			}
			tt.ClickAt(ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2})
			tt.Frame()
			_, found = tt.AccessByRole(ui.RoleButton, label)
			if !tt.HasText("A new live reply") || found {
				t.Fatalf("latest message or jump state is wrong: %v", tt.Texts())
			}
		})
	}
}

func TestMobileHistoryRestoresMessagePixelsAfterRemount(t *testing.T) {
	a := newApp()
	a.openSession, a.screen = "gate", screenTranscript
	a.link.client = &remote.Client{}
	a.link.historyReceived = a.openSession
	a.link.mirror = syntheticMirror(120)
	for i, message := range a.link.mirror.state.Messages[a.openSession] {
		message.Blocks[0].Text = fmt.Sprintf("Restore message %d%s", i, strings.Repeat("\nA second line", i%6))
	}
	tt := ui.NewTester(func() { a.view() }, 360, 760)
	tt.Frame()
	tt.Scroll(ui.Point{X: 240, Y: 320}, 0, -1307)
	var label string
	var before float32
	for _, entry := range tt.AccessAll() {
		if strings.HasPrefix(entry.Name, "Restore message ") && entry.Bounds.Y > 150 && entry.Bounds.Y < 450 {
			label, before = entry.Name, entry.Bounds.Y
			break
		}
	}
	if label == "" {
		t.Fatal("no message in the middle of the scrolled viewport")
	}
	a.screen = screenSettings
	a.repaint()
	for range 3 {
		tt.Frame()
	}
	if tt.HasText(label) {
		t.Fatal("transcript still mounted on the settings screen")
	}
	a.screen = screenTranscript
	a.repaint()
	tt.Frame()
	for _, entry := range tt.AccessAll() {
		if entry.Name == label {
			if y := entry.Bounds.Y; math.Abs(float64(y-before)) > 1 {
				t.Fatalf("remount moved the message from Y=%g to Y=%g", before, y)
			}
			return
		}
	}
	t.Fatalf("remount lost the message at Y=%g (%q)", before, label)
}

func historyTextY(t *testing.T, tt *ui.Tester, label string) float32 {
	t.Helper()
	for _, entry := range tt.AccessAll() {
		if entry.Name == label {
			return entry.Bounds.Y
		}
	}
	t.Fatalf("could not find %q in %v", label, tt.Texts())
	return 0
}

func TestMobileHistoryKeepsTurnTogetherAcrossPageBoundary(t *testing.T) {
	messages := syntheticMirror(transcriptLimit + 3).state.Messages["gate"]
	for i := 1; i <= 3; i++ {
		messages[i].Role, messages[i].TurnID = "assistant", "same-turn"
	}
	messages[2].TurnID = "continuation-turn"
	messages[2].ContinuationOf = messages[1].ID
	if got := recentHistoryStart(messages); got != 1 {
		t.Fatalf("history starts at index %d, want the start of the turn", got)
	}
	l := newLink()
	l.mirror.state.Messages = map[string][]contracts.Message{"gate": messages}
	l.revealEarlier("gate")
	if got := l.historyViewLocked("gate", messages); got.start != 0 || got.canPage {
		t.Fatalf("history did not expose the entire projection: %+v", got)
	}
}
