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

	"gcode/internal/i18n"
)

func main() {
	a := newApp()
	a.link.onChanged(a.repaint)
	// A link opens a screen without the phone's keyboard: gcode://framegate
	// reaches the frame gate scene, gcode://connect?host=…&code=… fills in the
	// connect screen and connects. Both are how a run reaches a screen on a
	// device no one is tapping.
	mygo.App.OnOpenURL(func(url string) {
		if link, ok := parseConnectLink(url); ok {
			a.handleConnectLink(link)
			return
		}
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
		// The app is written in these two, and saying so is what lets the
		// phone's own language win: MyGo resolves the system's preferences
		// against this list and, told nothing, answers "en" whatever the phone
		// is set to (locale.go appLanguages). A phone bought in Chinese opened
		// in English for that reason alone (after.md §5).
		mygo.App.SetLanguages(i18n.Native(i18n.Chinese), i18n.Native(i18n.English))
		a.language = startupLanguage(mygo.App.ChosenLocale(), phoneLanguage())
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
		a.applyPendingConnect()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// startupLanguage is the language the first frame is drawn in. ChosenLocale is
// empty while the app follows the phone's own language, and Locale is what that
// resolves to; both are BCP-47 tags rather than catalog names, so they go
// through Normalize. Without this a phone whose reader never picked a language
// drew Chinese text with neither Settings choice marked, because "" equals
// neither zh-CN nor en (docs/investigations/mobile-baocode-2026-12-01/after.md).
func startupLanguage(chosen, shown string) string {
	if chosen == "" {
		chosen = shown
	}
	return i18n.Normalize(chosen)
}

// phoneLanguage is the language the phone itself asks for, first choice first.
// Locale() is MyGo's answer of that against the languages the app declares, and
// falls back to English when it has not been told them yet, so the app reads the
// preference itself and leaves the choice to startupLanguage.
func phoneLanguage() string {
	if preferred := mygo.App.PreferredLanguages(); len(preferred) > 0 {
		return preferred[0]
	}
	return mygo.App.Locale()
}
