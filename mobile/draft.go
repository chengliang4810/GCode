package main

import (
	"context"
	"crypto/rand"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

type newConversationDraft struct {
	position           conversationNavigation
	projectID          string
	swipeReturnSession string
	branch             string
	newWorktree        map[string]bool
	targetPicker       draftTargetPicker
	modelID            string
	reasoningLevel     string
	submitting         bool
	pending            *contracts.SendRequest
}

func (a *app) composerPosition() *conversationNavigation {
	if a.drafting {
		return &a.deviceNavigation().newChat.position
	}
	return a.conversationNavigation(a.openSession)
}

func (a *app) draftPane(k tokens, back bool) {
	c := ui.Current()
	draft := &a.deviceNavigation().newChat
	var swipe int
	// TODO(mygo 1.0): .Background(k.ConversationPage) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(k.ConversationPage)).Children(func() {
		bar := barOptions{Title: a.t("New conversation"), Trailing: func() {
			// TODO(mygo 1.0): feedbackSlot no longer takes a context: give the key to the element it makes with .Key
			feedbackSlot(k, a.notice)
		}}
		if back {
			bar.Leading = func() {
				// TODO(mygo 1.0): barIcon no longer takes a context: give the key to the element it makes with .Key
				barIcon(k, "alt-arrow-left", a.t("Back"), false, a.back)
			}
		}
		phoneBar(k, bar)
		body := ui.ScrollView().Key("draft-body").Style(s.Grow(1), s.Basis(0))
		if !a.wide() && draft.swipeReturnSession != "" && !draft.submitting && !draft.targetPicker.open {
			swipe = conversationSwipe(body)
		}
		body.Children(func() {
			// TODO(mygo 1.0): .Padding(k.PagePadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(s.Width(s.Fill), s.Padding(k.PagePadding), s.Gap(k.GapSmall)).Children(func() {
				a.draftTargetEntry(k, draft)
			})
		})
		a.conversationComposer(k, &draft.position, conversationStatus{})
	})
	a.draftTargetSheet(k, draft)
	if swipe < 0 {
		if _, exists := a.link.session(draft.swipeReturnSession); exists {
			a.open(draft.swipeReturnSession)
			// TODO(mygo 1.0): c.AnimationFrame is gone: an animated value (ui.NewAnimated, ui.Spring) or ui.OnFrame asks for frames while it moves; in a Draw, p.RepaintNext()
			c.AnimationFrame()
		}
	}
}

func (a *app) sendDraft() {
	draft := &a.deviceNavigation().newChat
	position := &draft.position
	text := strings.TrimSpace(position.draftSignal().Peek())
	if draft.submitting || position.pickingAttachments || text == "" && len(position.attachments) == 0 {
		return
	}
	modelID := draftComposerModelID(a.link.composerModels(), draft.modelID, a.phone.prefs.ComposerModels[a.deviceAddress])
	if modelID == "" {
		a.notice = a.t("Select model")
		a.repaint()
		return
	}
	project, _ := a.link.draftProject(draft.projectID)
	if draft.projectID != "" && project.ID == "" {
		a.notice = a.t("Select project")
		a.repaint()
		return
	}
	checkout, available := draft.checkoutPlan(project)
	if !available {
		a.notice = a.t("Selected ref is no longer available. Choose another ref.")
		a.repaint()
		return
	}
	request := contracts.SendRequest{
		RequestID: "mobile:" + rand.Text(), ProjectID: draft.projectID, Checkout: checkout,
		Text: text, ModelID: modelID, ReasoningLevel: draft.reasoningLevel,
		Attachments: append([]contracts.Attachment(nil), position.attachments...),
	}
	if previous := draft.pending; previous != nil && sameDraftSend(*previous, request) {
		request.RequestID = previous.RequestID
	}
	draft.pending = &request
	draft.submitting = true
	a.notice = ""
	a.repaint()
	owner := a.link
	if !owner.connected() {
		// A first message written during a blip starts its conversation as soon
		// as the stream is back; the draft stays in the outbox until then.
		draft.submitting = false
		*position = conversationNavigation{}
		a.enqueueOutgoing(outgoing{address: a.deviceAddress, draft: true, send: request})
		return
	}
	a.deviceWork(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		id, err := owner.sendFirst(ctx, request)
		a.update(func() {
			draft.submitting = false
			current := a.link == owner && a.drafting && a.composerPosition() == position
			if err != nil {
				if current && a.screen == screenTranscript {
					a.notice = a.describe(err)
				}
				if !owner.connected() {
					// The link fell while the request was in flight. Keep the
					// draft until the stream is back instead of asking the
					// person to write it again.
					*position = conversationNavigation{}
					a.enqueueOutgoing(outgoing{address: a.deviceAddress, draft: true, send: request})
				}
				return
			}
			*draft = newConversationDraft{}
			if !current {
				return
			}
			if a.screen == screenTranscript {
				a.open(id)
			} else {
				navigation := a.deviceNavigation()
				navigation.resumeDraft, navigation.resumeSession = false, id
				a.drafting = false
			}
		})
	})
}

func sameDraftSend(a, b contracts.SendRequest) bool {
	if a.Text != b.Text || a.ModelID != b.ModelID || a.ReasoningLevel != b.ReasoningLevel || a.ProjectID != b.ProjectID || len(a.Attachments) != len(b.Attachments) {
		return false
	}
	if (a.Checkout == nil) != (b.Checkout == nil) || a.Checkout != nil && *a.Checkout != *b.Checkout {
		return false
	}
	for i := range a.Attachments {
		if a.Attachments[i].ID != b.Attachments[i].ID {
			return false
		}
	}
	return true
}
