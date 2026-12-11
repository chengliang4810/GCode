//go:build !race

package main

import (
	"github.com/egoist/mygo/ui"

	"sort"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

// Perceived latency starts with the frame the app builds after a touch. This
// keeps that work inside one 60 Hz frame so the wait the hand feels is the
// display's, not the app's.
func TestPhoneFrameWorkFitsOneFrame(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.link.phase = phaseLive
	a.link.mirror.state = contracts.Snapshot{
		Projects: []contracts.Project{{ID: "roslyn", Name: "Roslyn"}},
		Sessions: []contracts.Session{{ID: "one", Title: "Read a book", ProjectID: "roslyn"}},
	}
	var sessions []contracts.Session
	for i := 0; i < 20; i++ {
		sessions = append(sessions, contracts.Session{ID: string(rune('a' + i)), Title: "Conversation", ProjectID: "roslyn"})
	}
	a.link.mirror.state.Sessions = sessions
	tt := build(t, a)
	var samples []time.Duration
	for i := 0; i < 40; i++ {
		start := time.Now()
		tt.Wheel(ui.Point{X: 210, Y: 400}, 0, -120, false, 0)
		tt.Frame()
		samples = append(samples, time.Since(start))
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	p50 := samples[len(samples)/2]
	p99 := samples[(len(samples)*99)/100]
	t.Logf("frame work after a scroll: p50=%s p99=%s", p50, p99)
	if p99 > 16*time.Millisecond {
		t.Fatalf("frame work p99 %s is over one 60 Hz frame", p99)
	}
}
