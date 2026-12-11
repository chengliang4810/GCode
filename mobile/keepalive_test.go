package main

import (
	"context"
	"errors"
	"sync"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/mobilekeepalive"
)

// fakeKeepalive is the phone's standing connection with the system's half
// replaced: it records what the app asked for and answers what a device would.
type fakeKeepalive struct {
	mu      sync.Mutex
	status  mobilekeepalive.Status
	labels  []mobilekeepalive.Labels
	stopped int
	err     error
}

func (f *fakeKeepalive) start(_ context.Context, labels mobilekeepalive.Labels) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.labels = append(f.labels, labels)
	f.status.Running = true
	return nil
}

func (f *fakeKeepalive) update(_ context.Context, labels mobilekeepalive.Labels) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.labels = append(f.labels, labels)
}

func (f *fakeKeepalive) stop(context.Context) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped++
	f.status.Running = false
}

func (f *fakeKeepalive) read(context.Context) (mobilekeepalive.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status, nil
}

func (f *fakeKeepalive) battery(context.Context) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status.IgnoringBatteryOptimizations = true
	return true, nil
}

func (f *fakeKeepalive) notificationPage(context.Context) error { return nil }

func (f *fakeKeepalive) last() mobilekeepalive.Labels {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.labels) == 0 {
		return mobilekeepalive.Labels{}
	}
	return f.labels[len(f.labels)-1]
}

// withKeepalive replaces the app's system handlers with a fake, and returns it
// so a test can read what the app asked the system for.
func withKeepalive(a *app) *fakeKeepalive {
	f := &fakeKeepalive{}
	a.keepalive = keepalive{
		start: f.start, update: f.update, stop: f.stop, read: f.read,
		batteryException: f.battery, notificationPage: f.notificationPage,
	}
	return f
}

// liveHost is the state a connected phone holds: a selected host and a live
// subscription, which is what the standing connection exists to keep.
func liveHost(a *app) {
	a.bindings = bindings{Selected: "relay://wpocworx", Hosts: []credentials{{Host: "relay://wpocworx", Token: "t", Name: "wpocworx"}}}
	a.link.phase = phaseLive
	a.link.host = "relay://wpocworx"
}

// 一个已连接的手机会要求后台前台服务，通知文案点名它连的是哪台电脑；断开后
// 服务停掉。这正是安卓要求的那条常驻通知，也是"任务结束后手机能收到"的前提。
func TestAConnectedPhoneKeepsItsHostInTheBackground(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	f := withKeepalive(a)
	liveHost(a)
	if !a.keepaliveWanted() {
		t.Fatal("a connected phone with the setting on does not ask for the standing connection")
	}
	a.syncKeepalive()
	if labels := f.last(); labels.Title != "GCode" {
		t.Fatalf("the standing notification says %+v", labels)
	}
	if want := "Listening for agent updates from wpocworx in the background."; f.last().Body != want {
		t.Errorf("the notification says %q, want %q", f.last().Body, want)
	}

	a.link.phase = phaseIdle
	a.link.host = ""
	a.bindings.Selected = ""
	a.bindings.Hosts = append(a.bindings.Hosts, credentials{Host: "https://other.invalid"})
	a.syncKeepalive()
	if f.stopped != 0 || f.last().Body != "Listening for agent updates from 2 paired devices in the background." {
		t.Fatalf("service did not cover both offline pairings: %q", f.last().Body)
	}
	a.bindings.Hosts = nil
	a.syncKeepalive()
	if f.stopped != 1 {
		t.Fatalf("a phone off its host stopped the service %d times, want once", f.stopped)
	}
}

// 关掉开关就停掉服务：留在后台是用户的选择，不是应用偷偷留下的东西。
func TestTurningTheStandingConnectionOffStopsTheService(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	f := withKeepalive(a)
	liveHost(a)
	a.syncKeepalive()
	if f.stopped != 0 {
		t.Fatalf("the service stopped before the person asked: %d", f.stopped)
	}
	a.setKeepalive(false)
	if f.stopped != 1 || !a.phone.prefs.NoKeepalive {
		t.Fatalf("stopped=%d noKeepalive=%v, want the service stopped and the choice saved",
			f.stopped, a.phone.prefs.NoKeepalive)
	}
	if a.keepaliveWanted() {
		t.Fatal("the app still wants a standing connection after the person turned it off")
	}
}

// 安卓 12+ 拒绝在后台启动前台服务：这条失败要有自己的句子，而不是把系统的话
// 原样丢给用户。
func TestTheRefusalToStartInTheBackgroundHasItsOwnSentence(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	f := withKeepalive(a)
	f.err = mobilekeepalive.ErrBackgroundStart
	liveHost(a)
	a.syncKeepalive()
	if got, want := a.keepaliveFailure(), "Open GCode once to keep it connected in the background."; got != want {
		t.Fatalf("failure=%q, want %q", got, want)
	}
	if !errors.Is(a.keepalive.problem, mobilekeepalive.ErrBackgroundStart) {
		t.Fatalf("problem=%v", a.keepalive.problem)
	}
}

// 回到前台时，没有连接的手机会重连：进程被冻结期间宿主流里发来的帧读不到，
// 重连后的首帧快照才是补齐的手段（docs/mobile-client.md §2）。
func TestComingBackToTheScreenReconnectsAPhoneWithoutAHost(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	f := withKeepalive(a)
	if !a.keepalive.supported() {
		t.Fatal("the fake handlers are not installed")
	}
	a.resumeFromBackground()
	if f.stopped != 0 {
		t.Fatalf("a phone with no host reported a stop: %d", f.stopped)
	}
	if a.link.phase != phaseConnecting && a.link.phase != phaseIdle {
		t.Fatalf("the link phase after coming back is %v", a.link.phase)
	}
}

// 设置页的那一段只在真的有安卓插件时才出现：没有插件的构建不该冒出一条点了
// 没反应的开关。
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
			if tc.native {
				withKeepalive(a)
			}
			a.screen = screenSettings
			tt := build(t, a)
			_, found := tt.AccessNamed(a.t("Stay connected in the background"))
			if found != tc.native {
				t.Fatalf("the standing connection row is there=%v, want %v", found, tc.native)
			}
		})
	}
}

// 通知被关掉时设置页给出路：常驻通知和完成通知一样需要通知权限，没有它前台
// 服务根本起不来。
func TestTheSettingsCardOffersNotificationsWhenTheyAreOff(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	f := withKeepalive(a)
	f.status = mobilekeepalive.Status{Notifications: false}
	a.keepalive.status, a.keepalive.known = f.status, true
	a.screen = screenSettings
	tt := build(t, a)
	if _, found := tt.AccessNamed(a.t("Notifications are off") + ", " + a.t("Allow")); !found {
		t.Fatal("the settings card does not offer to turn notifications on")
	}
	if a.keepaliveValue(a.t("Unrestricted"), a.t("Optimized")) != a.t("Optimized") {
		t.Fatal("a service that is not running must read as optimized in the row")
	}
}

// 常驻通知的文案两种语言都译好，系统才不会在中文语言下留下英文。
func TestTheStandingNotificationIsTranslated(t *testing.T) {
	a := newApp()
	a.language = i18n.Chinese
	liveHost(a)
	if labels := a.keepaliveLabels(); labels.Body != "正在后台监听 wpocworx 的智能体动态。" {
		t.Fatalf("notification in Chinese: %q", labels.Body)
	}
}

var _ = contracts.Snapshot{}
