package desktop

import (
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestSubagentFooterStopFollowsSessionStatus(t *testing.T) {
	a := testApp(t, "transcript")
	a.selectSession("chat-0")
	child := sideSession(t, a, "showcase-agent")
	index := slices.IndexFunc(a.state.Sessions, func(session contracts.Session) bool { return session.ID == child.ID })
	a.state.Sessions[index].SubagentType = "Explore"
	a.state.Sessions[index].Status = contracts.Idle
	a.workspace.OpenSession(child.ID)
	tt := ui.NewTester(a.View, 1600, 1000)
	label := "Stop response in " + child.Title
	for _, status := range []contracts.SessionStatus{contracts.Idle, contracts.Working, contracts.AwaitingInput, contracts.Idle} {
		snapshot := a.state
		snapshot.Revision++
		snapshot.Sessions = slices.Clone(snapshot.Sessions)
		snapshot.Sessions[index].Status = status
		a.apply(snapshot)
		tt.Frame()
		if _, found := tt.Find(label); found != (status != contracts.Idle) {
			t.Fatalf("stop button visibility = %t for child status %s", found, status)
		}
	}
}

func TestSubagentSideTranscriptIsReadOnlyAndPreservesMainDraft(t *testing.T) {
	app := testApp(t, "transcript")
	app.selectSession("chat-0")
	app.draft = "Keep the central draft"
	var child contracts.Session
	for i := range app.state.Sessions {
		if app.state.Sessions[i].ID == "showcase-agent" {
			app.state.Sessions[i].SubagentType = "Explore"
			app.state.Sessions[i].ModelID = "user/model"
			app.state.Sessions[i].ReasoningLevel = "Max"
			child = app.state.Sessions[i]
		}
	}
	if child.ID == "" {
		t.Fatal("missing child fixture")
	}
	app.state.Messages["chat-0"] = []contracts.Message{{ID: "parent", SessionID: "chat-0", Role: "assistant", Blocks: []contracts.Block{
		{ID: "child", Kind: "subagent", Subagent: &contracts.Subagent{ID: "child", SessionID: child.ID, Name: "Schema reviewer", Status: "completed"}},
	}}}
	if app.state.Metrics == nil {
		app.state.Metrics = make(map[string]contracts.ConversationMetrics)
	}
	app.state.Metrics[child.ID] = contracts.ConversationMetrics{
		Own:   contracts.ExecutionMetrics{Totals: contracts.ModelRequestTotals{Requests: 1, Input: 47}},
		Total: contracts.ExecutionMetrics{Totals: contracts.ModelRequestTotals{Requests: 2, Input: 99}},
	}
	stabilizeFixtureSnapshot(t, app, child.ID)
	app.workspace.Update(app.state)
	tt := ui.NewTester(app.View, 1320, 880)
	if err := tt.Click("Open agent: Schema reviewer"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	if !tt.HasText("47 Token") || tt.HasText("99 Token") {
		t.Fatalf("child footer did not show its own usage: %v", tt.Texts())
	}
	for _, label := range []string{"Message to " + child.Title, "Send message to " + child.Title, "Attach files to " + child.Title} {
		if _, ok := tt.Find(label); ok {
			t.Fatalf("read-only child exposed %q", label)
		}
	}
	if !tt.HasText("The fixture uses schemaVersion 1") || !tt.HasText("user/model") || !tt.HasText("Max") || app.sessionID != "chat-0" || app.draft != "Keep the central draft" {
		t.Fatal("child transcript did not preserve the actual transcript and main draft")
	}
	state := app.sideComposer(child.ID)
	state.Draft = "Do not send this"
	if app.sendSideMessage(child, state, state.Draft) || state.Pending != nil || state.Draft != "Do not send this" {
		t.Fatal("direct side send bypassed read-only child protection")
	}
	app.dismissSideComposer(child.ID)
	tt.Frame()
	app.workspace.OpenSession(child.ID)
	tt.Frame()
	if _, ok := tt.Find("Message to " + child.Title); ok {
		t.Fatal("reopening a child restored its composer")
	}
}

func TestSubagentPromptWidensWithWorkspace(t *testing.T) {
	app := testApp(t, "transcript")
	app.selectSession("chat-0")
	child := sideSession(t, app, "showcase-agent")
	for i := range app.state.Sessions {
		if app.state.Sessions[i].ID == child.ID {
			app.state.Sessions[i].SubagentType = "Explore"
		}
	}
	prompt := strings.TrimSpace(strings.Repeat("Check the fixture fields independently. ", 24))
	app.state.Messages[child.ID] = []contracts.Message{{ID: "agent-prompt", SessionID: child.ID, Role: "user", Blocks: []contracts.Block{
		{ID: "prompt", Kind: "text", Text: prompt},
	}}}
	stabilizeFixtureSnapshot(t, app, child.ID)
	app.workspace.Update(app.state)
	app.workspace.OpenSession(child.ID)
	app.right = true
	tt := ui.NewTester(app.View, 1320, 880)
	position := func() float32 {
		t.Helper()
		bounds, ok := tt.Find("Expand message")
		if !ok {
			t.Fatal("missing agent prompt disclosure")
		}
		return bounds.X
	}
	docked := position()
	if err := tt.Click("Expand workspace"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	if expanded := position(); docked-expanded < 200 {
		t.Fatalf("long prompt did not use the additional workspace width: docked x=%v expanded x=%v", docked, expanded)
	}
}
