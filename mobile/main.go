// Command gcode-mobile is the phone client of a GCode host. It is a remote
// client and nothing else: it draws a projection of the host's state, submits
// commands, and keeps no business state of its own. Conversations, runs, tool
// processes and persistence live on the host (AGENTS.md §3).
package main

import (
	"context"
	"gcode/internal/mobilekeepalive"
	"log"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/mobileqrscan"
)

func main() {
	a := newApp()
	if runtime.GOOS == "android" {
		a.scanPairingCode = mobileqrscan.Scan
	}
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		mygo.Power.OnSuspend(func() {
			// The standing connection is what keeps a suspended process's
			// stream alive; the screen is gone, so a settled task notifies.
			a.notifications.background = true
		})
		mygo.Power.OnResume(func() {
			a.notifications.background = false
			if runtime.GOOS == "android" {
				a.update(a.resumeFromBackground)
			}
		})
		// A phone that moves between Wi-Fi and cellular keeps the same app
		// state but loses every socket underneath it. The system is the only
		// party that knows this happened before a read times out, so a change
		// to online state is a reason to attempt the connection again now.
		mygo.Network.OnChanged(func(status mygo.NetworkStatus) {
			if !status.Online {
				return
			}
			a.update(func() { a.wakeNetworkLink() })
		})
		mygo.App.OnNotificationClick(func(id string) {
			if target, ok := parseNotificationID(id); ok {
				a.update(func() {
					a.notifications.pendingOpen = &target
					if a.win != nil {
						a.openPendingNotification()
					}
				})
			}
		})
	}
	// A link opens a screen without the phone's keyboard: gcode://framegate
	// reaches the frame gate scene, gcode://connect?host=…&code=… fills in the
	// connect screen for review. Both are how a run reaches a screen on a
	// device no one is tapping.
	mygo.App.OnOpenURL(func(url string) {
		if link, ok := contracts.ParseConnectLink(url); ok {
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
		chosen := mygo.App.ChosenLocale()
		if chosen != "" {
			a.phone.locale = i18n.Normalize(chosen)
		}
		a.language = startupLanguage(chosen, phoneLanguage())
		a.loadPhonePreferences()
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:   "GCode",
			Width:   420,
			Height:  860,
			Content: ui.View(a.windowView),
		})
		mygo.SetOrientations(a.phone.prefs.orientations())
		a.bindNotificationLink(a.link)
		if (runtime.GOOS == "android" || runtime.GOOS == "ios") && mygo.NotificationsSupported() {
			a.notifications.start()
			a.win.OnClosed(a.notifications.cancel)
		}
		if a.keepalive.available {
			// A window that closes ends the app: a notification promising a
			// connection that is gone would be a lie person cannot dismiss.
			a.win.OnClosed(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_ = mobilekeepalive.Stop(ctx)
			})
			a.refreshKeepalive()
		}
		a.initPhoneUpdateCheck(runtime.GOOS, runtime.GOARCH)
		mygo.App.OnLocaleChanged(func(locale string) {
			a.update(func() { a.language = i18n.Normalize(locale) })
		})
		if a.pendingGate {
			a.pendingGate = false
			a.screen = screenGate
			a.startGate()
		}
		a.startDevices()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func (a *app) windowView() {
	// MyGo keeps the controls inside the safe area. Its root still paints
	// behind Android's transparent status and navigation bars.
	c := ui.Current()
	// TODO(mygo 1.0): .Background(phonePalette(c.Theme()).page) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	c.Root().Style(s.Background(func() s.Color { return phonePalette(c.Theme()).page }))
	a.view()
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
