package main

import (
	"testing"
	"time"

	"gcode/internal/contracts"

	"github.com/egoist/mygo/ui"
)

func TestConversationSwipe(t *testing.T) {
	for _, width := range []int{360, 800} {
		a := newApp()
		a.screen, a.openSession = screenTranscript, "newer"
		a.link.mirror.state.Projects = []contracts.Project{{ID: "work"}}
		a.link.mirror.state.Sessions = []contracts.Session{
			{ID: "older", ProjectID: "work", UpdatedAt: time.Unix(1, 0)},
			{ID: "newer", ProjectID: "work", UpdatedAt: time.Unix(2, 0)},
		}
		a.conversationNavigation("newer").draftSignal().Set("unfinished")
		tt := ui.NewTester(a.view, float32(width), 800)
		x := float32(width - 60)
		drag := func(fromX, fromY, toX, toY float32) {
			tt.FingerDown(ui.Point{X: fromX, Y: fromY})
			tt.FingerMove(ui.Point{X: (fromX + toX) / 2, Y: (fromY + toY) / 2})
			tt.FingerMove(ui.Point{X: toX, Y: toY})
			tt.FingerUp(ui.Point{X: toX, Y: toY})
			tt.Advance(time.Second)
		}
		drag(x, 400, x, 250)
		if a.openSession != "newer" {
			t.Fatal("vertical scroll switched conversations")
		}
		drag(x, 300, x-63, 300)
		if a.openSession != "newer" {
			t.Fatal("swipe below the threshold switched conversations")
		}
		tt.FingerDown(ui.Point{X: x, Y: 300})
		tt.FingerMove(ui.Point{X: x - 140, Y: 300})
		tt.FingerMove(ui.Point{X: x - 40, Y: 300})
		tt.FingerUp(ui.Point{X: x - 40, Y: 300})
		tt.Advance(time.Second)
		if a.openSession != "newer" {
			t.Fatal("swipe that returned below the threshold switched conversations")
		}
		tt.FingerDown(ui.Point{X: x, Y: 300})
		tt.FingerMove(ui.Point{X: x - 80, Y: 300})
		tt.FingerMove(ui.Point{X: x - 140, Y: 300})
		tt.FingerCancel()
		tt.Advance(time.Second)
		if a.openSession != "newer" || a.drafting {
			t.Fatal("system-cancelled swipe switched conversations")
		}
		drag(x, 300, x-140, 300)
		if width == 800 {
			if a.openSession != "newer" {
				t.Fatal("swipe switched the wide layout")
			}
			continue
		}
		if a.openSession != "older" {
			t.Fatalf("left swipe opened %q", a.openSession)
		}
		drag(x, 300, x-140, 300)
		if !a.drafting || a.openSession != "" || a.deviceNavigation().newChat.projectID != "work" {
			t.Fatal("left swipe at the boundary did not open the draft")
		}
		a.composerPosition().draftSignal().Set("unsent new conversation")
		drag(x-140, 300, x, 300)
		if a.drafting || a.openSession != "older" || len(a.link.mirror.state.Sessions) != 2 {
			t.Fatal("right swipe did not return from the draft without creating a conversation")
		}
		drag(x-140, 300, x, 300)
		if a.openSession != "newer" || a.conversationNavigation("newer").draftSignal().Peek() != "unfinished" {
			t.Fatal("right swipe did not restore the prior conversation and draft")
		}
	}
}
