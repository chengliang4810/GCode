package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

// One hand: the actions a thumb is expected to reach sit in the bottom band
// of the screen. The top bar keeps search, new and the conversation menu,
// which is why the bottom navigation carries the same destinations.
func TestPhoneBottomBandHoldsTheThumbActions(t *testing.T) {
	const height = 800
	const reachTop = 0.35 * height

	home := newApp()
	home.language = i18n.English
	home.link.phase = phaseLive
	home.link.mirror.state = contracts.Snapshot{
		Projects: []contracts.Project{{ID: "roslyn", Name: "Roslyn"}},
		Sessions: []contracts.Session{{ID: "one", Title: "Read a book", ProjectID: "roslyn"}},
	}
	for _, label := range []string{"Conversations", "Files", "My settings"} {
		if !inReach(build(t, home), label, reachTop) {
			t.Errorf("bottom navigation %q is outside the one-handed band", label)
		}
	}

	chat := newApp()
	chat.language, chat.screen, chat.openSession = i18n.English, screenTranscript, "s1"
	chat.link.phase = phaseLive
	chat.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "s1", Title: "Build"}},
		Messages: map[string][]contracts.Message{"s1": {{ID: "m", TurnID: "t", Role: "assistant", Blocks: []contracts.Block{{ID: "b", Kind: "text", Text: "Done."}}}}},
	}
	tt := build(t, chat)
	for _, label := range []string{"Message the host", "Add files"} {
		if !inReach(tt, label, reachTop) {
			t.Errorf("composer action %q is outside the one-handed band", label)
		}
	}
}

func inReach(tt *ui.Tester, label string, top float32) bool {
	info, ok := tt.AccessNamed(label)
	if !ok || info.Bounds.H == 0 {
		return false
	}
	return info.Bounds.Y+info.Bounds.H/2 >= top
}
