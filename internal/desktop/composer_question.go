package desktop

import (
	"fmt"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/hostauth"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const questionAutoAdvance = 220 * time.Millisecond

// questionPanelRadius is the frosted question panel's corner radius. The
// focus ring follows it, so the two stay concentric.
const questionPanelRadius float32 = 22

// The panel borrows the composer's place, never its message draft. Each pane
// keeps its own answer edits across navigation until the core resolves them.
type questionFormState struct {
	RequestID    string
	Page         int
	Picked       [][]bool
	Typed        []string
	Revision     *ui.Signal[uint64]
	AdvanceAt    time.Time
	Pending      bool
	FocusPending bool
}

func (a *App) pendingQuestionRequest(sessionID string) *contracts.Question {
	// A stopped or failed run cannot accept answers. Its history remains
	// visible as a passive record without trapping the message composer.
	awaiting := false
	for _, session := range a.state.Sessions {
		if session.ID == sessionID {
			awaiting = session.Status == contracts.AwaitingInput
			break
		}
	}
	if !awaiting {
		return nil
	}
	messages := a.state.Messages[sessionID]
	for i := len(messages) - 1; i >= 0; i-- {
		for j := len(messages[i].Blocks) - 1; j >= 0; j-- {
			q := messages[i].Blocks[j].Question
			if q != nil && !q.Resolved && len(q.Pages) > 0 {
				return q
			}
		}
	}
	return nil
}

func (a *App) questionForm(scope string, q *contracts.Question) *questionFormState {
	if a.questionForms == nil {
		a.questionForms = map[string]*questionFormState{}
	}
	state := a.questionForms[scope]
	if state == nil || state.RequestID != q.ID {
		state = &questionFormState{RequestID: q.ID, Typed: make([]string, len(q.Pages)), Picked: make([][]bool, len(q.Pages)), FocusPending: true, Revision: ui.NewSignal(uint64(0))}
		for i, page := range q.Pages {
			state.Picked[i] = make([]bool, len(page.Options))
		}
		a.questionForms[scope] = state
		// Existing menus belong to the message composer being replaced.
		a.setModelMenu(false)
		a.setEffortMenu(false)
	}
	return state
}

func (s *questionFormState) refresh() {
	s.Revision.Update(func(revision uint64) uint64 { return revision + 1 })
}

func (s *questionFormState) answers(q *contracts.Question) []contracts.QuestionAnswer {
	answers := make([]contracts.QuestionAnswer, len(q.Pages))
	for i, page := range q.Pages {
		if text := strings.TrimSpace(s.Typed[i]); text != "" {
			answers[i].Text = text
			continue
		}
		for j, option := range page.Options {
			if s.Picked[i][j] {
				answers[i].Options = append(answers[i].Options, option.Label)
			}
		}
	}
	return answers
}

func (a *App) advanceQuestion(q *contracts.Question, state *questionFormState, sessionID string) {
	state.AdvanceAt = time.Time{}
	if state.Pending || contracts.ActiveRunID(a.state, sessionID) == "" || !a.questionControlAvailable() {
		return
	}
	answer := state.answers(q)
	if err := contracts.ValidateQuestionAnswers(q.Pages[state.Page:state.Page+1], answer[state.Page:state.Page+1]); err != nil {
		return
	}
	if state.Page+1 < len(q.Pages) {
		state.Page++
		state.refresh()
		return
	}
	if err := contracts.ValidateQuestionAnswers(q.Pages, answer); err != nil {
		a.notification(toastError, a.serviceError(err))
		return
	}
	a.sendQuestionAction(q.ID, contracts.AnswerQuestion{SessionID: sessionID, ID: q.ID, QuestionAnswers: answer})
}

func (a *App) questionControlAvailable() bool {
	if a.remoteConnectionStatusVisible() {
		return false
	}
	if device, ok := a.service.(interface{ DeviceScope() hostauth.Scope }); ok {
		return hostauth.Allows(device.DeviceScope(), hostauth.Control)
	}
	return true
}

func (a *App) sendQuestionAction(id string, operation contracts.Operation) {
	for _, form := range a.questionForms {
		if form.RequestID == id && form.Pending {
			return
		}
	}
	for _, form := range a.questionForms {
		if form.RequestID == id {
			form.Pending = true
			form.AdvanceAt = time.Time{}
			form.refresh()
		}
	}
	a.dispatch(operation)
}

func (a *App) questionCommandFinished(operation contracts.Operation, err error) bool {
	var id string
	switch cmd := operation.(type) {
	case contracts.AnswerQuestion:
		id = cmd.ID
	case contracts.StopMessage:
		id = cmd.QuestionID
	}
	if id == "" {
		return false
	}
	if err != nil {
		for _, form := range a.questionForms {
			if form.RequestID == id {
				form.Pending = false
				form.refresh()
			}
		}
		a.notification(toastError, a.serviceError(err))
	}
	return true
}

func (a *App) questionOrMessageComposer(sessionID, scope string, messageComposer func()) {
	type questionKey struct {
		id, runID string
	}
	ui.DynamicOn(func() questionKey {
		a.transcriptUpdates().Get()
		if request := a.pendingQuestionRequest(sessionID); request != nil {
			return questionKey{id: request.ID, runID: contracts.ActiveRunID(a.state, sessionID)}
		}
		return questionKey{}
	}, func(key questionKey) {
		if !a.questionComposer(sessionID, scope, key.runID) {
			messageComposer()
		}
	})
}

func (a *App) questionComposer(sessionID, scope, runID string) bool {
	c := ui.Current()
	q := a.pendingQuestionRequest(sessionID)
	if q == nil {
		if state := a.questionForms[scope]; state != nil {
			if session, ok := a.sessionByID(sessionID); ok && session.Status == contracts.AwaitingInput && len(a.state.Messages[sessionID]) == 0 {
				return false
			}
			delete(a.questionForms, scope)
			if strings.HasPrefix(scope, "main:") {
				a.composer.requestFocus()
			} else if composer := a.sideComposers[sessionID]; composer != nil {
				composer.Input.requestFocus()
			}
		}
		return false
	}
	state := a.questionForm(scope, q)
	pending := func() bool {
		state.Revision.Get()
		a.connectionUpdates().Get()
		return state.Pending || runID == "" || !a.questionControlAvailable()
	}
	panel := ui.Column().Key("question-panel:"+q.ID).Label(tr("Question panel")).Role(ui.RoleGroup).
		Focusable().FocusRing(false).Style(style.Width(style.Fill), style.NoShrink(true))
	// The panel holds the number keys and Enter, so it takes the focus before
	// its own controls do and must show it: a keyboard user has to see where
	// the keys land. The ring is drawn around the frosted surface, so it uses
	// the surface's radius.
	if state.FocusPending {
		panel.AutoFocus()
		state.FocusPending = false
	}
	ui.Watch(panel.FocusWithin, func(_, _ bool) { panel.Repaint() })
	panel.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if panel.FocusWithin() {
			p.FocusRing(r, questionPanelRadius)
		}
	})
	panel = a.frostedComposer(panel, func() float32 { return questionPanelRadius })
	maxBody := func() float32 { return max(100, min(420, c.Size().Get().Height*.6-70)) }
	var input ui.Element
	var choose func(int)
	panel.OnKey(func(key ui.KeyEvent) bool {
		if input.Focused() || pending() {
			return false
		}
		if panel.Focused() && key.Key == ui.KeyEnter && (key.Mods == 0 || key.Mods == ui.Cmd) {
			a.advanceQuestion(q, state, sessionID)
			return true
		}
		if key.Mods != 0 || key.Key < ui.Key1 || key.Key > ui.Key1+8 || choose == nil {
			return false
		}
		index := int(key.Key - ui.Key1)
		if index >= len(q.Pages[state.Page].Options) {
			return false
		}
		choose(index)
		return true
	})
	panel.Style(style.Padding(16), style.Gap(12)).Children(func() {
		ui.DynamicOn(func() int { state.Revision.Get(); return state.Page }, func(pageIndex int) {
			page := q.Pages[pageIndex]
			custom := ui.NewSignal(state.Typed[pageIndex])
			var cancel func()
			ui.OnCleanup(func() {
				if cancel != nil {
					cancel()
				}
			})
			stopAdvance := func() {
				if cancel != nil {
					cancel()
					cancel = nil
				}
				state.AdvanceAt = time.Time{}
			}
			scheduleAdvance := func(deadline time.Time) {
				cancel = c.After(max(0, deadline.Sub(c.Now())), func() {
					if a.questionForms[scope] == state && state.Page == pageIndex && state.AdvanceAt.Equal(deadline) {
						a.advanceQuestion(q, state, sessionID)
					}
				})
			}
			if !state.AdvanceAt.IsZero() {
				scheduleAdvance(state.AdvanceAt)
			}
			choose = func(index int) {
				if pending() {
					return
				}
				stopAdvance()
				state.Typed[pageIndex] = ""
				custom.Set("")
				if page.MultiSelect {
					state.Picked[pageIndex][index] = !state.Picked[pageIndex][index]
				} else {
					clear(state.Picked[pageIndex])
					state.Picked[pageIndex][index] = true
					if pageIndex+1 < len(q.Pages) {
						state.AdvanceAt = c.Now().Add(questionAutoAdvance)
						scheduleAdvance(state.AdvanceAt)
					}
				}
				state.refresh()
			}
			designsystem.ScrollViewport(ui.NewScrollState()).Key("question-body").Style(style.Width(style.Fill), style.MaxHeight(maxBody)).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Text(page.Header).Style(style.Grow(1), style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted))
						if len(q.Pages) > 1 {
							ui.Textf("%d/%d", state.Page+1, len(q.Pages)).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted))
						}
					})
					ui.Text(page.Question).Style(style.FontWeight(600), style.FontSize(design.TextSize(design.TextBase)))
					if len(page.Options) > 0 {
						mode := "Single choice"
						if page.MultiSelect {
							mode = "Multiple choices"
						}
						ui.Text(tr(mode)).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted))
					}
					for i, option := range page.Options {
						ui.DynamicOn(func() bool {
							state.Revision.Get()
							return state.Picked[pageIndex][i] && strings.TrimSpace(state.Typed[pageIndex]) == ""
						}, func(selected bool) {
							controlQuestionOption(option, i+1, selected, page.MultiSelect).Key(fmt.Sprintf("question-option-%s-%d-%d", q.ID, state.Page, i)).
								Disabled(pending).OnClick(func() { choose(i) })
						})
					}
					answer := designsystem.TextAreaSignal(custom).
						Placeholder(tr("Type your own answer…")).OnChange(func() {
						stopAdvance()
						state.Typed[pageIndex] = custom.Peek()
						state.refresh()
					})
					input = answer.Key(fmt.Sprintf("question-answer-%s-%d", q.ID, pageIndex)).
						Style(style.Width(style.Fill), style.Height(64)).Label(tr("Your answer")).Disabled(pending)
					answer.OnTextKey(func(key ui.TextKey) bool {
						if key.Key != ui.KeyEnter || key.Mods != 0 && key.Mods != ui.Ctrl && key.Mods != ui.Cmd {
							return false
						}
						if !answer.Composing() {
							stopAdvance()
							state.Typed[pageIndex] = key.Text()
							a.advanceQuestion(q, state, sessionID)
						}
						return true
					})
				})
			})
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
				if session, ok := a.sessionByID(sessionID); ok && !session.ManagedExecution() {
					stop := contracts.StopMessage{SessionID: sessionID, RunID: runID, QuestionID: q.ID}
					a.controlStopButton(tr("Stop response")).Key("question-stop-" + q.ID).Disabled(pending).OnClick(func() {
						stopAdvance()
						a.sendQuestionAction(q.ID, stop)
					})
				}
				if pageIndex > 0 {
					textButton(tr("Back")).Key("question-back-" + q.ID).Label(tr("Previous question")).Disabled(pending).OnClick(func() {
						stopAdvance()
						state.Page--
						state.refresh()
					})
				}
				ui.Spacer().Style(style.Grow(1))
				label := "Submit"
				if pageIndex+1 < len(q.Pages) {
					label = "Next"
				}
				primaryButton(tr(label)).Key("question-submit-" + q.ID).Disabled(func() bool {
					answer := state.answers(q)[pageIndex]
					return pending() || answer.Text == "" && len(answer.Options) == 0
				}).OnClick(func() {
					stopAdvance()
					a.advanceQuestion(q, state, sessionID)
				})
			})
		})
	})
	return true
}
