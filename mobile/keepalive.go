package main

import (
	"context"
	"errors"
	"time"

	"gcode/internal/mobilekeepalive"
)

type keepalive struct {
	available bool
	status    mobilekeepalive.Status
	known     bool
	running   bool
	pending   bool
	refresh   bool
	problem   error
	shown     mobilekeepalive.Labels
}

func newKeepalive() keepalive {
	return keepalive{available: mobilekeepalive.Supported()}
}

func (a *app) keepaliveWanted() bool {
	return !a.phone.prefs.NoKeepalive && len(a.bindings.Hosts) > 0
}

func (a *app) keepaliveLabels() mobilekeepalive.Labels {
	labels := mobilekeepalive.Labels{
		Title: a.t("GCode"),
		Body:  a.t("Keeping the connection to %d paired devices in the background.", len(a.bindings.Hosts)),
	}
	if len(a.bindings.Hosts) == 1 {
		labels.Body = a.t("Keeping the connection to %s in the background.", bindingLabel(a.bindings.Hosts[0]))
	}
	return labels
}

type keepaliveChange struct {
	start  bool
	labels mobilekeepalive.Labels
}

func (a *app) nextKeepaliveChange() (keepaliveChange, bool) {
	k := &a.keepalive
	if !a.keepaliveWanted() {
		return keepaliveChange{}, k.status.Running
	}
	labels := a.keepaliveLabels()
	return keepaliveChange{start: true, labels: labels}, !k.status.Running || k.shown != labels
}

func (k *keepalive) apply(change keepaliveChange, err error) {
	k.problem = err
	if err == nil {
		k.status.Running = change.start
		k.shown = change.labels
	}
}

func (a *app) finishKeepalive(resync bool) {
	k := &a.keepalive
	refresh, pending := k.refresh, k.pending
	k.running, k.refresh, k.pending = false, false, false
	if refresh {
		a.refreshKeepalive()
	} else if pending || resync {
		a.syncKeepalive()
	}
	a.repaint()
}

func (a *app) syncKeepalive() {
	k := &a.keepalive
	if !k.available {
		return
	}
	if k.running {
		k.pending = true
		return
	}
	change, ok := a.nextKeepaliveChange()
	if !ok {
		return
	}
	k.running = true
	a.deviceWork(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var err error
		if change.start {
			err = mobilekeepalive.Start(ctx, change.labels)
		} else {
			err = mobilekeepalive.Stop(ctx)
		}
		a.update(func() {
			k.apply(change, err)
			a.finishKeepalive(false)
		})
	})
}

func (a *app) setKeepalive(enabled bool) {
	a.phone.prefs.NoKeepalive = !enabled
	a.keepalive.problem = nil
	a.savePhonePreferences()
	a.syncKeepalive()
	a.repaint()
}

func (a *app) refreshKeepalive() {
	k := &a.keepalive
	if !k.available {
		return
	}
	if k.running {
		k.refresh = true
		return
	}
	k.running = true
	a.deviceWork(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		status, err := mobilekeepalive.Read(ctx)
		a.update(func() {
			if err == nil {
				k.status, k.known = status, true
			}
			a.finishKeepalive(true)
		})
	})
}

func (a *app) requestBatteryException() {
	k := &a.keepalive
	if !k.available || k.running {
		return
	}
	k.running = true
	a.deviceWork(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		exempt, err := mobilekeepalive.RequestBatteryOptimizationException(ctx)
		a.update(func() {
			k.problem = err
			if exempt {
				k.status.IgnoringBatteryOptimizations = true
			}
			a.finishKeepalive(false)
		})
	})
}

func (a *app) openNotificationSettings() {
	k := &a.keepalive
	if !k.available {
		return
	}
	a.deviceWork(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := mobilekeepalive.OpenNotificationSettings(ctx)
		if err != nil {
			a.update(func() { k.problem = err; a.repaint() })
		}
	})
}

func (a *app) resumeFromBackground() {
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

func (a *app) batteryOptimizationValue() string {
	if !a.keepalive.known {
		return ""
	}
	if a.keepalive.status.IgnoringBatteryOptimizations {
		return a.t("Unrestricted")
	}
	return a.t("Optimized")
}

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
