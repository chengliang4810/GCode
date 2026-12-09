package main

import (
	"fmt"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

func TestPhoneTranscriptClampsOverscroll(t *testing.T) {
	a := newApp()
	a.language, a.screen, a.openSession = i18n.English, screenTranscript, "s1"
	a.link.phase = phaseLive
	var messages []contracts.Message
	for i := 0; i < 20; i++ {
		messages = append(messages, contracts.Message{
			ID: fmt.Sprint("m", i), TurnID: "t", Role: "assistant",
			Blocks: []contracts.Block{{ID: fmt.Sprint("b", i), Kind: "text", Text: fmt.Sprint("Line ", i)}},
		})
	}
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "s1", Title: "Build"}},
		Messages: map[string][]contracts.Message{"s1": messages},
	}
	tt := build(t, a)
	tt.Wheel(210, 400, 0, 8000)
	tt.Frame()
	first, ok := tt.Find("Line 0")
	if !ok || first.Y < 0 {
		t.Fatalf("scrolled past the top: first=%+v ok=%v", first, ok)
	}
	tt.Wheel(210, 400, 0, 8000)
	tt.Frame()
	again, ok := tt.Find("Line 0")
	if !ok || again != first {
		t.Fatalf("a second pull moved the top: %+v then %+v", first, again)
	}
	tt.Wheel(210, 400, 0, -8000)
	tt.Frame()
	last, ok := tt.Find("Line 19")
	if !ok || last.Y+last.H > 800 {
		t.Fatalf("scrolled past the end: last=%+v ok=%v", last, ok)
	}
}

// Momentum is not implemented: a list stops where the finger left it. This
// test records that as the current, measured behaviour rather than a promise.
func TestPhoneListStopsWhereTheFingerLeavesIt(t *testing.T) {
	a := newApp()
	a.language, a.screen, a.openSession = i18n.English, screenTranscript, "s1"
	a.link.phase = phaseLive
	var messages []contracts.Message
	for i := 0; i < 30; i++ {
		messages = append(messages, contracts.Message{
			ID: fmt.Sprint("m", i), TurnID: "t", Role: "assistant",
			Blocks: []contracts.Block{{ID: fmt.Sprint("b", i), Kind: "text", Text: fmt.Sprint("Line ", i)}},
		})
	}
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "s1", Title: "Build"}},
		Messages: map[string][]contracts.Message{"s1": messages},
	}
	tt := build(t, a)
	tt.Press(210, 700)
	for _, y := range []float32{660, 600, 540, 480} {
		tt.Move(210, y)
	}
	tt.Release(210, 480)
	tt.Frame()
	settled, ok := tt.Find("Line 5")
	if !ok {
		t.Fatalf("Line 5 not on screen after the drag: %v", tt.Texts())
	}
	for i := 0; i < 6; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
		next, ok := tt.Find("Line 5")
		if !ok || next != settled {
			t.Fatalf("frame %d moved after release: %v then %v — momentum would move it", i, settled, next)
		}
	}
}
