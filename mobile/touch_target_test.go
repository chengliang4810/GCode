package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

// Every control a thumb aims at is at least 44 DIP in both directions: below
// that, Fitts's law costs the misses the same screen would otherwise save.
func TestPhoneTouchTargetsReachAThumb(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.link.phase = phaseLive
	a.link.mirror.state = contracts.Snapshot{
		Projects: []contracts.Project{{ID: "roslyn", Name: "Roslyn"}},
		Sessions: []contracts.Session{{ID: "one", Title: "Read a book", ProjectID: "roslyn"}},
	}
	tt := build(t, a)
	for _, info := range tt.AccessAll() {
		if !tapped(info) {
			continue
		}
		if info.Bounds.W < 44 || info.Bounds.H < 44 {
			t.Errorf("role %v %q is %.1fx%.1f DIP, under the 44 DIP tap target", info.Role, info.Name, info.Bounds.W, info.Bounds.H)
		}
	}
}

// The same 44 DIP floor holds on the settings screen, where rows put a switch
// or a chevron next to text the thumb reads on the way there.
func TestPhoneSettingsTouchTargetsReachAThumb(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.link.phase = phaseLive
	a.screen = screenSettings
	tt := build(t, a)
	for _, info := range tt.AccessAll() {
		if !tapped(info) {
			continue
		}
		if info.Bounds.W < 44 || info.Bounds.H < 44 {
			t.Errorf("role %v %q is %.1fx%.1f DIP, under the 44 DIP tap target", info.Role, info.Name, info.Bounds.W, info.Bounds.H)
		}
	}
}

// And on a conversation, where the copy and retry actions sit beside the text
// a thumb scrolls past.
func TestPhoneConversationTouchTargetsReachAThumb(t *testing.T) {
	a := newApp()
	a.language, a.screen, a.openSession = i18n.English, screenTranscript, "s1"
	a.link.phase = phaseLive
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "s1", Title: "Build"}},
		Messages: map[string][]contracts.Message{"s1": {{
			ID: "reply", TurnID: "turn", Role: "assistant",
			Blocks: []contracts.Block{{ID: "b", Kind: "text", Text: "Done."}},
		}}},
	}
	tt := build(t, a)
	for _, info := range tt.AccessAll() {
		if !tapped(info) {
			continue
		}
		if info.Bounds.W < 44 || info.Bounds.H < 44 {
			t.Errorf("role %v %q is %.1fx%.1f DIP, under the 44 DIP tap target", info.Role, info.Name, info.Bounds.W, info.Bounds.H)
		}
	}
}

// tapped reports whether the node is something a finger presses. Groups and
// message bodies are focusable for reading and keyboard scrolling, not targets.
func tapped(info ui.AccessInfo) bool {
	if info.Offscreen || !info.Focusable || info.Disabled {
		return false
	}
	switch info.Role {
	case ui.RoleButton, ui.RoleLink, ui.RoleCheckBox, ui.RoleRadio, ui.RoleSwitch,
		ui.RoleTextField, ui.RoleSlider, ui.RoleTab, ui.RoleComboBox, ui.RoleMenuItem:
		return true
	}
	return false
}
