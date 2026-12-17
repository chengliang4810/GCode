package desktop

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"maps"
	"slices"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/model"
	"gcode/internal/transcript"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// activityLabel 是活动状态行给读屏的名字：会话标题，不是会话编号。
func activityLabel(t *testing.T, a *App, id string) string {
	t.Helper()
	for _, session := range a.state.Sessions {
		if session.ID != id {
			continue
		}
		if session.Title == "" {
			t.Fatalf("fixture conversation %s has no title", id)
		}
		return "Activity status: " + session.Title
	}
	t.Fatalf("missing fixture conversation %s", id)
	return ""
}

func TestWorkingTrailerStaysBelowUserUntilReplyHasContent(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, pane := range []string{"main", "side"} {
			t.Run(appearance+"/"+pane, func(t *testing.T) {
				a := testApp(t, "transcript")
				a.selectSession("chat-0")
				a.state.Settings.Appearance.Mode = appearance
				a.state.Settings.Appearance.ReduceMotion = true
				session, width := a.sessionID, 650
				if pane == "side" {
					session, width = "showcase-agent", 1200
					a.workspace.OpenSession(session)
				}
				for i := range a.state.Sessions {
					if a.state.Sessions[i].ID == session {
						a.state.Sessions[i].Status = contracts.Working
					}
				}
				const prompt = "检查状态行的位置"
				user := contracts.Message{ID: "user", SessionID: session, Role: "user",
					Blocks: []contracts.Block{{ID: "prompt", Kind: "text", Text: prompt}}}
				reply := contracts.Message{ID: "reply", SessionID: session, Role: "assistant", Streaming: true}
				a.state.Messages[session] = []contracts.Message{user}
				tt := ui.NewTester(a.View, float32(width), 600)
				gap := func() float32 {
					t.Helper()
					message, foundMessage := tt.Find(prompt)
					status, foundStatus := tt.Find("Waiting for the model…")
					if !foundMessage || !foundStatus {
						t.Fatalf("prompt or waiting status missing: %v", tt.Texts())
					}
					return status.Y - (message.Y + message.H)
				}
				before := gap()
				a.applyEvent(contracts.Event{Kind: "message.changed", Revision: a.state.Revision + 1, SessionID: session, Message: &reply})
				tt.Frame()
				if after := gap(); after != before {
					t.Fatalf("empty reply changed the waiting gap from %g to %g", before, after)
				}
				a.applyEvent(contracts.Event{Kind: "message.delta", Revision: a.state.Revision + 1, SessionID: session,
					MessageID: reply.ID, BlockKind: "text", Text: "首段可见回复"})
				tt.Advance(time.Second)
				if !tt.HasText("首段可见回复") {
					t.Fatal("the reply stayed hidden after receiving content")
				}
				if tt.HasText("Waiting for the model…") {
					t.Fatal("the waiting status remained under streaming reply text")
				}
				a.applyEvent(contracts.Event{Kind: "message.delta", Revision: a.state.Revision + 1, SessionID: session,
					MessageID: reply.ID, BlockKind: "text", Text: "续段"})
				tt.Advance(time.Second)
				if !tt.HasText("首段可见回复续段") || tt.HasText("Waiting for the model…") {
					t.Fatal("the second delta did not extend the visible reply in place")
				}
			})
		}
	}
}

func TestWorkingTrailerShowsContextCompaction(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			a := testApp(t, "default")
			a.selectSession("chat-0")
			a.state.Settings.Appearance.Mode = appearance
			a.state.Settings.General.Language = "zh-CN"
			for i := range a.state.Sessions {
				if a.state.Sessions[i].ID == "chat-0" {
					a.state.Sessions[i].Status = contracts.Working
				}
			}
			a.state.Runs = []contracts.Run{{ID: "compact", SessionID: "chat-0", Status: runStatusRunning, Compacting: true}}
			tt := ui.NewTester(func() { a.View() }, 650, 600)
			if !tt.HasText("正在压缩上下文") {
				t.Fatal("compaction caption is not visible")
			}
			a.state.Runs[0].Compacting = false
			a.publishTranscriptUpdates()
			tt.Frame()
			if tt.HasText("正在压缩上下文") || !tt.HasText("等待模型响应…") {
				t.Fatal("caption did not return to model waiting")
			}
		})
	}
}

func TestWorkingGroupSharesRetryCompactionAndStoppingStatus(t *testing.T) {
	for _, test := range []struct {
		name, caption string
		retry         *model.RetryStatus
		compacting    bool
		stopping      bool
	}{
		{name: "network", caption: "Waiting for network", retry: &model.RetryStatus{Attempt: 1, Reason: model.RetryWaitingForNetwork}},
		{name: "retry", caption: "Reconnecting... 3/10", retry: &model.RetryStatus{Attempt: 3, MaxRetries: 10, HTTPStatus: 503}},
		{name: "compaction", caption: "Compressing context", compacting: true},
		{name: "stopping", caption: "Stopping…", stopping: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := testApp(t, "default")
			for i := range a.state.Sessions {
				if a.state.Sessions[i].ID == "chat-0" {
					a.state.Sessions[i].Status = contracts.Working
					a.state.Sessions[i].ModelRetry = test.retry
				}
			}
			m := activityFixture()
			m.Streaming, m.Blocks = true, m.Blocks[:1]
			a.state.Messages[m.SessionID] = []contracts.Message{m}
			run := contracts.Run{ID: m.TurnID, SessionID: m.SessionID, Status: runStatusRunning, Compacting: test.compacting}
			if test.stopping {
				run.Status = runStatusStopping
			}
			a.state.Runs = []contracts.Run{run}
			tt := transcriptTester(t, a, &m, 360, 500, false)
			if countExactLabels(tt.Texts(), test.caption) != 1 {
				t.Fatalf("status missing or duplicated: %v", tt.Texts())
			}
			if err := tt.Click(activityLabel(t, a, m.SessionID) + ": " + test.caption); err != nil {
				t.Fatal(err)
			}
			if !tt.HasText("Thought process:") {
				t.Fatal("status stopped acting as the group toggle")
			}
		})
	}
}

func TestWorkingGroupCaptionShimmers(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, reduced := range []bool{false, true} {
			t.Run(fmt.Sprintf("dark=%t/reduced=%t", dark, reduced), func(t *testing.T) {
				a := testApp(t, "default")
				a.palette = design.Palette("rcode", dark)
				a.state.Settings.Appearance.MotionPreference = "full"
				a.state.Settings.Appearance.ReduceMotion = reduced
				m := activityFixture()
				m.Streaming, m.Blocks = true, m.Blocks[:1]
				a.state.Sessions = []contracts.Session{{ID: m.SessionID, Status: contracts.Working}}
				started := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
				a.now = func() time.Time { return started.Add(17 * time.Second) }
				a.state.Runs = []contracts.Run{{ID: m.TurnID, SessionID: m.SessionID, Status: runStatusRunning, Compacting: true, StartedAt: started}}
				tt := ui.NewTester(func() {
					c := ui.Current()
					c.SetTheme(a.palette.UI())
					// TODO(mygo 1.0): .Background(a.palette.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					c.Root().Style(s.Background(a.palette.Background))
					a.configureMotion()
					a.activityGroup(transcriptRow{ID: "group", Activity: m.Blocks}, m, m.SessionID, nil)
				}, 360, 200)
				caption, ok := tt.Find("Compressing context")
				if !ok {
					t.Fatal("missing working group caption")
				}
				elapsed, ok := tt.Find("17s")
				if !ok {
					t.Fatal("missing working group elapsed time")
				}
				pixels := func(bounds ui.Rect) []byte {
					img := tt.Image()
					rect := image.Rect(int(bounds.X)+1, int(bounds.Y), int(bounds.X+bounds.W), int(bounds.Y+bounds.H))
					var crop []byte
					for y := rect.Min.Y; y < rect.Max.Y; y++ {
						left := img.PixOffset(rect.Min.X, y)
						crop = append(crop, img.Pix[left:left+rect.Dx()*4]...)
					}
					return crop
				}
				beforeCaption, beforeElapsed := pixels(caption), pixels(elapsed)
				tt.Advance(170 * time.Millisecond)
				if changed := !bytes.Equal(beforeElapsed, pixels(elapsed)); changed == reduced {
					t.Fatalf("elapsed pixels changed=%t with reduced motion=%t", changed, reduced)
				}
				tt.Advance(680 * time.Millisecond)
				if changed := !bytes.Equal(beforeCaption, pixels(caption)); changed == reduced {
					t.Fatalf("caption pixels changed=%t with reduced motion=%t", changed, reduced)
				}
			})
		}
	}
}

func TestWorkingRetryVisibilityThresholdAndReset(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			a := testApp(t, "default")
			a.selectSession("chat-0")
			a.state.Settings.Appearance.Mode = appearance
			a.state.Settings.Appearance.ReduceMotion = true
			a.state.Settings.General.Language = "zh-CN"
			var index int
			for i := range a.state.Sessions {
				if a.state.Sessions[i].ID == "chat-0" {
					index = i
				}
			}
			session := &a.state.Sessions[index]
			session.Status = contracts.Working
			tt := ui.NewTester(func() { a.View() }, 650, 600)
			session.ModelRetry = &model.RetryStatus{Attempt: 1, Reason: model.RetryWaitingForNetwork}
			a.publishTranscriptUpdates()
			tt.Frame()
			if !tt.HasText("等待网络") {
				t.Fatal("network wait not visible on the first retry")
			}
			for _, attempt := range []int{1, 2, 3, 10} {
				session.ModelRetry = &model.RetryStatus{Attempt: attempt, MaxRetries: 10, HTTPStatus: 503}
				a.publishTranscriptUpdates()
				tt.Frame()
				caption := fmt.Sprintf("重新连接中... %d/10", attempt)
				if tt.HasText(caption) != (attempt >= 3) {
					t.Fatalf("attempt %d has wrong loading status", attempt)
				}
				tt.Advance(2 * time.Second)
				if attempt >= 3 && !tt.HasText(caption) {
					t.Fatal("retry label changed without a new attempt")
				}
			}
			session.ModelRetry = nil
			a.publishTranscriptUpdates()
			tt.Frame()
			if tt.HasText("重新连接中... 10/10") || tt.HasText("等待网络") {
				t.Fatal("successful stream retained retry status")
			}
			session.ModelRetry = &model.RetryStatus{Attempt: 3, MaxRetries: 10}
			session.Status = contracts.Idle
			a.publishTranscriptUpdates()
			tt.Frame()
			if tt.HasText("重新连接中... 3/10") {
				t.Fatal("idle session displayed a stale retry")
			}
		})
	}
}

func TestSideRetryStatusIsIndependent(t *testing.T) {
	a, tt, child := sideViewTester(t)
	snapshot := a.state
	snapshot.Sessions = slices.Clone(snapshot.Sessions)
	snapshot.Revision++
	for i := range snapshot.Sessions {
		session := &snapshot.Sessions[i]
		if session.ID == a.sessionID {
			session.Status = contracts.Working
			session.ModelRetry = &model.RetryStatus{Attempt: 4, MaxRetries: 10}
		}
		if session.ID == child.ID {
			session.Status = contracts.Working
			session.ModelRetry = &model.RetryStatus{Attempt: 8, MaxRetries: 10}
		}
	}
	a.apply(snapshot)
	tt.Frame()
	if !tt.HasText("Reconnecting... 4/10") || !tt.HasText("Reconnecting... 8/10") {
		t.Fatal("main and side chat lost independent retry status")
	}
	snapshot.Sessions = slices.Clone(snapshot.Sessions)
	snapshot.Revision++
	for i := range snapshot.Sessions {
		if snapshot.Sessions[i].ID == child.ID {
			snapshot.Sessions[i].ModelRetry = nil
		}
	}
	a.apply(snapshot)
	tt.Frame()
	if !tt.HasText("Reconnecting... 4/10") || tt.HasText("Reconnecting... 8/10") {
		t.Fatal("settling child retry affected its parent")
	}
}

func TestWorkingTrailerFollowsSessionAndParksAfterCompletion(t *testing.T) {
	a := testApp(t, "default")
	a.selectSession("chat-0")
	started := time.Date(2026, 10, 28, 8, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return started.Add(17 * time.Second) }
	for i := range a.state.Sessions {
		if a.state.Sessions[i].ID == "chat-0" {
			a.state.Sessions[i].Status = contracts.Working
		}
	}
	a.state.Runs = append(a.state.Runs, contracts.Run{ID: "status-test", SessionID: "chat-0", StartedAt: started, Status: "running"})
	builds := 0
	var ctx *ui.Context
	tt := ui.NewTester(func() { ctx = ui.Current(); builds++; a.View() }, 1320, 880)
	label := activityLabel(t, a, "chat-0")
	if !tt.HasText(label) || !tt.HasText("17s") {
		t.Fatal("working indicator was not attached to the transcript tail")
	}
	if _, _, visible := a.workingState("chat-1"); visible {
		t.Fatal("another conversation inherited the active indicator")
	}
	for i := range a.state.Sessions {
		if a.state.Sessions[i].ID == "chat-0" {
			a.state.Sessions[i].Status = contracts.Idle
		}
	}
	ctx.Post(a.publishTranscriptUpdates)
	tt.Frame()
	if tt.HasText(label) {
		t.Fatal("completed run retained a working indicator")
	}
	tt.Advance(time.Second)
	settled := builds
	tt.Advance(3 * time.Second)
	if builds != settled {
		t.Fatal("removed working indicator kept requesting frames")
	}
}

func TestWorkingSendingBridgeAndQueueStayInTheirConversation(t *testing.T) {
	a := testApp(t, "default")
	a.pendingSends = map[string]primaryPendingSend{"chat-0": {RequestID: "pending", StartedAt: a.now()}}
	if word, elapsed, visible := a.workingState("chat-0"); visible || word != "" || elapsed != "" {
		t.Fatal("pending send showed an activity row instead of only its bubble")
	}
	if _, _, visible := a.workingState("chat-1"); visible {
		t.Fatal("pending send crossed conversations")
	}
	a.pendingSends["chat-0"] = primaryPendingSend{RequestID: "queued", Queued: true}
	word, _, _ := a.workingState("chat-0")
	if word != "" {
		t.Fatal("queued send showed a delivery status")
	}
	a.commandFinished(contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{SessionID: "chat-0", RequestID: "older"}}, nil)
	if _, ok := a.pendingSends["chat-0"]; !ok {
		t.Fatal("an old acknowledgment cleared a newer send")
	}
	a.commandFinished(contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{SessionID: "chat-0", RequestID: "queued"}}, nil)
	if _, _, visible := a.workingState("chat-0"); visible {
		t.Fatal("acknowledged idle send retained a bridge")
	}
}

func TestSideWorkingTrailerUsesChildRunAndSettlesWithIt(t *testing.T) {
	a, tt, child := sideViewTester(t)
	started := time.Date(2026, 10, 28, 8, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return started.Add(17 * time.Second) }
	publishRuns := func(childStatus contracts.SessionStatus, runs ...contracts.Run) {
		snapshot := a.state
		snapshot.Revision++
		snapshot.Messages = maps.Clone(snapshot.Messages)
		snapshot.Messages[child.ID] = nil
		snapshot.Sessions = slices.Clone(snapshot.Sessions)
		for i := range snapshot.Sessions {
			switch snapshot.Sessions[i].ID {
			case a.sessionID:
				snapshot.Sessions[i].Status = contracts.Working
			case child.ID:
				snapshot.Sessions[i].Status = childStatus
			}
		}
		snapshot.Runs = runs
		a.apply(snapshot)
		tt.Frame()
	}
	mainRun := contracts.Run{ID: "main-run", SessionID: a.sessionID, StartedAt: started, Status: "running"}
	childRun := contracts.Run{ID: "child-run", SessionID: child.ID, StartedAt: started.Add(6 * time.Second), Status: "running"}
	publishRuns(contracts.Idle, mainRun)
	childLabel := activityLabel(t, a, child.ID)
	if tt.HasText(childLabel) {
		t.Fatal("idle child inherited the central conversation's activity")
	}
	publishRuns(contracts.Working, mainRun, childRun)
	if !tt.HasText(childLabel) || !tt.HasText("11s") {
		t.Fatal("side transcript did not show its own working trailer and timer")
	}
	childRun.Status = "completed"
	publishRuns(contracts.Idle, mainRun, childRun)
	if tt.HasText(childLabel) || !tt.HasText(activityLabel(t, a, a.sessionID)) {
		t.Fatal("settling the child affected the wrong activity trailer")
	}
}

func TestSideWorkingGroupsKeepIndependentStatus(t *testing.T) {
	a, tt, child := sideViewTester(t)
	tt.Close()
	started := time.Date(2026, 11, 27, 8, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return started.Add(17 * time.Second) }
	for i, id := range []string{a.sessionID, child.ID} {
		for j := range a.state.Sessions {
			if a.state.Sessions[j].ID == id {
				a.state.Sessions[j].Status = contracts.Working
			}
		}
		m := contracts.Message{ID: "live-" + id, SessionID: id, TurnID: "run-" + id, Role: "assistant", Streaming: true,
			Blocks: []contracts.Block{{ID: "tool-" + id, Kind: "tool", Tool: &contracts.ToolCall{
				Kind: contracts.ToolExec, Summary: "Inspect " + id, Status: "running",
			}}}}
		a.state.Messages[id] = []contracts.Message{m}
		a.state.Runs = append(a.state.Runs, contracts.Run{ID: m.TurnID, SessionID: id,
			Status: runStatusRunning, StartedAt: started.Add(time.Duration(i*6) * time.Second)})
	}
	a.state.Revision++
	tt = ui.NewTester(a.View, 1600, 1000)
	defer tt.Close()
	tt.Frame()
	for _, id := range []string{a.sessionID, child.ID} {
		if countExactLabels(tt.Texts(), "Inspect "+id+"…") != 1 {
			t.Fatalf("main/side group status missing or duplicated: %v", tt.Texts())
		}
	}
	if !tt.HasText("17s") || !tt.HasText("11s") {
		t.Fatalf("main and side groups lost independent timers: %v", tt.Texts())
	}
}

func TestSidePendingTrailerSurvivesEmptyTranscriptAndStaleAcknowledgment(t *testing.T) {
	for _, test := range []struct {
		name   string
		queued bool
	}{
		{name: "sending"},
		{name: "queued", queued: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, tt, child := sideViewTester(t)
			a.state.Messages[child.ID] = nil
			for i := range a.state.Sessions {
				if a.state.Sessions[i].ID == child.ID {
					a.state.Sessions[i].Status = contracts.Idle
				}
			}
			state := a.sideComposer(child.ID)
			state.Draft = "Keep this draft"
			state.Pending = &sidePendingSend{RequestID: "pending", Draft: state.Draft, Queued: test.queued}
			tt.Frame()
			label := activityLabel(t, a, child.ID)
			if tt.HasText(label) {
				t.Fatal("pending side send showed a delivery status")
			}
			if _, elapsed, _ := a.workingState(child.ID); elapsed != "" {
				t.Fatal("pending side send inherited a previous turn's timer")
			}
			a.commandFinished(contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{SessionID: child.ID, RequestID: "older"}}, nil)
			tt.Frame()
			if state.Pending == nil || state.Pending.RequestID != "pending" {
				t.Fatal("stale acknowledgment dismissed the newer pending send")
			}
			if tt.HasText(label) {
				t.Fatal("stale acknowledgment changed the pending trailer")
			}
			a.commandFinished(contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{SessionID: child.ID, RequestID: "pending"}}, errors.New("Delivery failed"))
			tt.Frame()
			if tt.HasText(label) || state.Draft != "Keep this draft" || !tt.HasText("Delivery failed") {
				t.Fatal("failed side send retained progress or discarded its draft/error")
			}
		})
	}
}

func TestToolPhaseLabelUsesToolActivity(t *testing.T) {
	for _, tt := range []struct {
		tool contracts.ToolCall
		want string
	}{
		{contracts.ToolCall{Kind: contracts.ToolWebSearch, Summary: "Go release notes"}, "Search web Go release notes"},
		{contracts.ToolCall{Kind: contracts.ToolDirectory, Path: "docs"}, "List directory docs"},
		{contracts.ToolCall{Kind: contracts.ToolAgent, Summary: "Review tests"}, "Start agent Review tests"},
		{contracts.ToolCall{Kind: contracts.ToolSearch, Summary: "TODO"}, "Search file contents TODO"},
		{contracts.ToolCall{Kind: contracts.ToolGlob, Summary: "**/*.go"}, "Find files **/*.go"},
		{contracts.ToolCall{Kind: contracts.ToolTodo, Args: `{"todos":[]}`}, "Update todos"},
		{contracts.ToolCall{Kind: contracts.ToolUnknown, Name: "CustomTool"}, "Tool CustomTool"},
	} {
		if got := transcript.ToolPhaseCaption(&tt.tool, nil, "", nil); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.tool.Category(), got, tt.want)
		}
	}
}

func TestToolPhaseLabelReadPath(t *testing.T) {
	for _, tt := range []struct{ root, path, want string }{
		{"/work/project", "/work/project/internal/main.go", "internal/main.go"},
		{"/work/project", "internal/main.go", "internal/main.go"},
		{"/work/project", "/work/project-other/main.go", "/work/project-other/main.go"},
		{"/work/project", "/work/project/../main.go", "/work/project/../main.go"},
		{`C:\work\project`, `C:\work\project\internal\main.go`, "internal/main.go"},
	} {
		tool := contracts.ToolCall{Kind: contracts.ToolReadFile, Path: tt.path}
		if got := transcript.ToolPhaseCaption(&tool, nil, tt.root, nil); got != "Reading "+tt.want {
			t.Errorf("path %q: got %q, want %q", tt.path, got, "Reading "+tt.want)
		}
	}
}

func TestToolPhaseLabelPrefersTheRunDescription(t *testing.T) {
	a := testApp(t, "dispatcher")
	a.selectSession("chat-0")
	started := time.Date(2026, 10, 28, 8, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return started.Add(5 * time.Second) }
	for i := range a.state.Sessions {
		if a.state.Sessions[i].ID == "chat-0" {
			a.state.Sessions[i].Status = contracts.Working
		}
	}
	a.state.Runs = append(a.state.Runs, contracts.Run{ID: "exec-turn", SessionID: "chat-0", StartedAt: started, Status: "running"})
	a.state.Messages["chat-0"] = append(a.state.Messages["chat-0"], contracts.Message{
		ID: "exec-message", SessionID: "chat-0", TurnID: "exec-turn", Role: "assistant",
		Blocks: []contracts.Block{{ID: "exec-block", Kind: "tool", Tool: &contracts.ToolCall{
			ID: "exec-call", Kind: contracts.ToolExec, Name: "Bash", Status: "running", StartedAt: started,
			Command: "go test ./internal/desktop -run TestThing -count=1", Summary: "Run the desktop tests",
		}}},
	})
	tt := ui.NewTester(a.View, 1320, 880)
	if !tt.HasText("Run the desktop tests") || tt.HasText("Running Run the desktop tests") {
		t.Fatal("exec phase did not use the run description without a prefix")
	}
	// The command itself never reaches the caption: a long command line would
	// push the status row past the transcript width.
	if tt.HasText("go test ./internal/desktop") {
		t.Fatal("exec phase leaked the raw command line")
	}
}

func TestWorkingTrailerWaitsOnlyForForegroundSubagent(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			a := testApp(t, "default")
			a.selectSession("chat-0")
			a.state.Settings.Appearance.Mode = appearance
			a.state.Settings.General.Language = "zh-CN"
			for i := range a.state.Sessions {
				if a.state.Sessions[i].ID == "chat-0" {
					a.state.Sessions[i].Status = contracts.Working
				}
			}
			a.state.Runs = []contracts.Run{{ID: "parent-run", SessionID: "chat-0", Status: runStatusRunning}}
			child := &contracts.Subagent{ID: "child", SessionID: "child", Status: "running", Task: "Run delegated work"}
			a.state.Messages["chat-0"] = []contracts.Message{{
				ID: "parent-message", SessionID: "chat-0", TurnID: "parent-run", Role: "assistant",
				Blocks: []contracts.Block{{ID: "child-block", Kind: "subagent", Subagent: child}},
			}}
			tt := ui.NewTester(a.View, 650, 600)
			if !tt.HasText("等待子智能体完成…") || tt.HasText("等待模型响应…") {
				t.Fatal("foreground child did not set the parent wait caption")
			}
			publishChild := func(status string, background bool) {
				snapshot := a.state
				snapshot.Revision++
				snapshot.Messages = maps.Clone(snapshot.Messages)
				message := snapshot.Messages["chat-0"][0].Clone()
				message.Blocks[0].Subagent.Status, message.Blocks[0].Subagent.Background = status, background
				snapshot.Messages["chat-0"] = []contracts.Message{message}
				a.apply(snapshot)
			}
			publishChild("completed", false)
			tt.Frame()
			if tt.HasText("等待子智能体完成…") || !tt.HasText("等待模型响应…") {
				t.Fatal("finished child kept the parent wait caption")
			}
			publishChild("running", true)
			tt.Frame()
			if tt.HasText("等待子智能体完成…") || !tt.HasText("等待模型响应…") {
				t.Fatal("background child set the parent wait caption")
			}
		})
	}
}
