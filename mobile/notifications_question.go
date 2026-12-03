package main

import (
	"context"
	"fmt"
	"strings"
	"time"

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
	open, sending, accepted bool
	sessionID, requestID    string
	page                    int
	picks                   [][]bool
	text                    []string
	failure                 string
}

func (form *mobileQuestionForm) use(q *contracts.Question) {
	if form.requestID == q.ID {
		return
	}
	*form = mobileQuestionForm{
		open: form.open, sessionID: form.sessionID, requestID: q.ID,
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
		*form = mobileQuestionForm{sessionID: sessionID}
	}
	form.open = true
}

// pendingQuestionEntry remains reachable even when the question predates the
// connection or the reader already dismissed the banner.
func (a *app) pendingQuestionEntry(c *ui.Context, k tokens) bool {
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
	cardRow(c.Key("answer-pending-question"), k, cardRowOptions{
		Label: a.t("Answer question"), Chevron: true, Disabled: disabled,
		OnClick: func() {
			a.notifications.remove(id)
			a.openNotificationQuestion(id)
		},
	})
	return true
}

func (a *app) notificationBanner(c *ui.Context, k tokens) {
	items := a.notifications.items
	for i := len(items) - 1; i >= 0; i-- {
		item := items[i]
		session, ok := a.link.session(item.sessionID)
		if !ok || item.kind == noticeQuestion && session.Status != contracts.AwaitingInput {
			continue
		}
		ui.Row(c.Key("run-notice-" + item.sessionID)).FillWidth().Shrink(0).AlignItems(ui.Center).Children(func() {
			cardRow(c.Key("open-run-notice"), k, cardRowOptions{
				Label: a.t(item.label()), Subtitle: item.title, Chevron: true,
				OnClick: func() { a.openRunNotice(item) },
			}).Grow(1).Basis(0).MinWidth(0)
			barIcon(c.Key("dismiss-run-notice"), k, "close", a.t("Dismiss"), false, func() {
				a.notifications.remove(item.sessionID)
			})
		})
		return
	}
}

func (a *app) notificationQuestionSheet(c *ui.Context, k tokens) {
	form := &a.notifications.question
	if form.sessionID != a.openSession || a.screen != screenTranscript {
		*form = mobileQuestionForm{}
		return
	}
	if !form.open {
		return
	}
	q, loading := a.link.pendingQuestion(form.sessionID)
	if form.accepted && q == nil && !loading {
		*form = mobileQuestionForm{}
		return
	}
	title := a.t("Question")
	phoneBottomSheet(c.Key("pending-question-sheet"), k, &form.open, title, func() {
		phoneBar(c, k, barOptions{Title: title, Trailing: func() {
			barIcon(c.Key("close-question"), k, "close", a.t("Close"), false, func() { form.open = false })
		}})
		if q == nil {
			label := "This question is no longer waiting for an answer."
			if loading {
				label = "Loading conversation…"
			}
			cardNote(c, k, a.t(label), k.Muted)
			return
		}
		form.use(q)
		a.questionPage(c, k, form, q)
	})
}

func (a *app) questionPage(c *ui.Context, k tokens, form *mobileQuestionForm, q *contracts.Question) {
	index := form.page
	page := q.Pages[index]
	locked := form.sending || form.accepted
	ui.Scroll(c.Key(fmt.Sprintf("question-body-%s-%d", q.ID, index))).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Padding(k.PagePadding).Children(func() {
			if len(q.Pages) > 1 {
				cardNote(c, k, a.t("Question %d of %d", index+1, len(q.Pages)), k.Muted)
			}
			if page.Header != "" && page.Header != page.Question {
				cardNote(c, k, page.Header, k.Muted)
			}
			cardNote(c, k, page.Question, k.Text)
			for i, option := range page.Options {
				chosen := form.picks[index][i] && strings.TrimSpace(form.text[index]) == ""
				choice := cardRow(c.Key(fmt.Sprintf("question-choice-%d", i)), k, cardRowOptions{
					Label: option.Label, Radio: !page.MultiSelect,
					Chosen: chosen, Disabled: locked,
					OnClick: func() {
						form.text[index] = ""
						form.failure = ""
						if !page.MultiSelect {
							clear(form.picks[index])
						}
						form.picks[index][i] = !form.picks[index][i]
					},
				})
				if page.MultiSelect {
					choice.Role(ui.RoleCheckBox).Checked(chosen)
				}
				if option.Description != "" {
					cardNote(c, k, option.Description, k.Muted)
				}
			}
			if !locked {
				cardField(c.Key("question-custom-answer"), k, a.t("Your answer"), "", &form.text[index], a.t("Type your own answer…"))
			}
			if form.failure != "" {
				cardNote(c, k, form.failure, k.Muted)
			}
		})
	})
	ui.Row(c).FillWidth().Shrink(0).Padding(k.PagePadding).Gap(k.GapSmall).Children(func() {
		if index > 0 {
			actionButton(c.Key("question-previous"), k, actionOptions{Label: a.t("Back"), Disabled: locked, OnClick: func() {
				form.page--
				form.failure = ""
			}})
		}
		ui.Spacer(c).Grow(1)
		label := "Submit"
		if index+1 < len(q.Pages) {
			label = "Next"
		}
		actionButton(c.Key("question-next"), k, actionOptions{
			Label: a.t(label), Primary: true, Disabled: locked || !a.link.connected(),
			OnClick: func() { a.advanceNotificationQuestion(form, q) },
		})
	})
}

func (a *app) advanceNotificationQuestion(form *mobileQuestionForm, q *contracts.Question) {
	if form.sending || form.accepted {
		return
	}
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
			if err != nil {
				form.failure = a.t("Could not send the answer.") + "\n" + a.describe(err)
				return
			}
			form.accepted, form.open = true, false
		})
	})
}
