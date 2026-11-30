// Command gcode-mobile is the phone client of a GCode host. It is a remote
// client and nothing else: it draws a projection of the host's state, submits
// commands, and keeps no business state of its own. Conversations, runs, tool
// processes and persistence live on the host (AGENTS.md §3).
package main

import (
	"log"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func main() {
	a := newApp()
	a.link.onChanged(a.repaint)
	// gcode://framegate opens the frame gate directly, which is how
	// scripts/mobile-frame-gate reaches the scene without tapping the screen.
	mygo.App.OnOpenURL(func(url string) {
		if !strings.HasPrefix(url, "gcode://framegate") {
			return
		}
		if a.win == nil {
			// A cold start delivers the link before the window exists; the ready
			// callback below opens the scene instead of dropping the request.
			a.pendingGate = true
			return
		}
		a.win.Update(func() {
			a.screen = screenGate
			a.startGate()
		})
	})
	mygo.App.WhenReady(func() {
		a.language = mygo.App.ChosenLocale()
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:   "GCode",
			Width:   420,
			Height:  860,
			Content: ui.View(a.view),
		})
		if a.pendingGate {
			a.pendingGate = false
			a.screen = screenGate
			a.startGate()
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
