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
		a.link.mirror.state.Sessions = []contracts.Session{
			{ID: "older", UpdatedAt: time.Unix(1, 0)},
			{ID: "newer", UpdatedAt: time.Unix(2, 0)},
		}
		a.conversationNavigation("newer").draft = "unfinished"
		tt := ui.NewTester(a.view, width, 800)
		x := float32(width - 60)
		drag := func(fromX, fromY, toX, toY float32) {
			tt.FingerDown(fromX, fromY)
			tt.FingerMove((fromX+toX)/2, (fromY+toY)/2)
			tt.FingerMove(toX, toY)
			tt.FingerUp(toX, toY)
			tt.Advance(time.Second)
		}
		drag(x, 400, x, 250)
		if a.openSession != "newer" {
			t.Fatal("vertical scroll switched conversations")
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
		if a.openSession != "older" {
			t.Fatal("swipe wrapped past the last conversation")
		}
		drag(x-140, 300, x, 300)
		if a.openSession != "newer" || a.conversationNavigation("newer").draft != "unfinished" {
			t.Fatal("right swipe did not restore the prior conversation and draft")
		}
	}
}
