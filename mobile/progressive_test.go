package main

import (
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

// Progressive rendering: a streaming reply shows what has arrived so far on
// each frame, and the row keeps its place while the text grows, so the reader
// can follow the answer instead of waiting for a finished one.
func TestStreamingReplyGrowsInPlace(t *testing.T) {
	a := newApp()
	a.language, a.screen, a.openSession = i18n.English, screenTranscript, "s1"
	a.link.phase = phaseLive
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "s1", Title: "Build"}},
		Messages: map[string][]contracts.Message{"s1": {{
			ID: "reply", TurnID: "turn", Role: "assistant", Streaming: true,
			Blocks: []contracts.Block{{ID: "b", Kind: "text", Text: "The build"}},
		}}},
	}
	tt := build(t, a)
	first, ok := tt.Find("The build")
	if !ok {
		t.Fatalf("the first chunk is not on screen: %v", tt.Texts())
	}
	a.link.mirror.state.Messages["s1"][0].Blocks[0].Text = "The build finished"
	a.hostProjectionChanged()
	tt.Frame()
	if !tt.HasText("The build finished") {
		t.Fatalf("the grown chunk is not on screen: %v", tt.Texts())
	}
	grown, ok := tt.Find("The build finished")
	if !ok || grown.Y < first.Y-0.5 || grown.Y > first.Y+0.5 {
		t.Fatalf("the reply moved while it grew: %v then %v", first, grown)
	}
	if strings.Contains(strings.Join(tt.Texts(), " "), "The build finished\nThe build") {
		t.Fatal("the older chunk was left behind as a second row")
	}
}
