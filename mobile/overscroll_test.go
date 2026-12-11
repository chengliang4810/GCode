package main

import (
	"github.com/egoist/mygo/ui"

	"fmt"
	"testing"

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
	tt.Wheel(ui.Point{X: 210, Y: 400}, 0, 8000, false, 0)
	tt.Frame()
	first, ok := tt.Find("Line 0")
	if !ok || first.Y < 0 {
		t.Fatalf("scrolled past the top: first=%+v ok=%v", first, ok)
	}
	tt.Wheel(ui.Point{X: 210, Y: 400}, 0, 8000, false, 0)
	tt.Frame()
	again, ok := tt.Find("Line 0")
	if !ok || again != first {
		t.Fatalf("a second pull moved the top: %+v then %+v", first, again)
	}
	tt.Wheel(ui.Point{X: 210, Y: 400}, 0, -8000, false, 0)
	tt.Frame()
	last, ok := tt.Find("Line 19")
	if !ok || last.Y+last.H > 800 {
		t.Fatalf("scrolled past the end: last=%+v ok=%v", last, ok)
	}
}
