package main

import (
	"context"
	"time"

	"gcode/internal/contracts"
)

// outgoing is one message the person sent while the link could not carry it.
// It lives in the app, not on the host: it is the same draft the person would
// have sent a moment later, held until the subscription is live again. Nothing
// about it survives the conversation it was written in.
type outgoing struct {
	address string
	// draft marks a first message: the host creates the conversation when it
	// receives it, so the phone opens the new session on the answer.
	draft bool
	send  contracts.SendRequest
}

// enqueueOutgoing holds one message until the link is live. It reports false
// only when there is no device at all to send it to: a link that still owns a
// client is retrying, and that is exactly the gap the outbox exists for.
func (a *app) enqueueOutgoing(item outgoing) bool {
	if a.bindings.Selected == "" && a.deviceAddress == "" && !a.link.hasClient() {
		return false
	}
	if item.address == "" {
		item.address = a.deviceAddress
	}
	a.outbox = append(a.outbox, item)
	a.repaint()
	return true
}

// flushOutbox hands the held messages to the host, one at a time and in order.
// It runs on the UI thread and returns immediately; the send itself is off it.
// A message that fails while the link is live is not the link's problem any
// more, so it is handed back to the composer instead of being retried forever.
func (a *app) flushOutbox() {
	if a.outboxBusy || len(a.outbox) == 0 || !a.link.connected() {
		return
	}
	item := a.outbox[0]
	if item.address != a.deviceAddress {
		a.outbox = a.outbox[1:]
		a.repaint()
		return
	}
	owner := a.link
	a.outboxBusy = true
	go func() {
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
			a.outboxBusy = false
			if a.link != owner {
				return
			}
			if err != nil {
				a.outbox = a.outbox[1:]
				a.restoreOutgoing(item)
				a.notice = a.describe(err)
				a.repaint()
				return
			}
			a.outbox = a.outbox[1:]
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
	}()
}

// restoreOutgoing puts the text back where the person wrote it, so a failure
// that the host will keep refusing does not look like a lost message.
func (a *app) restoreOutgoing(item outgoing) {
	if item.draft {
		draft := &a.deviceNavigation().newChat
		if draft.position.draftSignal().Peek() == "" {
			draft.position.draftSignal().Set(item.send.Text)
			draft.position.attachments = append(draft.position.attachments, item.send.Attachments...)
			draft.position.composerChanged()
		}
		return
	}
	view := a.conversationNavigation(item.send.SessionID)
	if view.draftSignal().Peek() == "" {
		view.draftSignal().Set(item.send.Text)
		view.attachments = append(item.send.Attachments, view.attachments...)
		view.composerChanged()
	}
}

// outboxLabel is the one line the composer shows while messages are waiting.
// It is the same sentence for one and for many, because the count is not what
// the person needs: the message is held, and it will go as soon as the link is
// back.
func (a *app) outboxLabel() string {
	if len(a.outbox) == 0 {
		return ""
	}
	return a.t("Waiting to send…")
}
