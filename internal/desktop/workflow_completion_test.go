package desktop

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/model"
	"gcode/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// completionRun is a run that finished and delivered something.
func completionRun(status string) contracts.WorkflowRun {
	started := time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
	finished := started.Add(95 * time.Second)
	return contracts.WorkflowRun{
		ID: "run-completed", Name: "Review the change", Status: status,
		SessionID: "chat-0", MessageID: "reply-1",
		StartedAt: started, FinishedAt: &finished, UpdatedAt: finished,
		Phases: []contracts.WorkflowPhase{
			{ID: "phase-1", Name: "Plan", Index: 0, Status: contracts.WorkflowPhaseDone, EnteredAt: &started},
			{ID: "phase-2", Name: "Build", Index: 1, Status: contracts.WorkflowPhasePending},
		},
		Actors: []contracts.WorkflowActor{
			{ID: "actor-1", PhaseID: "phase-1", Name: "Reviewer", Status: contracts.WorkflowActorDone, SessionID: "actor-1"},
		},
		Artifacts: []contracts.WorkflowArtifact{
			{ID: "art-1", RunID: "run-completed", Name: "report", Kind: contracts.WorkflowArtifactText,
				ContentType: workflow.ContentTypeMarkdown, Content: "the report body", Version: 1, Primary: true},
			{ID: "art-2", RunID: "run-completed", Name: "diff", Kind: contracts.WorkflowArtifactText,
				ContentType: workflow.ContentTypeMarkdown, Content: "the diff", Version: 1, Order: 1},
		},
	}
}

func completionApp(t *testing.T, run contracts.WorkflowRun) *App {
	t.Helper()
	app := testApp(t, "default")
	app.palette = design.Palette("gcode-dark", true)
	app.state.WorkflowRuns = []contracts.WorkflowRun{run}
	app.state.Sessions = append(app.state.Sessions,
		contracts.Session{ID: "actor-1", ParentRunID: run.ID, Title: "Reviewer", ProjectID: ""})
	app.state.ModelRequests = []contracts.ModelRequest{{
		ID: "req-1", SessionID: "actor-1",
		Usage: model.Usage{Known: true, OutputKnown: true, Input: 1200, Output: 300},
	}}
	return app
}

func completionTester(app *App) *ui.Tester {
	return ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(8)).Children(func() {
			app.workflowCompletionCard(app.state.WorkflowRuns[0], 720)
		})
	}, 900, 900)
}

func TestWorkflowCompletionCardShowsPreviewIndexAndFacts(t *testing.T) {
	app := completionApp(t, completionRun(contracts.WorkflowStatusCompleted))
	tt := completionTester(app)
	tt.Frame()
	for _, text := range []string{
		"Workflow completed", "Review the change", "2 delivered",
		"report", "the report body", "Deliveries", "diff",
		"Duration", "1m 35s", "Tokens", "1500", "Instances", "1", "Phases entered", "1",
	} {
		if !tt.HasText(text) {
			t.Fatalf("completion card missing %q: %v", text, tt.Texts())
		}
	}
}

func TestWorkflowCompletionHeaderKeepsNameAtNarrowLargeFont(t *testing.T) {
	const width = 360
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			a := completionApp(t, completionRun(contracts.WorkflowStatusCompleted))
			a.palette = design.Palette("gcode-"+mode, mode == "dark")
			view := ui.NewTester(func() {
				c := ui.Current()
				theme := a.palette.UI()
				theme.FontSize = 20
				c.SetTheme(theme)
				// TODO(mygo 1.0): .Background(a.palette.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(a.palette.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				c.Root().Style(s.Background(a.palette.Background), s.TextColor(a.palette.Text))
				a.workflowCompletionCard(a.state.WorkflowRuns[0], 720)
			}, width, 720)
			captureFrostEvidence(t, view, "workflow-completion-"+mode+"-font-20-width-360")
			for _, label := range []string{"Workflow completed", "Review the change", "2 delivered", "Open run details"} {
				bounds, ok := view.Find(label)
				if !ok || bounds.W <= 0 || bounds.X < 0 || bounds.X+bounds.W > width {
					t.Fatalf("narrow completion header lost %q: %+v", label, bounds)
				}
			}
		})
	}
}

// 完成卡只服务成功的运行：失败和停止都没有卡，不伪造交付。
func TestWorkflowCompletionCardNeedsASuccessfulRun(t *testing.T) {
	for _, status := range []string{contracts.WorkflowStatusErrored, contracts.WorkflowStatusStopped, contracts.WorkflowStatusRunning} {
		app := completionApp(t, completionRun(status))
		tt := completionTester(app)
		tt.Frame()
		if tt.HasText("Workflow completed") {
			t.Fatalf("a %q run has no completion card: %v", status, tt.Texts())
		}
	}
}

// 没有交付的运行也没有卡：没有东西可交付时，没什么可展示的。
func TestWorkflowCompletionCardWithoutDeliveryShowsFacts(t *testing.T) {
	run := completionRun(contracts.WorkflowStatusCompleted)
	run.Artifacts = nil
	app := completionApp(t, run)
	tt := completionTester(app)
	tt.Frame()
	if !tt.HasText("Workflow completed") || tt.HasText("Deliveries") {
		t.Fatalf("expected completion facts without a delivery list: %v", tt.Texts())
	}
}

// 未知的统计显示 —，不拿 0 冒充。
func TestWorkflowCompletionCardKeepsUnknownFactsUnknown(t *testing.T) {
	run := completionRun(contracts.WorkflowStatusCompleted)
	run.FinishedAt = nil
	for i := range run.Phases {
		run.Phases[i].EnteredAt = nil
	}
	run.Actors = nil
	app := completionApp(t, run)
	app.state.ModelRequests = nil
	tt := completionTester(app)
	tt.Frame()
	if tt.HasText("0") {
		t.Fatalf("unknown facts must not read as zero: %v", tt.Texts())
	}
	dashes := 0
	for _, text := range tt.Texts() {
		if text == "—" {
			dashes++
		}
	}
	if dashes < 4 {
		t.Fatalf("every unknown fact shows a dash, got %d: %v", dashes, tt.Texts())
	}
}

func TestWorkflowCompletionCardShowsKnownZeroDuration(t *testing.T) {
	run := completionRun(contracts.WorkflowStatusCompleted)
	run.FinishedAt = &run.StartedAt
	tt := completionTester(completionApp(t, run))
	if !tt.HasText("0s") {
		t.Fatalf("known zero duration is missing: %v", tt.Texts())
	}
}

// 多个交付、没有显式主产物时只画索引，不伪造一张预览。
func TestWorkflowCompletionCardWithoutPrimaryShowsTheIndexOnly(t *testing.T) {
	run := completionRun(contracts.WorkflowStatusCompleted)
	run.Artifacts = []contracts.WorkflowArtifact{
		{ID: "art-1", RunID: run.ID, Name: "report", Kind: contracts.WorkflowArtifactText,
			ContentType: workflow.ContentTypeMarkdown, Content: "the report body", Version: 1},
		{ID: "art-2", RunID: run.ID, Name: "diff", Kind: contracts.WorkflowArtifactText,
			ContentType: workflow.ContentTypeMarkdown, Content: "the diff", Version: 1, Order: 1},
	}
	app := completionApp(t, run)
	tt := completionTester(app)
	tt.Frame()
	if tt.HasText("the report body") {
		t.Fatalf("no primary means no preview: %v", tt.Texts())
	}
	for _, text := range []string{"Deliveries", "report", "diff"} {
		if !tt.HasText(text) {
			t.Fatalf("the index holds every delivery, missing %q: %v", text, tt.Texts())
		}
	}
}

func TestWorkflowCompletionCardFollowsFinishedResultReply(t *testing.T) {
	workflowRun := completionRun(contracts.WorkflowStatusCompleted)
	app := completionApp(t, workflowRun)
	app.state.Runs = append(app.state.Runs, contracts.Run{
		ID: "result-turn", SessionID: workflowRun.SessionID, Status: contracts.RunStatusRunning,
		RequestID: contracts.WorkflowResultRequestID(workflowRun.ID),
	})
	reply := contracts.Message{ID: "result-reply", SessionID: workflowRun.SessionID, TurnID: "result-turn", Streaming: true}
	finished := ui.NewSignal(false)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(8)).Children(func() {
			app.workflowRunCards("reply-1", 720)
			ui.DynamicOn(finished.Get, func(done bool) {
				message := reply
				message.Streaming = !done
				app.workflowCompletionCards(message, 720)
			})
		})
	}, 900, 1200)
	tt.Frame()
	if tt.HasText("Workflow completed") {
		t.Fatal("completion was drawn before the result reply finished")
	}
	app.state.Runs[len(app.state.Runs)-1].Status = contracts.RunStatusCompleted
	finished.Set(true)
	tt.Frame()
	completion, ok := tt.Find("Workflow completed")
	run, hasRun := tt.Find("Completed")
	if !ok || !hasRun || completion.Y <= run.Y {
		t.Fatalf("completion should follow the original run card: %v", tt.Texts())
	}
}

// 一条不带完成卡的消息不因此多出空位。
func TestWorkflowCompletionCardsDrawNothingWithoutRuns(t *testing.T) {
	app := completionApp(t, completionRun(contracts.WorkflowStatusErrored))
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { app.workflowCompletionCards(contracts.Message{ID: "reply-1"}, 720) })
	}, 900, 400)
	tt.Frame()
	for _, text := range tt.Texts() {
		if text == "Workflow completed" || text == "Deliveries" {
			t.Fatalf("a failed run leaves no completion card: %v", tt.Texts())
		}
	}
}

func TestWorkflowCompletionMarkdownStaysInsidePreview(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{360, 900} {
			run := completionRun(contracts.WorkflowStatusCompleted)
			run.Artifacts[0].Content = "## Report heading\n\n" +
				strings.Repeat("Report detail.\n\n", 13)
			app := completionApp(t, run)
			app.palette = design.Palette("gcode", dark)
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(app.palette.UI())
				app.prepareTranscriptMarkdown()
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					app.workflowCompletionCard(run, 720)
					ui.Text("Next conversation message")
				})
			}, float32(width), 850)
			if !tt.HasText("Report heading") || !tt.HasText("Next conversation message") || !tt.HasText("Deliveries") {
				t.Fatalf("missing card or adjacent content at width %d, dark=%t", width, dark)
			}
			before := bytes.Clone(tt.Image().Pix)
			run.Artifacts[0].Content += "## End of long report"
			tt.Frame()
			if !bytes.Equal(before, tt.Image().Pix) {
				t.Fatalf("hidden report tail changed the rendered frame at width %d, dark=%t", width, dark)
			}
		}
	}
}
