//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

func openDeliveryApp(t *testing.T, endpoint, behavior string, compact bool) (*nativeApp, string, string) {
	t.Helper()
	binary, artifacts := testPaths(t)
	data := filepath.Join(artifacts, "data")
	core := openProfile(t, data)
	configureChat(t, core, endpoint)
	settings := executionSettings(t, core)
	settings.General.ActiveTurnSendBehavior = behavior
	settings.General.CompactMode = compact
	settings.Appearance.ReduceMotion = true
	execute(t, core, contracts.UpdateSettings{Settings: &settings})
	execute(t, core, contracts.CreateSession{Name: "Execution"})
	sessionID := snapshot(t, core).Sessions[0].ID
	modelID := "local/assistant"
	execute(t, core, contracts.UpdateSession{ID: sessionID, ModelID: &modelID})
	closeProfile(t, core)
	app := startAppReady(t, binary, artifacts, "execution", data, "back-to-conversations", "--local", "--language", "en", "--appearance", "dark", "--width", "1080", "--height", "820")
	app.act("back-to-conversations", "press", "")
	app.act("sidebar-session:"+sessionID, "press", "")
	return app, data, sessionID
}

func submitInput(t *testing.T, app *nativeApp, text, label string) {
	t.Helper()
	app.act("input", "setValue", text)
	app.await(label, func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		button, err := tree.findKey("send")
		if err != nil {
			return err
		}
		if button.Label != label || slices.Contains(button.States, "disabled") {
			return fmt.Errorf("action = %q %v", button.Label, button.States)
		}
		return nil
	})
	app.act("send", "press", "")
}

func TestDesktopLocalQueueAndSteering(t *testing.T) {
	const (
		start     = "Review current changes"
		original  = "Check dependencies"
		edited    = "Check dependency licenses"
		second    = "Verify command arguments"
		discarded = "Remove this follow-up"
		steering  = "Include staged changes"
	)
	gate := make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	var mu sync.Mutex
	var inputs []string
	endpoint := chatEndpoint(t, func(text string) string {
		mu.Lock()
		inputs = append(inputs, text)
		initial := len(inputs) == 1
		mu.Unlock()
		if initial {
			select {
			case <-gate:
			case <-t.Context().Done():
			case <-time.After(2 * time.Minute):
				t.Error("first model request was not released")
			}
		}
		return "Result for " + text
	})
	defer release()
	app, data, id := openDeliveryApp(t, endpoint, contracts.DeliveryFollowUp, false)
	submitInput(t, app, start, "Send message")
	app.await("model started", func() error {
		mu.Lock()
		defer mu.Unlock()
		if !slices.Equal(inputs, []string{start}) {
			return fmt.Errorf("model requests: %q", inputs)
		}
		return nil
	})
	queue := func(want ...string) []contracts.QueuedMessage {
		t.Helper()
		var items []contracts.QueuedMessage
		app.await("queue order", func() error {
			state, err := readCommittedSnapshot(data)
			if err != nil {
				return err
			}
			items = state.Queue
			var got []string
			for _, item := range items {
				if item.SessionID != id || item.Delivery != contracts.DeliveryFollowUp {
					return fmt.Errorf("unexpected delivery: %+v", item)
				}
				got = append(got, item.Text)
			}
			if !slices.Equal(got, want) {
				return fmt.Errorf("queue: got %q, want %q", got, want)
			}
			return nil
		})
		return items
	}
	toQueue := []string{original, second, discarded, steering}
	var rows []contracts.QueuedMessage
	for i, text := range toQueue {
		submitInput(t, app, text, "Queue for the next turn")
		rows = queue(toQueue[:i+1]...)
		app.waitKey("queue-edit:" + rows[i].ID)
	}
	app.act("queue-edit:"+rows[0].ID, "press", "")
	app.act("queue-editor-text", "setValue", edited)
	app.capture("edit-follow-up")
	app.act("queue-editor-save", "press", "")
	queue(edited, second, discarded, steering)
	app.act("queue-remove:"+rows[2].ID, "press", "")
	queue(edited, second, steering)
	app.await("edited row visible and deleted row removed", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		if !activityTreeContains(tree, edited) || activityTreeContains(tree, discarded) {
			return fmt.Errorf("queue did not refresh")
		}
		return nil
	})
	from := app.waitKey("queue-edit:" + rows[0].ID).Bounds
	to := app.waitKey("queue-edit:" + rows[1].ID).Bounds
	x, y, end := from.X-80, from.Y+from.Height/2, to.Y+to.Height*.85
	if err := app.client.call("input", map[string]any{"events": []map[string]any{
		{"type": "pointerMove", "x": x, "y": y},
		{"type": "pointerDown", "x": x, "y": y},
		{"type": "pointerMove", "x": x, "y": end},
	}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := app.client.call("input", map[string]any{"events": []map[string]any{{"type": "pointerUp", "x": x, "y": end}}}, nil); err != nil {
		t.Fatal(err)
	}
	queue(second, edited, steering)
	app.capture("reordered")
	app.act("queue-steer:"+rows[3].ID, "press", "")
	app.await("one row becomes steering", func() error {
		state, err := readCommittedSnapshot(data)
		if err != nil {
			return err
		}
		for _, row := range state.Queue {
			if row.ID == rows[3].ID && row.Delivery == contracts.DeliverySteer {
				return nil
			}
		}
		return fmt.Errorf("waiting for steering")
	})
	release()
	want := []string{start, steering, second, edited}
	app.await("steering followed by two distinct turns", func() error {
		state, err := readCommittedSnapshot(data)
		if err != nil {
			return err
		}
		if len(state.Sessions) != 1 || state.Sessions[0].LastOutcome != "completed" || state.Sessions[0].Status != contracts.Idle || len(state.Queue) > 0 {
			return fmt.Errorf("waiting for queued turns to settle")
		}
		var users []string
		for _, m := range state.Messages[id] {
			if m.Role != "user" || len(m.Blocks) == 0 {
				continue
			}
			users = append(users, m.Blocks[0].Text)
			if m.Blocks[0].Text == steering && (m.TurnID == "" || m.ID != rows[3].ID) {
				return fmt.Errorf("lost steering identity %+v", m)
			}
		}
		if !slices.Equal(users, want) || len(state.Runs) != 3 {
			return fmt.Errorf("user messages %q across %d runs", users, len(state.Runs))
		}
		return nil
	})
	mu.Lock()
	got := slices.Clone(inputs)
	mu.Unlock()
	if !slices.Equal(got, want) {
		t.Fatalf("model received %q, want %q", got, want)
	}
	app.capture("queue-finished")
	app.stop()
}

func TestDesktopPausedQueueRelease(t *testing.T) {
	gate := make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	var mu sync.Mutex
	var inputs []string
	endpoint := chatEndpoint(t, func(text string) string {
		mu.Lock()
		inputs = append(inputs, text)
		first := len(inputs) == 1
		mu.Unlock()
		if first {
			select {
			case <-gate:
			case <-t.Context().Done():
			case <-time.After(2 * time.Minute):
				t.Error("first request did not stop")
			}
		}
		return "Result for " + text
	})
	defer release()
	app, data, id := openDeliveryApp(t, endpoint, contracts.DeliveryFollowUp, false)
	submitInput(t, app, "A", "Send message")
	app.await("first model request", func() error {
		mu.Lock()
		defer mu.Unlock()
		if !slices.Equal(inputs, []string{"A"}) {
			return fmt.Errorf("requests=%q", inputs)
		}
		return nil
	})
	awaitState := func(n int, paused bool, want ...string) []contracts.QueuedMessage {
		t.Helper()
		var rows []contracts.QueuedMessage
		app.await("committed queue and run state", func() error {
			state, err := readCommittedSnapshot(data)
			if err != nil {
				return err
			}
			i := state.SessionIndex(id)
			if i < 0 || len(state.Runs) != n || (state.Sessions[i].QueuePauseID != "") != paused ||
				(paused || n > 1) && state.Sessions[i].Status != contracts.Idle {
				return fmt.Errorf("expected %d runs and pause=%t", n, paused)
			}
			rows = state.Queue
			var got []string
			for _, row := range rows {
				got = append(got, row.Text)
			}
			if !slices.Equal(got, want) {
				return fmt.Errorf("rows=%q want %q", got, want)
			}
			return nil
		})
		return rows
	}
	submitInput(t, app, "B", "Queue for the next turn")
	awaitState(1, false, "B")
	submitInput(t, app, "D", "Queue for the next turn")
	awaitState(1, false, "B", "D")
	submitInput(t, app, "", "Stop response")
	rows := awaitState(1, true, "B", "D")
	release()
	app.waitKey("queue-resume:" + id)
	app.capture("stopped-and-paused")
	submitInput(t, app, "C", "Send message")
	awaitState(2, true, "B", "D")
	app.act("queue-run:"+rows[1].ID, "press", "")
	awaitState(3, true, "B")
	app.capture("selected-one")
	app.act("queue-resume:"+id, "press", "")
	awaitState(4, false)
	mu.Lock()
	got := slices.Clone(inputs)
	mu.Unlock()
	if !slices.Equal(got, []string{"A", "C", "D", "B"}) {
		t.Fatalf("delivery order=%q", got)
	}
	app.capture("resumed")
	app.stop()
}

func TestDesktopLocalBackgroundNotifications(t *testing.T) {
	for _, compact := range []bool{false, true} {
		t.Run(fmt.Sprintf("compact=%t", compact), func(t *testing.T) { checkBackgroundNotifications(t, compact) })
	}
}

func checkBackgroundNotifications(t *testing.T, compact bool) {
	const (
		request     = "Check the service and inspect the changes"
		task        = "Review the modified files"
		report      = "review-in-progress-792"
		shellResult = "service-response-4398"
		agentResult = "review-complete-3918"
	)
	var calls, shellCalls, childCalls atomic.Int32
	shell, child := make(chan struct{}), make(chan struct{})
	started, proceed := make(chan struct{}), make(chan struct{})
	requestReport := sync.OnceFunc(func() { close(proceed) })
	finishShell := sync.OnceFunc(func() { close(shell) })
	finishChild := sync.OnceFunc(func() { close(child) })
	wait := func(r *http.Request, gate <-chan struct{}) bool {
		select {
		case <-gate:
			return true
		case <-r.Context().Done():
			return false
		case <-time.After(90 * time.Second):
			t.Error("background task never released")
			return false
		}
	}
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		shellCalls.Add(1)
		if wait(r, shell) {
			fmt.Fprintln(w, shellResult)
		}
	}))
	defer service.Close()
	command := "curl -fsS " + service.URL
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var body struct {
			Messages []struct {
				Role    string
				Content json.RawMessage
			}
		}
		if err := json.Unmarshal(raw, &body); err != nil || len(body.Messages) == 0 {
			http.Error(w, "missing messages", http.StatusBadRequest)
			return
		}
		send := func(delta map[string]any, reason string) {
			data, err := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": delta, "finish_reason": reason}}})
			if err != nil {
				t.Error(err)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", data)
		}
		reply := func(s string) { send(map[string]any{"content": s}, "stop") }
		call := func(tool string, args map[string]any) {
			if tool == "shell" || tool == "subagent" {
				args["run_in_background"] = true
			}
			encoded, err := json.Marshal(args)
			if err != nil {
				t.Error(err)
				return
			}
			id := "invoke-" + tool
			if tool == "send_message" && args["to"] == nil {
				id = "invoke-report-progress"
			}
			send(map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": id, "function": map[string]any{"name": tool, "arguments": string(encoded)}}}}, "tool_calls")
		}
		for _, msg := range body.Messages {
			if msg.Role != "user" || !strings.Contains(string(msg.Content), task) {
				continue
			}
			switch childCalls.Add(1) {
			case 1:
				close(started)
				if wait(r, proceed) {
					reply("Review started.")
				}
			case 2:
				if !strings.Contains(string(raw), "Report the first finding") {
					t.Error("child did not receive the coordinator message")
				}
				call("send_message", map[string]any{"summary": "First finding", "message": report})
			case 3:
				if wait(r, child) {
					reply(agentResult)
				}
			default:
				t.Error("extra worker request")
				http.Error(w, "unexpected request", http.StatusBadRequest)
			}
			return
		}
		switch calls.Add(1) {
		case 1:
			call("shell", map[string]any{"command": command, "description": "Check service"})
		case 2:
			if !strings.Contains(string(raw), "Running in background: task_") {
				t.Error("missing shell task id")
			}
			call("subagent", map[string]any{"agent": "Explore", "task": task})
		case 3:
			var content string
			_ = json.Unmarshal(body.Messages[len(body.Messages)-1].Content, &content)
			_, after, ok := strings.Cut(content, "Background subagent started. child_session_id: ")
			if !ok || len(strings.Fields(after)) == 0 {
				t.Error("missing child session id")
				reply("Agent unavailable")
				return
			}
			if wait(r, started) {
				call("send_message", map[string]any{"to": strings.Fields(after)[0], "summary": "Ask for progress", "message": "Report the first finding"})
			}
		case 4:
			if !strings.Contains(string(raw), "Message queued") {
				t.Error("coordinator could not contact child")
			}
			reply("Two checks started.")
		case 5:
			if strings.Count(string(raw), shellResult) != 1 || !strings.Contains(string(raw), "Background command task_") || strings.Contains(string(raw), agentResult) {
				t.Error("unexpected command notification")
			}
			reply("Service check finished.")
		case 6:
			if strings.Count(string(raw), report) != 1 || strings.Contains(string(raw), agentResult) {
				t.Error("incorrect progress notification")
			}
			reply("Review in progress.")
		case 7:
			if strings.Count(string(raw), agentResult) != 1 || !strings.Contains(string(raw), "Background subagent result:") {
				t.Error("unexpected subagent notification")
			}
			reply("Both checks finished.")
		default:
			t.Error("extra parent request")
			http.Error(w, "unexpected request", http.StatusBadRequest)
		}
	}))
	defer provider.Close()
	defer finishChild()
	defer requestReport()
	defer finishShell()
	app, data, id := openDeliveryApp(t, provider.URL, contracts.DeliverySteer, compact)
	submitInput(t, app, request, "Send message")
	var childID string
	awaitTurn := func(text string, turns int) {
		t.Helper()
		expandRequested := false
		app.await(text, func() error {
			state, err := readCommittedSnapshot(data)
			if err != nil {
				return err
			}
			wantChild := int32(1)
			if turns >= 3 {
				wantChild = 3
			}
			pending := slices.ContainsFunc(state.Queue, func(q contracts.QueuedMessage) bool {
				return turns >= 3 || q.Source != contracts.QueueCoordinator
			})
			if shellCalls.Load() != 1 || childCalls.Load() != wantChild || calls.Load() != int32(turns+3) || len(state.Sessions) != 2 || len(state.Runs) != turns+1 || pending {
				return fmt.Errorf("shell=%d child=%d parent=%d sessions=%d turns=%d queued=%d", shellCalls.Load(), childCalls.Load(), calls.Load(), len(state.Sessions), len(state.Runs), len(state.Queue))
			}
			for _, run := range state.Runs {
				if (run.SessionID == id || turns == 4) && run.Status != contracts.RunStatusCompleted {
					return fmt.Errorf("run %s is %s", run.ID, run.Status)
				}
			}
			want, label := "running", "Running"
			if turns == 4 {
				want, label = "completed", "Completed"
			}
			users, agents := 0, 0
			var groupID, itemID string
			for _, msg := range state.Messages[id] {
				for _, b := range msg.Blocks {
					if a := b.Subagent; a != nil {
						agents++
						childID = a.SessionID
						if a.Status != want || want == "completed" && a.Summary != agentResult {
							return fmt.Errorf("persisted agent = %+v", a)
						}
					}
					if tool := b.Tool; tool != nil && tool.Name == "send_message" {
						if tool.TaskID != childID || tool.Status != "completed" {
							return fmt.Errorf("coordinator message to %q is %q, want completed delivery to %q", tool.TaskID, tool.Status, childID)
						}
						groupID = msg.ID + ":activity:" + b.ID
						itemID = groupID + ":" + b.ID
					}
				}
				if msg.Role == "user" {
					users++
				}
			}
			if users != 1 || agents != 1 {
				return fmt.Errorf("%d user messages and %d agents after one submission", users, agents)
			}
			if groupID == "" {
				return fmt.Errorf("missing persisted coordinator message tool")
			}
			tree, err := app.client.tree()
			if err != nil {
				return err
			}
			if !activityTreeContains(tree, text) {
				return fmt.Errorf("main conversation has not rendered %q", text)
			}
			toggle := "activity-toggle:" + groupID
			group, err := tree.findKey(toggle)
			if err != nil {
				return err
			}
			if !slices.Contains(group.States, "expanded") {
				if turns == 1 && !expandRequested {
					app.act(toggle, "press", "")
					expandRequested = true
				}
				return fmt.Errorf("coordinator message group %q is collapsed", groupID)
			}
			item, err := tree.findKey("activity-item-toggle:" + itemID)
			if err != nil {
				return err
			}
			const wantLabel = "Message agent: Ask for progress"
			if item.Label != wantLabel {
				return fmt.Errorf("coordinator message label = %q, want %q", item.Label, wantLabel)
			}
			node, err := tree.findKey("transcript-agent:" + childID)
			if err != nil {
				return err
			}
			if node.Label != "Open agent: Explore ("+label+")" {
				return fmt.Errorf("transcript agent reads %q, want %q", node.Label, label)
			}
			return nil
		})
	}
	awaitTurn("Two checks started.", 1)
	tree, err := app.client.tree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tree.findKey("session-info-branch-changes"); err != nil {
		app.act("titlebar-session-info", "press", "")
	}
	active := "session-agent:" + childID
	first := app.waitKey(active)
	app.await("running child elapsed", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		now, err := tree.findKey(active)
		if err != nil {
			return err
		}
		if now.Value == first.Value || !strings.HasSuffix(now.Value, "s") {
			return fmt.Errorf("elapsed %q, initially %q", now.Value, first.Value)
		}
		return nil
	})
	app.capture("waiting-for-tasks")
	finishShell()
	awaitTurn("Service check finished.", 2)
	requestReport()
	awaitTurn("Review in progress.", 3)
	app.capture("progress-received")
	finishChild()
	awaitTurn("Both checks finished.", 4)
	app.capture("both-tasks-completed")
	app.act("session-agents-ended:"+id, "press", "")
	ended := app.waitKey("directory-agent:" + childID)
	state, err := readCommittedSnapshot(data)
	if err != nil {
		t.Fatal(err)
	}
	idx := slices.IndexFunc(state.Runs, func(run contracts.Run) bool { return run.SessionID == childID && run.FinishedAt != nil })
	if idx < 0 {
		t.Fatal("child run missing")
	}
	run := state.Runs[idx]
	want := i18n.Duration(i18n.English, run.FinishedAt.Sub(run.StartedAt).Milliseconds())
	if ended.Value != want {
		t.Fatalf("agent elapsed %q; want %q", ended.Value, want)
	}
	app.capture("ended-agent-duration")
	app.stop()
}
