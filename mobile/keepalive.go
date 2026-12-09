package main

import (
	"context"
	"errors"
	"time"

	"gcode/internal/mobilekeepalive"
)

// keepalive is the phone's standing connection to its host: the Android
// foreground service that keeps the process from being frozen in the
// background, so the host's event stream — and with it the run notices — still
// arrives while the person is in another app or the screen is off.
//
// The service shows a notification the person cannot swipe away. That
// notification is what Android charges for running in the background; the
// messages are the notices posted when a task settles (notifications.go).
//
// The handlers are fields so a test can drive the screens without a phone.
type keepalive struct {
	start            func(context.Context, mobilekeepalive.Labels) error
	update           func(context.Context, mobilekeepalive.Labels)
	stop             func(context.Context)
	read             func(context.Context) (mobilekeepalive.Status, error)
	batteryException func(context.Context) (bool, error)
	notificationPage func(context.Context) error

	// status is the last reading the settings screen shows, taken off the UI
	// thread when the settings page opens or after an action.
	status mobilekeepalive.Status
	// known is whether status has been read at least once.
	known bool
	// running is the request in flight; a repeated sync joins it instead of
	// asking the system twice.
	running bool
	// pending records a request that came in while another one ran.
	pending bool
	// problem is the last failure of the service request, phrased by the screen.
	problem error
	// shown is what the standing notification last said, so a change of host
	// rewrites it once instead of on every frame.
	shown mobilekeepalive.Labels
}

func newKeepalive() keepalive {
	if !mobilekeepalive.Supported() {
		return keepalive{}
	}
	return keepalive{
		start:            mobilekeepalive.Start,
		update:           mobilekeepalive.Update,
		stop:             mobilekeepalive.Stop,
		read:             mobilekeepalive.Read,
		batteryException: mobilekeepalive.RequestBatteryOptimizationException,
		notificationPage: mobilekeepalive.OpenNotificationSettings,
	}
}

func (k *keepalive) supported() bool { return k.start != nil }

// Keep the process alive while paired devices are being monitored, even when
// every device is temporarily offline and its listener is reconnecting.
func (a *app) keepaliveWanted() bool {
	return !a.phone.prefs.NoKeepalive && len(a.bindings.Hosts) > 0
}

// keepaliveLabels are the words of the standing notification: what the phone is
// doing and with which computer. They are translated here, as the notification
// is drawn by the system, which never asks the app for a language again.
//
// The name is the one the person gave the computer in Settings, the same one the
// list shows: a relay address's own label is its host id, which is a long hash
// nobody reads in a notification.
func (a *app) keepaliveLabels() mobilekeepalive.Labels {
	labels := mobilekeepalive.Labels{
		Title: a.t("GCode"),
		Body:  a.t("Listening for agent updates from %d paired devices in the background.", len(a.bindings.Hosts)),
	}
	if len(a.bindings.Hosts) == 1 {
		labels.Body = a.t("Listening for agent updates from %s in the background.", bindingLabel(a.bindings.Hosts[0]))
	}
	return labels
}

// syncKeepalive starts or stops the standing connection to match what the app
// wants. It runs on the UI thread; the request itself goes off it.
func (a *app) syncKeepalive() {
	k := &a.keepalive
	if !k.supported() {
		return
	}
	if k.running {
		// One request at a time: this one arrives again when that finishes, so
		// the last state the app asked for is the one that lands.
		k.pending = true
		return
	}
	want := a.keepaliveWanted()
	if want && k.known && k.status.Running && k.shown == a.keepaliveLabels() {
		return
	}
	if !want && (!k.known || !k.status.Running) {
		return
	}
	labels := a.keepaliveLabels()
	k.running = true
	a.deviceWork(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var err error
		if want {
			err = k.start(ctx, labels)
		} else {
			k.stop(ctx)
		}
		a.update(func() {
			pending := k.pending
			k.running, k.pending = false, false
			if err != nil {
				k.problem = err
			} else if want {
				k.problem, k.shown = nil, labels
				k.status.Running, k.known = true, true
			} else {
				k.status.Running = false
			}
			if pending {
				a.syncKeepalive()
			}
			a.repaint()
		})
	})
}

// setKeepalive records what the person chose and applies it.
func (a *app) setKeepalive(enabled bool) {
	a.phone.prefs.NoKeepalive = !enabled
	a.keepalive.problem = nil
	a.savePhonePreferences()
	a.syncKeepalive()
	a.repaint()
}

// refreshKeepalive asks the system what it thinks of the app: whether the
// service runs, whether the app may post notifications, and whether the system
// will leave it alone in the background.
func (a *app) refreshKeepalive() {
	k := &a.keepalive
	if !k.supported() || k.running {
		return
	}
	k.running = true
	a.deviceWork(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		status, err := k.read(ctx)
		a.update(func() {
			pending := k.pending
			k.running, k.pending = false, false
			if err == nil {
				k.status, k.known = status, true
			}
			if pending || err == nil {
				a.syncKeepalive()
			}
			a.repaint()
		})
	})
}

// requestBatteryException asks the system to stop optimizing the app's
// background work. Vendor ROMs end connections the system would keep, so this
// is the one setting the person has to answer themselves.
func (a *app) requestBatteryException() {
	k := &a.keepalive
	if !k.supported() || k.running {
		return
	}
	k.running = true
	a.deviceWork(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		exempt, err := k.batteryException(ctx)
		a.update(func() {
			k.running = false
			if err != nil {
				k.problem = err
			}
			if exempt {
				k.status.IgnoringBatteryOptimizations, k.known = true, true
			}
			a.repaint()
		})
	})
}

// openNotificationSettings takes the person to the system's page, where a
// denied notification permission is granted.
func (a *app) openNotificationSettings() {
	k := &a.keepalive
	if !k.supported() {
		return
	}
	a.deviceWork(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := k.notificationPage(ctx)
		if err != nil {
			a.update(func() { k.problem = err; a.repaint() })
		}
	})
}

// resumeFromBackground is what the phone does when it comes back to the screen:
// Android refuses a foreground service started out of sight, so the standing
// connection is asked for again; what the system thinks is re-read; and the
// subscription is rebuilt, because a frozen process keeps a stream whose bytes
// it could not read.
func (a *app) resumeFromBackground() {
	a.syncKeepalive()
	a.refreshKeepalive()
	if a.busy || a.bindings.Selected == "" {
		return
	}
	if a.link.hasSubscription() {
		a.link.resync()
		return
	}
	a.startSelectedDevice()
}

// wakeNetworkLink is what a phone does when the system says the network changed.
// A Wi-Fi to cellular switch keeps every part of the app state except the
// socket. A link that still holds a client is told to replace or retry its
// subscription now; a link that has already given up is dialed again instead
// of waiting for the person to reopen the app.
func (a *app) wakeNetworkLink() {
	if a.busy || a.bindings.Selected == "" {
		return
	}
	if a.link.hasClient() {
		a.link.resync()
		return
	}
	a.startSelectedDevice()
}

// keepaliveValue is the reading of one settings row, empty until the system
// has answered once.
func (a *app) keepaliveValue(on, off string) string {
	if !a.keepalive.known {
		return ""
	}
	if a.keepalive.status.Running {
		return on
	}
	return off
}

// keepaliveFailure is the sentence a failed request leaves in Settings.
func (a *app) keepaliveFailure() string {
	switch {
	case errors.Is(a.keepalive.problem, mobilekeepalive.ErrBackgroundStart):
		return a.t("Open GCode once to keep it connected in the background.")
	case errors.Is(a.keepalive.problem, mobilekeepalive.ErrNotAllowed):
		return a.t("This device does not allow the app to stay connected in the background.")
	case a.keepalive.problem != nil:
		return a.describe(a.keepalive.problem)
	default:
		return ""
	}
}
