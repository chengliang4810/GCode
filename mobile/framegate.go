//go:build framegate

package main

import (
	"fmt"
	"log"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/mobilegate"
)

func main() {
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{Title: "GCode frame timing", Width: 420, Height: 860, Content: ui.View(measureFrames)})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func measureFrames() {
	m := newMirror()
	m.state = mobilegate.Conversation(200)
	stats := mobilegate.NewStats("gate")
	text := ui.NewSignal("GCode")
	ui.Text(text.Get)
	started := time.Now()
	ui.OnFrame(func(ui.Frame) bool {
		begin := time.Now()
		_, err := m.apply(contracts.Event{Kind: contracts.EventMessageDelta, SessionID: "gate", MessageID: "gate-1", BlockKind: "text", Text: " x"})
		if err == nil && stats.Count()%30 == 0 {
			replace := m.state.Messages["gate"][0]
			_, err = m.apply(contracts.Event{Kind: contracts.EventMessageChanged, SessionID: "gate", Message: &replace})
		}
		if err != nil {
			log.Printf("frame gate: %v", err)
			text.Set(err.Error())
			return false
		}
		sessionRows(m.state)
		transcriptRows(m.state.Messages["gate"], false)
		stats.Observe(time.Since(begin))
		if time.Since(started) < 15*time.Second {
			text.Set(fmt.Sprintf("Frames %d", stats.Count()))
			return true
		}
		verdict := "fail"
		ok, worst := stats.Verdict()
		if ok {
			verdict = "pass"
		}
		round := func(d time.Duration) time.Duration { return d.Round(time.Microsecond) }
		report := fmt.Sprintf("frame gate: frames=%d p50=%s p99=%s budget=%s verdict=%s", stats.Count(), round(stats.Percentile(0.5)), round(worst), round(mobilegate.WorkBudget), verdict)
		text.Set(report)
		log.Print(report)
		return false
	})
}
