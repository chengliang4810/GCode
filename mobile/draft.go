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
	planMode           bool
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
	draft := &a.deviceNavigation().newChat
	// TODO(mygo 1.0): .Background(k.ConversationPage) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(k.ConversationPage)).Children(func() {
		bar := barOptions{Title: a.t("New conversation"), Trailing: func() {
			// TODO(mygo 1.0): feedbackSlot no longer takes a context: give the key to the element it makes with .Key
			ui.DynamicOn(a.feedbackUpdates().Get, func(notice string) { feedbackSlot(k, notice) })
		}}
		if back {
			bar.Leading = func() {
				// TODO(mygo 1.0): barIcon no longer takes a context: give the key to the element it makes with .Key
				barIcon(k, "alt-arrow-left", a.t("Back"), false, a.back)
			}
		}
		phoneBar(k, bar)
		body := ui.ScrollView().Key("draft-body").Style(s.Grow(1), s.Basis(0))
		if !a.wide() && draft.swipeReturnSession != "" && !draft.submitting && !sheetOpen(draft.targetPicker.open) {
			conversationSwipe(body, func(direction int) {
				if direction < 0 {
					if _, exists := a.link.session(draft.swipeReturnSession); exists {
						a.open(draft.swipeReturnSession)
					}
				}
			})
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
}

func (a *app) sendDraft() {
	device := a.deviceNavigation()
	draft := &device.newChat
	position := &draft.position
	text := strings.TrimSpace(position.draftSignal().Peek())
	if draft.submitting || position.pickingAttachments || text == "" && len(position.attachments) == 0 {
		return
	}
	project, _ := a.link.draftProject(draft.projectID)
	if draft.projectID != "" && project.ID == "" {
		a.notice = a.t("Select project")
		a.repaint()
		return
	}
	if project.ModelChoices != nil && project.ModelChoices.Error != "" {
		a.notice = project.ModelChoices.Error
		a.repaint()
		return
	}
	modelID := draftComposerModelID(a.composerModels(), draft.modelID, a.phone.prefs.ComposerModels[a.deviceAddress])
	if modelID == "" {
		a.notice = a.t("Select model")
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
		PlanMode: draft.planMode, Text: text, ModelID: modelID, ReasoningLevel: draft.reasoningLevel,
		Attachments: append([]contracts.Attachment(nil), position.attachments...),
	}
	if previous := draft.pending; previous != nil && sameDraftSend(*previous, request) {
		request.RequestID = previous.RequestID
	}
	draft.pending = &request
	draft.submitting = true
	position.composerChanged()
	a.notice = ""
	a.repaint()
	owner := a.link
	if !owner.connected() {
		// A first message written during a blip starts its conversation as soon
		// as the stream is back; the draft stays in the outbox until then.
		draft.submitting = false
		position.clearComposer()
		a.enqueueOutgoing(device, outgoing{draft: true, send: request})
		return
	}
	a.deviceWork(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		id, err := owner.sendFirst(ctx, request)
		a.update(func() {
			draft.submitting = false
			defer position.composerChanged()
			current := a.link == owner && a.drafting && a.composerPosition() == position
			if err != nil {
				if current && a.screen == screenTranscript {
					a.notice = a.describe(err)
				}
				if !owner.connected() {
					// The link fell while the request was in flight. Keep the
					// draft until the stream is back instead of asking the
					// person to write it again.
					position.clearComposer()
					a.enqueueOutgoing(device, outgoing{draft: true, send: request})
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
	if a.PlanMode != b.PlanMode || a.Text != b.Text || a.ModelID != b.ModelID || a.ReasoningLevel != b.ReasoningLevel || a.ProjectID != b.ProjectID || len(a.Attachments) != len(b.Attachments) {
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
