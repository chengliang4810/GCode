package desktop

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestSubagentFooterStopFollowsSessionStatus(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	child := createSideSession(t, a)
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
	var calls atomic.Int32
	app := projectApp(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		switch calls.Add(1) {
		case 1:
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"inspect\",\"function\":{\"name\":\"Agent\",\"arguments\":\"{\\\"description\\\":\\\"Schema reviewer\\\",\\\"prompt\\\":\\\"Check the schema revision\\\",\\\"subagent_type\\\":\\\"Explore\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
		case 2:
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"The schema revision is 1.\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":41,\"completion_tokens\":6,\"total_tokens\":47}}\n\ndata: [DONE]\n\n")
		default:
			completeChat(w, r)
		}
	})
	firstID := app.state.Sessions[0].ID
	app.selectSession(firstID)
	sendDesktopMessage(t, app, firstID, "Delegate a schema review to Explore")
	app.draft = "Keep the central draft"
	var child contracts.Session
	for _, session := range app.state.Sessions {
		if session.ParentSessionID == firstID && session.SubagentType == "Explore" {
			child = session
		}
	}
	if child.ID == "" {
		t.Fatalf("no child after %d requests", calls.Load())
	}
	app.apply(desktopSnapshot(t, app.service, firstID, child.ID))
	tt := ui.NewTester(app.View, 1320, 880)
	if err := tt.Click("Open agent: Explore"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	if !tt.HasText("47 Token") {
		t.Fatalf("child footer did not show its own usage: %v", tt.Texts())
	}
	for _, label := range []string{"Message to " + child.Title, "Send message to " + child.Title, "Attach files to " + child.Title} {
		if _, ok := tt.Find(label); ok {
			t.Fatalf("read-only child exposed %q", label)
		}
	}
	if !tt.HasText("The schema revision is 1.") || !tt.HasText("assistant") || app.sessionID != firstID || app.draft != "Keep the central draft" {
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
	app := testApp(t)
	app.selectSession(app.state.Sessions[0].ID)
	child := createSideSession(t, app)
	for i := range app.state.Sessions {
		if app.state.Sessions[i].ID == child.ID {
			app.state.Sessions[i].SubagentType = "Explore"
		}
	}
	prompt := strings.TrimSpace(strings.Repeat("Check the fixture fields independently. ", 24))
	app.state.Messages[child.ID] = []contracts.Message{{ID: "agent-prompt", SessionID: child.ID, Role: "user", Blocks: []contracts.Block{
		{ID: "prompt", Kind: "text", Text: prompt},
	}}}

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
