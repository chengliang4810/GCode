package main

import (
	"context"
	"slices"
	"time"

	"gcode/internal/contracts"
)

type outgoing struct {
	draft bool
	send  contracts.SendMessage
}

func (a *app) enqueueOutgoing(device *deviceNavigation, item outgoing) {
	device.outbox = append(device.outbox, item)
	a.repaint()
}

func (a *app) flushOutbox() {
	device := a.deviceNavigation()
	if device.outboxBusy || len(device.outbox) == 0 || !a.link.connected() {
		return
	}
	item := device.outbox[0]
	owner := a.link
	device.outboxBusy = true
	a.deviceWork(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		var sessionID string
		var err error
		if item.draft {
			sessionID, err = owner.sendFirst(ctx, item.send)
		} else {
			err = owner.sendRequest(ctx, item.send)
			sessionID = item.send.SessionID
		}
		a.update(func() {
			device.outboxBusy = false
			if err != nil && !owner.connected() {
				if a.link != owner && device == a.deviceNavigation() {
					a.flushOutbox()
				}
				return
			}
			device.outbox = slices.Delete(device.outbox, 0, 1)
			if err != nil {
				device.restoreOutgoing(item)
			}
			if device != a.deviceNavigation() {
				return
			}
			if err != nil {
				a.notice = a.describe(err)
				a.repaint()
				return
			}
			if item.draft && a.screen == screenTranscript {
				a.open(sessionID)
			} else if item.draft {
				navigation := a.deviceNavigation()
				navigation.resumeDraft, navigation.resumeSession = false, sessionID
				a.drafting = false
			}
			a.repaint()
			a.flushOutbox()
		})
	})
}

func (device *deviceNavigation) restoreOutgoing(item outgoing) {
	var view *conversationNavigation
	if item.draft {
		view = &device.newChat.position
	} else {
		view = device.conversationNavigation(item.send.SessionID)
	}
	text := item.send.Text
	if current := view.draftSignal().Peek(); current != "" {
		if text != "" {
			text += "\n"
		}
		text += current
	}
	view.draftSignal().Set(text)
	view.attachments = append(slices.Clone(item.send.Attachments), view.attachments...)
	view.composerChanged()
}

func (a *app) outboxLabel() string {
	if len(a.deviceNavigation().outbox) == 0 {
		return ""
	}
	return a.t("Waiting to send…")
}
