package desktop

import (
	"fmt"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const questionAutoAdvance = 220 * time.Millisecond

// questionPanelRadius is the frosted question panel's corner radius. The
// focus ring follows it, so the two stay concentric.
const questionPanelRadius float32 = 22

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// The panel borrows the composer's place, never its message draft. Each pane
// keeps its own answer edits across navigation until the core resolves them.
type questionFormState struct {
	RequestID    string
	Page         int
	Picked       [][]bool
	Typed        []string
	Input        ui.Handle
	Root         ui.Handle
	AdvanceAt    time.Time
	Pending      bool
	Failure      string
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
		state = &questionFormState{RequestID: q.ID, Typed: make([]string, len(q.Pages)), Picked: make([][]bool, len(q.Pages)), FocusPending: true}
		for i, page := range q.Pages {
			state.Picked[i] = make([]bool, len(page.Options))
		}
		a.questionForms[scope] = state
		// Existing menus belong to the message composer being replaced.
		a.modelMenu, a.effortMenu = false, false
	}
	return state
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
	if state.Pending {
		return
	}
	answer := state.answers(q)
	if err := contracts.ValidateQuestionAnswers(q.Pages[state.Page:state.Page+1], answer[state.Page:state.Page+1]); err != nil {
		return
	}
	if state.Page+1 < len(q.Pages) {
		state.Page++
		state.Failure = ""
		return
	}
	if err := contracts.ValidateQuestionAnswers(q.Pages, answer); err != nil {
		state.Failure = err.Error()
		return
	}
	for _, form := range a.questionForms {
		if form.RequestID == q.ID {
			form.Pending, form.Failure = true, ""
			form.AdvanceAt = time.Time{}
		}
	}
	a.dispatch(contracts.Command{Kind: "request.answer", SessionID: sessionID, ID: q.ID, QuestionAnswers: answer})
}

func (a *App) questionCommandFinished(cmd contracts.Command, err error) bool {
	if cmd.Kind != "request.answer" || len(cmd.QuestionAnswers) == 0 {
		return false
	}
	for _, form := range a.questionForms {
		if form.RequestID == cmd.ID && err != nil {
			form.Pending, form.Failure = false, err.Error()
		}
	}
	return true
}

func (a *App) questionComposer(sessionID, scope string) bool {
	c := ui.Current()
	q := a.pendingQuestionRequest(sessionID)
	if q == nil {
		if state := a.questionForms[scope]; state != nil {
			delete(a.questionForms, scope)
			if strings.HasPrefix(scope, "main:") {
				a.composer.Focus()
			} else if composer := a.sideComposers[sessionID]; composer != nil {
				composer.Input.Focus()
			}
		}
		return false
	}
	state := a.questionForm(scope, q)
	if !state.AdvanceAt.IsZero() {
		if c.Now().Before(state.AdvanceAt) {
			// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
			c.After(state.AdvanceAt.Sub(c.Now()))
		} else {
			a.advanceQuestion(q, state, sessionID)
		}
	}
	page := q.Pages[state.Page]
	selectOption := func(index int) {
		if state.Pending {
			return
		}
		state.Failure = ""
		if page.MultiSelect {
			state.Picked[state.Page][index] = !state.Picked[state.Page][index]
		} else {
			clear(state.Picked[state.Page])
			state.Picked[state.Page][index] = true
			state.AdvanceAt = c.Now().Add(questionAutoAdvance)
		}
	}
	// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
	panel := ui.Column().Key("question-panel").Bind(&state.Root).Label(tr("Question panel")).Role(ui.RoleGroup).
		Focusable().FocusRing(false).Style(style.Width(style.Fill), style.NoShrink(true))
	// The panel holds the number keys and Enter, so it takes the focus before
	// its own controls do and must show it: a keyboard user has to see where
	// the keys land. The ring is drawn around the frosted surface, so it uses
	// the surface's radius.
	focused := state.FocusPending
	if state.FocusPending {
		state.Root.Focus()
		state.FocusPending = false
	}
	focused = focused || panel.FocusWithin()
	panel.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if !focused {
			return
		}
		// TODO(mygo 1.0): p.FocusRing takes one radius in 1.0, not four: p.FocusRing(r, radius) (was [4]float32{questionPanelRadius, questionPanelRadius, questionPanelRadius, questionPanelRadius})
		p.FocusRing(r, [4]float32{questionPanelRadius, questionPanelRadius, questionPanelRadius, questionPanelRadius})
	})
	panel = a.frostedComposer(panel, questionPanelRadius)
	// Keep the footer reachable when descriptions or previews are long.
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, viewportHeight := c.Size()
	maxBody := max(float32(100), min(float32(420), viewportHeight*.6-70))
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	panel.Padding(16).Gap(12).Children(func() {
		// TODO(mygo 1.0): .MaxHeight(maxBody) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.ScrollView().Key("question-body").Style(style.Width(style.Fill), style.MaxHeight(maxBody)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(page.Header).Style(style.Grow(1), style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted))
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if len(q.Pages) > 1 {
						// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Textf("%d/%d", state.Page+1, len(q.Pages)).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted))
					}
				})
				ui.Text(page.Question).Style(style.FontWeight(600), style.FontSize(design.TextSize(design.TextBase)))
				mode := "Single choice"
				if page.MultiSelect {
					mode = "Multiple choices"
				}
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr(mode)).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted))
				for i, option := range page.Options {
					selected := state.Picked[state.Page][i] && strings.TrimSpace(state.Typed[state.Page]) == ""
					// TODO(mygo 1.0): controlQuestionOption no longer takes a context: give the key to the element it makes with .Key
					controlQuestionOption(option, i+1, selected, page.MultiSelect).
						Disabled(state.Pending).OnClick(func() { selectOption(i) })
				}
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				input := designsystem.TextArea(c.Key(fmt.Sprintf("question-answer-%s-%d", q.ID, state.Page)), &state.Typed[state.Page]).
					Bind(&state.Input).FillWidth().Height(64).Label(tr("Your answer")).
					Placeholder(tr("Type your own answer…")).Disabled(state.Pending).
					OnChange(func() { state.AdvanceAt = time.Time{} })
				composing := input.Composing()
				input.OnTextKey(func(key ui.TextKey) bool {
					if key.Key != ui.KeyEnter || key.Mods != 0 && key.Mods != ui.Ctrl && key.Mods != ui.Cmd {
						return false
					}
					if !composing {
						state.Typed[state.Page] = key.Text()
						a.advanceQuestion(q, state, sessionID)
					}
					return true
				})
			})
		})
		ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			if state.Page > 0 {
				// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
				textButton(tr("Back")).Label(tr("Previous question")).Disabled(state.Pending).OnClick(func() {
					state.AdvanceAt = time.Time{}
					state.Page--
					state.Failure = ""
				})
			}
			ui.Spacer().Style(style.Grow(1))
			answer := state.answers(q)[state.Page]
			canAdvance := answer.Text != "" || len(answer.Options) > 0
			label := "Submit"
			if state.Page+1 < len(q.Pages) {
				label = "Next"
			}
			// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
			primaryButton(tr(label)).Disabled(!canAdvance || state.Pending).
				OnClick(func() { a.advanceQuestion(q, state, sessionID) })
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if state.Failure != "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(state.Failure).Style(style.TextColor(a.palette.Readable(a.palette.Danger)), style.FontSize(design.TextSize(design.TextSmall)))
		}
	})
	// Number keys choose only outside the text area; typing a number must
	// remain possible in a custom answer.
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if !state.Input.Focused() && !state.Pending {
		for i := range page.Options {
			state.Root.OnShortcut(0, ui.Key1+ui.Key(i), func() { selectOption(i) })
		}
		for _, mods := range []ui.Modifiers{0, ui.Cmd} {
			state.Root.OnShortcut(mods, ui.KeyEnter, func() { a.advanceQuestion(q, state, sessionID) })
		}
	}
	return true
}
