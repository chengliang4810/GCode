package desktop

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/i18n"
	"github.com/egoist/mygo/ui"
)

func questionApp(t *testing.T, pages []contracts.QuestionPage) *App {
	t.Helper()
	arguments, err := json.Marshal(map[string]any{"questions": pages})
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	app := projectApp(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"question-ui","function":{"name":"request_user_input","arguments":%q}}]},"finish_reason":"tool_calls"}]}

data: [DONE]

`, string(arguments))
		case 2:
			completeChat(w, r)
		default:
			t.Error("unexpected extra question request")
			http.Error(w, "extra request", http.StatusBadRequest)
		}
	})
	id := app.state.Sessions[0].ID
	app.selectSession(id)
	desktopExecute(t, app.service, contracts.SendMessage{SessionID: id, Text: "Choose an approach"})
	app.apply(awaitDesktopSnapshot(t, app.service, id, func(s contracts.Snapshot) bool {
		for _, session := range s.Sessions {
			if session.ID == id {
				return session.Status == contracts.AwaitingInput
			}
		}
		return false
	}))
	if app.pendingQuestionRequest(id) == nil {
		t.Fatal("missing pending question")
	}
	app.draft = "Keep the ordinary message draft"
	app.attachments = []contracts.Attachment{{ID: "ordinary-attachment", Name: "draft.txt", Status: "ready"}}
	app.state.Settings.Appearance.ReduceMotion = true
	return app
}

func questionResult(t *testing.T, a *App) contracts.Question {
	t.Helper()
	snapshot := desktopSnapshot(t, a.service, a.sessionID)
	for _, message := range snapshot.Messages[a.sessionID] {
		for _, block := range message.Blocks {
			if block.Question != nil {
				return *block.Question
			}
		}
	}
	t.Fatal("missing persisted question")
	return contracts.Question{}
}

func submittedAnswers(t *testing.T, a *App, count int) []contracts.QuestionAnswer {
	t.Helper()
	question := questionResult(t, a)
	if !question.Resolved || len(question.Answers) != count {
		t.Fatalf("expected %d answers, got %+v", count, question)
	}
	return question.Answers
}

func pagedQuestionApp(t *testing.T) *App {
	t.Helper()
	return questionApp(t, []contracts.QuestionPage{
		{Question: "Which approach?", Header: "Approach", Options: []contracts.QuestionOption{
			{Label: "Approach A", Description: "Use the first approach"},
			{Label: "Approach B", Description: "Use the second approach"},
		}},
		{Question: "Which features?", Header: "Features", MultiSelect: true, Options: []contracts.QuestionOption{
			{Label: "Skills", Description: "Reusable instructions"},
			{Label: "Hooks", Description: "Lifecycle callbacks"},
		}},
	})
}

func TestQuestionAnswers(t *testing.T) {
	app := questionApp(t, []contracts.QuestionPage{{Header: "Approach", Question: "Which approach?", Options: []contracts.QuestionOption{{Label: "First", Description: "Use first approach"}, {Label: "Second", Description: "Use second approach"}}}})
	tt := ui.NewTester(app.View, 1320, 880)
	if err := tt.Click("First"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(questionAutoAdvance)
	if questionResult(t, app).Resolved {
		t.Fatal("last choice submitted without confirmation")
	}
	if err := tt.Click("Second"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Submit"); err != nil {
		t.Fatal(err)
	}
	answers := submittedAnswers(t, app, 1)
	if !slices.Equal(answers[0].Options, []string{"Second"}) {
		t.Fatalf("answers=%v", answers)
	}
}

func TestQuestionComposerReplacesMessageAndRestoresDraft(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, size := range []struct{ width, height int }{{900, 600}, {1320, 880}} {
			t.Run(fmt.Sprintf("dark=%t/%dx%d", dark, size.width, size.height), func(t *testing.T) {
				app := pagedQuestionApp(t)
				app.state.Settings.Appearance.Mode = "light"
				if dark {
					app.state.Settings.Appearance.Mode = "dark"
				}
				tt := ui.NewTester(app.View, float32(size.width), float32(size.height))
				if _, ok := tt.Find("Message"); ok {
					t.Fatal("ordinary message input is still mounted under the question")
				}
				panel, ok := tt.Find("Question panel")
				if !ok || panel.Y <= 100 || panel.Y+panel.H > float32(size.height) {
					t.Fatalf("question panel is not in the bottom composer area: %+v", panel)
				}
				count := 0
				for _, text := range tt.Texts() {
					if text == "Which approach?" {
						count++
					}
				}
				if count != 1 {
					t.Fatalf("interactive question duplicated into transcript: %d", count)
				}
				if !tt.HasText("Single choice") || tt.HasText("Multiple choices") {
					t.Fatal("single-choice page should show its selection mode before any option is picked")
				}
				if err := tt.Click("Approach A"); err != nil {
					t.Fatal(err)
				}
				tt.Advance(questionAutoAdvance)
				if !tt.HasText("2/2") || !tt.HasText("Which features?") || questionResult(t, app).Resolved {
					t.Fatal("first page submitted before the whole request was answered")
				}
				if !tt.HasText("Multiple choices") || tt.HasText("Single choice") {
					t.Fatal("multiple-choice page should show its selection mode before any option is picked")
				}
				if err := tt.Click("Skills"); err != nil {
					t.Fatal(err)
				}
				if err := tt.Click("Previous question"); err != nil {
					t.Fatal(err)
				}
				if err := tt.Click("Approach B"); err != nil {
					t.Fatal(err)
				}
				tt.Advance(questionAutoAdvance)
				if err := tt.Click("Hooks"); err != nil {
					t.Fatal(err)
				}
				if err := tt.Click("Submit"); err != nil {
					t.Fatal(err)
				}
				answers := submittedAnswers(t, app, 2)
				if !slices.Equal(answers[0].Options, []string{"Approach B"}) ||
					!slices.Equal(answers[1].Options, []string{"Skills", "Hooks"}) {
					t.Fatalf("paged answers were lost: %+v", answers)
				}
				if _, ok := tt.Find("Message"); !ok || app.draft != "Keep the ordinary message draft" {
					t.Fatal("ordinary composer or its draft was not restored")
				}
				if len(app.attachments) != 1 || app.attachments[0].ID != "ordinary-attachment" {
					t.Fatal("question discarded the ordinary message attachment")
				}
				if tt.HasText("Which features?") || tt.HasText("Reusable instructions") {
					t.Fatal("resolved question kept its interactive content in the transcript")
				}
				if !tt.HasText("Approach") {
					t.Fatalf("resolved question lost its passive history record: %v resolved=%v revision=%d", tt.Texts(), questionResult(t, app).Resolved, app.state.Revision)
				}
			})
		}
	}
}

func TestQuestionComposerTextOverrideFailureAndSessionIsolation(t *testing.T) {
	app := pagedQuestionApp(t)

	tt := ui.NewTester(app.View, 900, 700)
	if err := tt.Click("Approach A"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(questionAutoAdvance)
	if err := tt.Click("Skills"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Your answer"); err != nil {
		t.Fatal(err)
	}
	tt.Type("42 custom features")
	// Number input must stay text instead of selecting an option.
	tt.Type("1")
	scope := "main:" + app.sessionID
	state := app.questionForms[scope]
	if state.Typed[1] != "42 custom features1" || state.Picked[1][1] {
		t.Fatal("typing a number changed a question option")
	}
	originalSession := app.sessionID
	app.selectSession(app.state.Sessions[1].ID)
	tt.Frame()
	if _, ok := tt.Find("Your answer"); ok {
		t.Fatal("question from another session took over the composer")
	}
	app.selectSession(originalSession)
	detail := app.state.Messages[originalSession]
	delete(app.state.Messages, originalSession)
	app.publishTranscriptUpdates()
	tt.Frame()
	if app.questionForms[scope] != state {
		t.Fatal("missing detail was mistaken for resolution")
	}
	app.state.Messages[originalSession] = detail
	app.publishTranscriptUpdates()
	tt.Frame()
	if !tt.HasText("2/2") || state.Typed[1] != "42 custom features1" {
		t.Fatal("navigation discarded the current question page")
	}
	question := app.pendingQuestionRequest(app.sessionID)
	cmd := contracts.AnswerQuestion{ID: question.ID, SessionID: app.state.Sessions[1].ID, QuestionAnswers: state.answers(question)}
	err := cmd.Apply(t.Context(), app.service)
	if err == nil {
		t.Fatal("answer was accepted from another session")
	}
	app.questionCommandFinished(cmd, err)
	tt.Frame()
	state = app.questionForms[scope]
	if state == nil || state.Pending || state.Typed[1] != "42 custom features1" || !tt.HasText(app.t("This question is closed.")) {
		t.Fatal("failed answer lost its form or left it unanswerable")
	}
	if err := tt.Click("Submit"); err != nil {
		t.Fatal(err)
	}
	answers := submittedAnswers(t, app, 2)
	if answers[1].Text != "42 custom features1" ||
		len(answers[1].Options) != 0 {
		t.Fatalf("text did not override selected options: %+v", answers)
	}
	if app.draft != "Keep the ordinary message draft" {
		t.Fatal("question text overwrote the ordinary draft")
	}
}

func TestQuestionComposerPassiveHistoryAndStoppedRun(t *testing.T) {
	app := pagedQuestionApp(t)
	q := app.pendingQuestionRequest(app.sessionID)
	if q == nil {
		t.Fatal("no question to stop")
	}
	desktopExecute(t, app.service, contracts.StopMessage{SessionID: app.sessionID, RunID: contracts.ActiveRunID(app.state, app.sessionID), QuestionID: q.ID})
	app.apply(awaitDesktopSnapshot(t, app.service, app.sessionID, func(s contracts.Snapshot) bool {
		for _, session := range s.Sessions {
			if session.ID == app.sessionID {
				return session.Status == contracts.Idle
			}
		}
		return false
	}))
	app.state.Settings.General.Language = i18n.Chinese
	app.palette = design.Palette("gcode", true)
	tt := ui.NewTester(app.View, 900, 600)
	if _, ok := tt.Find("Message"); !ok {
		// The localized composer label is checked through the actual UI below.
		if _, translated := tt.Find("消息"); !translated {
			t.Fatal("a stopped question prevented further messages")
		}
	}
	if tt.HasText("context canceled") {
		t.Fatal("stopping a question produced a tool failure")
	}
	if tt.HasText("Which approach?") || tt.HasText("Approach A") {
		t.Fatal("passive history still includes the complete question")
	}
}

func TestQuestionComposerNumberShortcutSelectsOnlyVisiblePage(t *testing.T) {
	app := pagedQuestionApp(t)
	tt := ui.NewTester(app.View, 900, 700)
	tt.Key(0, ui.Key2)
	tt.Advance(questionAutoAdvance)
	if !tt.HasText("2/2") || questionResult(t, app).Resolved {
		t.Fatal("number shortcut did not advance the first question")
	}
	tt.Key(0, ui.Key1)
	tt.Key(0, ui.Key2)
	tt.Key(ui.Cmd, ui.KeyEnter)
	answers := submittedAnswers(t, app, 2)
	if !slices.Equal(answers[0].Options, []string{"Approach B"}) ||
		!slices.Equal(answers[1].Options, []string{"Skills", "Hooks"}) {
		t.Fatalf("question keyboard submission lost choices: %+v", answers)
	}
}

func TestQuestionComposerEnterWaitsForIMEAndShiftEnterMakesNewline(t *testing.T) {
	app := pagedQuestionApp(t)
	tt := ui.NewTester(app.View, 900, 700)
	if err := tt.Click("Your answer"); err != nil {
		t.Fatal(err)
	}
	tt.Compose("自定义", 3)
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("1/2") || questionResult(t, app).Resolved {
		t.Fatal("IME composition submitted the question")
	}
	tt.Compose("", 0)
	tt.Type("custom first answer")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("continued")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("2/2") {
		t.Fatal("Enter did not advance the custom answer")
	}
	if err := tt.Click("Your answer"); err != nil {
		t.Fatal(err)
	}
	tt.Type("custom second answer")
	tt.Key(0, ui.KeyEnter)
	answers := submittedAnswers(t, app, 2)
	if answers[0].Text != "custom first answer\ncontinued" ||
		answers[1].Text != "custom second answer" {
		t.Fatalf("Enter submission lost custom answers: %+v", answers)
	}
}

func TestQuestionComposerSidePaneKeepsBothMessageDrafts(t *testing.T) {
	app := pagedQuestionApp(t)
	app.frameColumns.Right = 600
	session := app.currentSession()
	side := app.sideComposer(session.ID)
	side.Draft = "Keep the side message draft"
	side.modelID = app.modelID
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		app.sideComposerView(session, side)
	}, 600, 800)
	if _, ok := tt.Find("Question panel"); !ok {
		t.Fatal("side question did not replace its message composer")
	}
	if err := tt.Click("Approach A"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(questionAutoAdvance)
	if err := tt.Click("Skills"); err != nil {
		t.Fatalf("%v: texts=%v form=%+v", err, tt.Texts(), app.questionForms["side:"+session.ID])
	}
	if err := tt.Click("Submit"); err != nil {
		t.Fatal(err)
	}
	submittedAnswers(t, app, 2)
	if side.Draft != "Keep the side message draft" || app.draft != "Keep the ordinary message draft" {
		t.Fatal("side question used the wrong owner or changed a message draft")
	}
	if _, ok := tt.Find("Message to " + session.Title); !ok {
		t.Fatal("side message editor was not restored")
	}
}

// The panel takes the keyboard focus before its own controls do, so number
// keys and Enter reach it: it hides the native ring and must show its own,
// around the frosted surface, or the keyboard focus is invisible.
func TestQuestionPanelDrawsItsOwnFocusRing(t *testing.T) {
	app := pagedQuestionApp(t)
	tt := ui.NewTester(app.View, 1320, 880)
	panel, ok := tt.Find("Question panel")
	if !ok {
		t.Fatal("question panel is missing")
	}
	accent := app.palette.Accent
	y := int(panel.Y + panel.H/2)
	for x := int(panel.X) - 4; x <= int(panel.X)+1; x++ {
		if pixel := tt.Image().RGBAAt(x, y); pixel.R == accent.R && pixel.G == accent.G && pixel.B == accent.B {
			return
		}
	}
	t.Fatalf("question panel draws no focus ring at x=%.0f y=%d, want the accent %v", panel.X, y, accent)
}
