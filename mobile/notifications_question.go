package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

func (l *link) pendingQuestion(sessionID string) (question *contracts.Question, loading bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, session := range l.mirror.state.Sessions {
		if session.ID != sessionID || session.Status != contracts.AwaitingInput {
			continue
		}
		if l.client != nil && l.historyReceived != sessionID {
			return nil, true
		}
		messages := l.mirror.state.Messages[sessionID]
		for i := len(messages) - 1; i >= 0; i-- {
			for j := len(messages[i].Blocks) - 1; j >= 0; j-- {
				if q := messages[i].Blocks[j].Question; q != nil && !q.Resolved && len(q.Pages) > 0 {
					return q, false
				}
			}
		}
	}
	return nil, false
}

type mobileQuestionForm struct {
	open                 *ui.Signal[bool]
	revision             *ui.Signal[uint64]
	sending, accepted    bool
	sessionID, requestID string
	page                 int
	picks                [][]bool
	text                 []string
	failure              string
}

func (form *mobileQuestionForm) visibility() *ui.Signal[bool] {
	if form.open == nil {
		form.open = ui.NewSignal(false)
		form.revision = ui.NewSignal(uint64(0))
	}
	return form.open
}

func (form *mobileQuestionForm) refresh() {
	if form.revision != nil {
		form.revision.Update(func(n uint64) uint64 { return n + 1 })
	}
}

func (form *mobileQuestionForm) reset(sessionID string) {
	open := form.visibility()
	open.Set(false)
	*form = mobileQuestionForm{open: open, revision: form.revision, sessionID: sessionID}
}

func (form *mobileQuestionForm) use(q *contracts.Question) {
	if form.requestID == q.ID {
		return
	}
	*form = mobileQuestionForm{
		open: form.open, revision: form.revision, sessionID: form.sessionID, requestID: q.ID,
		picks: make([][]bool, len(q.Pages)), text: make([]string, len(q.Pages)),
	}
	for i, page := range q.Pages {
		form.picks[i] = make([]bool, len(page.Options))
	}
}

func (form *mobileQuestionForm) answer(q *contracts.Question, index int) contracts.QuestionAnswer {
	answer := contracts.QuestionAnswer{Text: strings.TrimSpace(form.text[index])}
	if answer.Text == "" {
		for i, option := range q.Pages[index].Options {
			if form.picks[index][i] {
				answer.Options = append(answer.Options, option.Label)
			}
		}
	}
	return answer
}

func (a *app) openNotificationQuestion(sessionID string) {
	form := &a.notifications.question
	if form.sessionID != sessionID {
		form.reset(sessionID)
	}
	form.visibility().Set(true)
}

// pendingQuestionEntry remains reachable even when the question predates the
// connection or the reader already dismissed the banner.
func (a *app) pendingQuestionEntry(k tokens) bool {
	id := a.openSession
	if id == "" || a.screen != screenTranscript {
		return false
	}
	question, loading := a.link.pendingQuestion(id)
	if question == nil && !loading {
		return false
	}
	form := &a.notifications.question
	disabled := question != nil && form.requestID == question.ID && form.accepted
	// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
	cardRow(k, cardRowOptions{
		Label: a.t("Answer question"), Chevron: true, Disabled: disabled,
		OnClick: func() {
			a.notifications.remove(id)
			a.openNotificationQuestion(id)
		},
	})
	return true
}

func (a *app) notificationBanner(k tokens) {
	items := a.notifications.items
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for i := len(items) - 1; i >= 0; i-- {
		item := items[i]
		session, ok := a.link.session(item.sessionID)
		if !ok || item.kind == noticeQuestion && session.Status != contracts.AwaitingInput {
			continue
		}
		ui.Row().Key("run-notice-"+item.sessionID).Style(s.Width(s.Fill), s.NoShrink(true), s.Align(s.Center)).Children(func() {
			// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
			cardRow(k, cardRowOptions{
				Label: a.t(item.label()), Subtitle: item.title, Chevron: true,
				OnClick: func() { a.openRunNotice(item) },
			}).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			// TODO(mygo 1.0): barIcon no longer takes a context: give the key to the element it makes with .Key
			barIcon(k, "close", a.t("Dismiss"), false, func() {
				a.notifications.remove(item.sessionID)
			})
		})
		return
	}
}

func (a *app) notificationQuestionSheet(k tokens) {
	form := &a.notifications.question
	open := form.visibility()
	type pending struct {
		question *contracts.Question
		loading  bool
	}
	phoneBottomSheet(k, open, a.t("Question"), func() {
		title := a.t("Question")
		phoneBar(k, barOptions{Title: title, Trailing: func() {
			barIcon(k, "close", a.t("Close"), false, func() { open.Set(false) })
		}})
		ui.DynamicOn(func() pending {
			a.hostRevision.Get()
			q, loading := a.link.pendingQuestion(form.sessionID)
			return pending{q, loading}
		}, func(state pending) {
			if q := state.question; q != nil {
				form.use(q)
				ui.DynamicOn(form.revision.Get, func(uint64) { a.questionPage(k, form, q) })
				return
			}
			label := "This question is no longer waiting for an answer."
			if state.loading {
				label = "Loading conversation…"
			}
			cardNote(k, a.t(label), k.Muted)
		})
	})
}

func (a *app) questionPage(k tokens, form *mobileQuestionForm, q *contracts.Question) {
	index := form.page
	page := q.Pages[index]
	locked := form.sending || form.accepted
	ui.ScrollView().Key(fmt.Sprintf("question-body-%s-%d", q.ID, index)).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		// TODO(mygo 1.0): .Padding(k.PagePadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Width(s.Fill), s.Padding(k.PagePadding)).Children(func() {
			if len(q.Pages) > 1 {
				cardNote(k, a.t("Question %d of %d", index+1, len(q.Pages)), k.Muted)
			}
			if page.Header != "" && page.Header != page.Question {
				cardNote(k, page.Header, k.Muted)
			}
			cardNote(k, page.Question, k.Text)
			for i, option := range page.Options {
				chosen := form.picks[index][i] && strings.TrimSpace(form.text[index]) == ""
				// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
				choice := cardRow(k, cardRowOptions{
					Label: option.Label, Radio: !page.MultiSelect,
					Chosen: chosen, Disabled: locked,
					OnClick: func() {
						form.text[index] = ""
						form.failure = ""
						if !page.MultiSelect {
							clear(form.picks[index])
						}
						form.picks[index][i] = !form.picks[index][i]
						form.refresh()
					},
				})
				if page.MultiSelect {
					choice.Role(ui.RoleCheckBox).Checked(chosen)
				}
				if option.Description != "" {
					cardNote(k, option.Description, k.Muted)
				}
			}
			if !locked {
				// TODO(mygo 1.0): cardField no longer takes a context: give the key to the element it makes with .Key
				cardField(k, a.t("Your answer"), "", &form.text[index], a.t("Type your own answer…"))
			}
			if form.failure != "" {
				cardNote(k, form.failure, k.Muted)
			}
		})
	})
	// TODO(mygo 1.0): .Padding(k.PagePadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(k.PagePadding), s.Gap(k.GapSmall)).Children(func() {
		if index > 0 {
			// TODO(mygo 1.0): actionButton no longer takes a context: give the key to the element it makes with .Key
			actionButton(k, actionOptions{Label: a.t("Back"), Disabled: locked, OnClick: func() {
				form.page--
				form.failure = ""
				form.refresh()
			}})
		}
		ui.Spacer().Style(s.Grow(1))
		label := "Submit"
		if index+1 < len(q.Pages) {
			label = "Next"
		}
		// TODO(mygo 1.0): actionButton no longer takes a context: give the key to the element it makes with .Key
		actionButton(k, actionOptions{
			Label: a.t(label), Primary: true, Disabled: locked || !a.link.connected(),
			OnClick: func() { a.advanceNotificationQuestion(form, q) },
		})
	})
}

func (a *app) advanceNotificationQuestion(form *mobileQuestionForm, q *contracts.Question) {
	if form.sending || form.accepted {
		return
	}
	defer form.refresh()
	index := form.page
	answer := form.answer(q, index)
	if contracts.ValidateQuestionAnswers(q.Pages[index:index+1], []contracts.QuestionAnswer{answer}) != nil {
		form.failure = a.t("Choose an option or enter an answer.")
		return
	}
	if index+1 < len(q.Pages) {
		form.page++
		form.failure = ""
		return
	}
	answers := make([]contracts.QuestionAnswer, len(q.Pages))
	for i := range answers {
		answers[i] = form.answer(q, i)
	}
	if contracts.ValidateQuestionAnswers(q.Pages, answers) != nil {
		form.failure = a.t("Choose an option or enter an answer.")
		return
	}
	l := a.link
	command := contracts.Command{Kind: "request.answer", SessionID: form.sessionID, ID: q.ID, QuestionAnswers: answers}
	form.sending, form.failure = true, ""
	a.deviceWork(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := l.executeConversationAction(ctx, command)
		a.update(func() {
			if a.link != l || form.requestID != command.ID || form.sessionID != command.SessionID {
				return
			}
			form.sending = false
			defer form.refresh()
			if err != nil {
				form.failure = a.t("Could not send the answer.") + "\n" + a.describe(err)
				return
			}
			form.accepted = true
			form.open.Set(false)
		})
	})
}
