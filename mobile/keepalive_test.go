package main

import (
	"gcode/internal/i18n"
	"gcode/internal/mobilekeepalive"
	"testing"
)

func liveHost(a *app) {
	a.bindings = bindings{Selected: "relay://wpocworx", Hosts: []credentials{{Host: "relay://wpocworx", Token: "t", Name: "wpocworx"}}}
	a.link.phase = phaseLive
	a.link.host = "relay://wpocworx"
}

func TestAConnectedPhoneKeepsItsHostInTheBackground(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	liveHost(a)
	change, ok := a.nextKeepaliveChange()
	if !ok || !change.start || change.labels.Title != "GCode" || change.labels.Body != "Keeping the connection to wpocworx in the background." {
		t.Fatalf("first request = %+v", change)
	}
	a.keepalive.apply(change, nil)
	if _, ok := a.nextKeepaliveChange(); ok {
		t.Fatal("unchanged service would restart")
	}
	a.link.phase = phaseIdle
	a.link.host = ""
	a.bindings.Selected = ""
	a.bindings.Hosts = append(a.bindings.Hosts, credentials{Host: "https://other.invalid"})
	change, ok = a.nextKeepaliveChange()
	if !ok || !change.start || change.labels.Body != "Keeping the connection to 2 paired devices in the background." {
		t.Fatalf("lost offline pairings: %+v", change)
	}
	a.keepalive.apply(change, nil)
	a.bindings.Hosts = nil
	change, ok = a.nextKeepaliveChange()
	if !ok || change.start {
		t.Fatal("removing last pairing left service running")
	}
	a.keepalive.apply(change, nil)
	if _, ok := a.nextKeepaliveChange(); ok {
		t.Fatal("asked for a second stop")
	}
}

func TestTurningTheStandingConnectionOffDuringSystemRequest(t *testing.T) {
	a := newApp()
	liveHost(a)
	change, _ := a.nextKeepaliveChange()
	k := &a.keepalive
	k.apply(change, nil)
	k.available, k.running = true, true
	a.setKeepalive(false)
	if !a.phone.prefs.NoKeepalive || !k.pending {
		t.Fatal("preference lost during system request")
	}
	change, ok := a.nextKeepaliveChange()
	if !ok || change.start {
		t.Fatal("a running service would remain active")
	}
	k.apply(change, mobilekeepalive.ErrNotAllowed)
	if _, ok := a.nextKeepaliveChange(); !ok {
		t.Fatal("failed stop was recorded as successful")
	}
	a.setKeepalive(true)
	if _, ok := a.nextKeepaliveChange(); ok {
		t.Fatal("the pending request ignored the last choice")
	}
	a.finishKeepalive(false)
	if k.running || k.pending || !k.status.Running {
		t.Fatalf("request state = %+v", k)
	}
}

func TestTheRefusalToStartInTheBackgroundHasItsOwnSentence(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	liveHost(a)
	change, _ := a.nextKeepaliveChange()
	a.keepalive.apply(change, mobilekeepalive.ErrBackgroundStart)
	if got := a.keepaliveFailure(); got != "Open GCode once to keep it connected in the background." {
		t.Fatalf("failure=%q", got)
	}
	if retry, ok := a.nextKeepaliveChange(); !ok || retry != change {
		t.Fatal("background refusal prevented retry")
	}
	a.keepalive.apply(change, nil)
	if a.keepaliveFailure() != "" {
		t.Fatal("successful retry kept the old error")
	}
}

func TestComingBackToTheScreenWithoutAPairedHost(t *testing.T) {
	a := newApp()
	a.resumeFromBackground()
	if _, ok := a.nextKeepaliveChange(); ok || a.link.phase != phaseIdle {
		t.Fatalf("unpaired resume changed connection state %v", a.link.phase)
	}
}

func TestTheSettingsCardAppearsOnlyWhereTheServiceExists(t *testing.T) {
	for _, tc := range []struct {
		name   string
		native bool
	}{
		{"android", true},
		{"no service", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newApp()
			a.language = i18n.English
			a.keepalive.available = tc.native
			a.screen = screenSettings
			tt := build(t, a)
			_, found := tt.AccessNamed(a.t("Stay connected in the background"))
			if found != tc.native {
				t.Fatalf("the standing connection row is there=%v, want %v", found, tc.native)
			}
		})
	}
}

func TestTheSettingsCardOffersNotificationsWhenTheyAreOff(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.keepalive = keepalive{available: true, known: true}
	a.screen = screenSettings
	tt := build(t, a)
	if _, found := tt.AccessNamed(a.t("Notifications are off") + ", " + a.t("Allow")); !found {
		t.Fatal("the settings card does not offer to turn notifications on")
	}
	if a.batteryOptimizationValue() != a.t("Optimized") {
		t.Fatal("the device did not grant an exemption")
	}
}

func TestTheStandingNotificationIsTranslated(t *testing.T) {
	a := newApp()
	a.language = i18n.Chinese
	liveHost(a)
	if labels := a.keepaliveLabels(); labels.Body != "正在后台保持与 wpocworx 的连接。" {
		t.Fatalf("notification in Chinese: %q", labels.Body)
	}
}

func TestBatteryOptimizationIsIndependentOfServiceState(t *testing.T) {
	for _, running := range []bool{true, false} {
		a := newApp()
		a.language = i18n.English
		a.keepalive.available = true
		a.screen = screenSettings
		a.keepalive.known = true
		a.keepalive.status = mobilekeepalive.Status{Running: running, IgnoringBatteryOptimizations: !running, Notifications: true}
		want := "Unrestricted"
		if running {
			want = "Optimized"
		}
		if _, found := build(t, a).AccessNamed("Battery optimization, " + want); !found {
			t.Errorf("running=%t: missing battery status %q, actual %q", running, want, a.batteryOptimizationValue())
		}
	}
}
