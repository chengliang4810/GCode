package main

import (
	"fmt"
	"math"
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
	tt.Frame()
	if !tt.HasText(a.t("Conversation data is unavailable")) || tt.HasText(empty) {
		t.Fatalf("failed history shows %v", tt.Texts())
	}
	a.link.historyReceived = a.openSession
	tt.Frame()
	if !tt.HasText(empty) || tt.HasText(loading) {
		t.Fatalf("confirmed empty history shows %v", tt.Texts())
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
			tt := ui.NewTester(func(c *ui.Context) { a.view(c) }, tc.width, tc.height)
			tt.SetDark(tc.dark)
			tt.Frame()
			position := a.conversationNavigation(a.openSession)
			if !tt.HasText("Historical message 319") {
				t.Fatalf("history did not start at the newest message, offset %g/%g", position.scroll.Y, position.scroll.MaxY)
			}
			// Scroll all the way up using the transcript's actual viewport.
			x := float32(tc.width) - 140
			tt.Scroll(x, 280, 0, -100000)
			if tt.HasText("Historical message 119") || !tt.HasText("Historical message 120") {
				t.Fatalf("initial history did not show its bounded tail at the top, offset %g/%g", position.scroll.Y, position.scroll.MaxY)
			}
			before := historyTextY(t, tt, "Historical message 120")
			if err := tt.Click("Earlier"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			after := historyTextY(t, tt, "Historical message 120")
			if math.Abs(float64(before-after)) > 1 {
				t.Fatalf("older rows moved the visible message from Y=%g to Y=%g", before, after)
			}
			tt.Scroll(x, 280, 0, -100000)
			if !tt.HasText("Historical message 20") {
				t.Fatalf("first earlier page was not exposed: %v", tt.Texts())
			}
			if err := tt.Click("Earlier"); err != nil {
				t.Fatal(err)
			}
			tt.Scroll(x, 280, 0, -100000)
			if !tt.HasText("Historical message 0") || tt.HasText("Earlier") {
				t.Fatalf("history did not reach the beginning: %v", tt.Texts())
			}
			anchor := historyTextY(t, tt, "Historical message 0")
			message := reply("new-live-reply", a.openSession, "A new live reply")
			a.link.mirror.upsertMessage(contracts.Event{SessionID: a.openSession, Message: &message})
			tt.Frame()
			if y := historyTextY(t, tt, "Historical message 0"); math.Abs(float64(y-anchor)) > 1 {
				t.Fatalf("a live reply moved the history viewport from Y=%g to Y=%g", anchor, y)
			}
			if err := tt.Click("Back to latest"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.HasText("A new live reply") || tt.HasText("Back to latest") {
				t.Fatalf("latest message or jump state is wrong: %v", tt.Texts())
			}
		})
	}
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
