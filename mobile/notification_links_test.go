package main

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestInactiveDeviceOutcomeIsRoutedDespiteVisibleMatchingSession(t *testing.T) {
	a := newApp()
	a.deviceAddress = "https://first.invalid"
	a.openSession, a.screen = "shared", screenTranscript
	a.notifications.delivery = make(chan mygo.NotificationOptions, 1)
	item := runNotice{sessionID: a.openSession, kind: noticeCompleted}
	a.receiveDeviceRunNotices(a.deviceAddress, []runNotice{item})
	other := "https://second.invalid"
	a.receiveDeviceRunNotices(other, []runNotice{item})
	select {
	case got := <-a.notifications.delivery:
		if got.ID != notificationID(other, item) {
			t.Fatalf("notification routed to %q", got.ID)
		}
	default:
		t.Fatal("the active conversation hid a notification from a different device")
	}
}
