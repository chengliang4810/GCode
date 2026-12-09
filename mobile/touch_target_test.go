package main

import (
	"testing"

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
		if info.Offscreen || !info.Focusable || info.Disabled {
			continue
		}
		if info.Bounds.W < 44 || info.Bounds.H < 44 {
			t.Errorf("role %v %q is %.1fx%.1f DIP, under the 44 DIP tap target", info.Role, info.Name, info.Bounds.W, info.Bounds.H)
		}
	}
}
