package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestInterruptedMessageReplacement(t *testing.T) {
	t.Run("stopped", func(t *testing.T) { testMessageReplacement(t, false) })
	t.Run("failed", func(t *testing.T) { testMessageReplacement(t, true) })
}

func testMessageReplacement(t *testing.T, fail bool) {
	started := make(chan struct{})
	release := make(chan struct{})
	replacement := make(chan string, 1)
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		if strings.Contains(string(body), "ORIGINAL_INPUT") {
			select {
			case <-started:
				replacement <- string(body)
			default:
				close(started)
				select {
				case <-r.Context().Done():
				case <-release:
					http.Error(w, "fixture failure", http.StatusBadRequest)
				}
				return
			}
		} else {
			replacement <- string(body)
		}
		goalResponse(w, model.Chat, "New reply.", nil, true)
	}))
	ctx := context.Background()
	execute := func(command contracts.Command) {
		t.Helper()
		if err := core.Execute(ctx, command); err != nil {
			t.Fatal(err)
		}
	}
	original := importCleanupAttachment(t, core)
	execute(contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{
		Text: "ORIGINAL_INPUT", RequestID: "first", Attachments: []contracts.Attachment{original},
		Annotations: []contracts.Annotation{{Title: "original annotation"}},
	}})
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("original request did not start")
	}
	state, _ := core.Snapshot(ctx)
	sid := state.Sessions[0].ID
	state, _ = core.Snapshot(ctx, sid)
	old := state.Messages[sid][0].ID
	edit := contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{
		SessionID: sid, ReplaceMessageID: old, Text: "EDITED_INPUT", RequestID: "replacement",
	}}
	edit.Send.Annotations = []contracts.Annotation{{Title: "request annotation"}}
	var replacementAttachment contracts.Attachment
	if fail {
		replacementAttachment = importCleanupAttachment(t, core)
		edit.Send.Attachments = []contracts.Attachment{replacementAttachment}
	}
	if err := core.Execute(ctx, edit); err == nil {
		t.Fatal("accepted replacement while running")
	}
	if fail {
		close(release)
		state = waitIdle(t, core, sid)
		if state.Sessions[0].Status != contracts.Errored {
			t.Fatalf("expected failed turn, got %s", state.Sessions[0].Status)
		}
	} else {
		execute(contracts.Command{Kind: "message.stop", SessionID: sid})
		waitSideChatSession(t, core, sid, contracts.Idle)
	}
	state, _ = core.Snapshot(ctx, sid)
	if i := contracts.EditableTurnMessage(state.Sessions[0], state.Messages[sid], state.Runs); i < 0 || state.Messages[sid][i].ID != old {
		t.Fatalf("missing stopped anchor: session=%+v runs=%+v messages=%+v", state.Sessions[0], state.Runs, state.Messages[sid])
	}
	empty := edit.Clone()
	empty.Send.Text = ""
	empty.Send.Attachments = []contracts.Attachment{}
	if err := core.Execute(ctx, empty); err == nil {
		t.Fatal("accepted empty replacement")
	}
	state, _ = core.Snapshot(ctx, sid)
	if state.Messages[sid][0].ID != old {
		t.Fatal("invalid replacement removed the original")
	}
	execute(edit)
	execute(edit)
	state = waitIdle(t, core, sid)
	users := 0
	for _, msg := range state.Messages[sid] {
		if msg.TurnID == state.Runs[0].ID {
			t.Fatal("stopped reply is still in the transcript")
		}
		if msg.Role == "user" {
			users++
			if msg.ID == old || msg.Blocks[0].Text != "EDITED_INPUT" {
				t.Fatalf("wrong user message: %+v", msg)
			}
			var attachments, annotations []string
			for _, block := range msg.Blocks {
				if block.Attachment != nil {
					attachments = append(attachments, block.Attachment.ID)
				}
				if block.Annotation != nil {
					annotations = append(annotations, block.Annotation.Title)
				}
			}
			if strings.Join(attachments, ",") != replacementAttachment.ID || strings.Join(annotations, ",") != "original annotation" {
				t.Fatalf("unexpected replacement attachments %v or annotations %v", attachments, annotations)
			}
		}
	}
	if users != 1 || len(state.Runs) != 2 {
		t.Fatalf("replacement duplicated the turn: users=%d runs=%d", users, len(state.Runs))
	}
	select {
	case body := <-replacement:
		if strings.Contains(body, "ORIGINAL_INPUT") || !strings.Contains(body, "EDITED_INPUT") {
			t.Fatal("provider context did not replace the original input")
		}
	default:
		t.Fatal("replacement never reached the model")
	}
}

func TestCompletedHistoricalMessageReplacement(t *testing.T) {
	requests := make(chan string, 4)
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		requests <- string(body)
		goalResponse(w, model.Chat, "Fixture reply.", nil, true)
	}))
	ctx := t.Context()
	send := func(req contracts.SendRequest) {
		t.Helper()
		if err := core.Execute(ctx, contracts.Command{Kind: "message.send", Send: &req}); err != nil {
			t.Fatal(err)
		}
	}
	send(contracts.SendRequest{Text: "KEEP_INPUT", RequestID: "keep"})
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sid := state.Sessions[0].ID
	waitIdle(t, core, sid)
	send(contracts.SendRequest{SessionID: sid, Text: "CHANGE_INPUT", RequestID: "change"})
	state = waitIdle(t, core, sid)
	var target string
	for _, message := range state.Messages[sid] {
		if message.RequestID == "change" && message.Role == "user" {
			target = message.ID
		}
	}
	if target == "" {
		t.Fatal("missing historical message")
	}
	send(contracts.SendRequest{SessionID: sid, Text: "LATER_INPUT", RequestID: "later"})
	waitIdle(t, core, sid)
	send(contracts.SendRequest{SessionID: sid, Text: "REVISED_INPUT", RequestID: "replace", ReplaceMessageID: target})
	state = waitIdle(t, core, sid)

	var users []string
	for _, message := range state.Messages[sid] {
		if message.Role == "user" {
			users = append(users, contracts.MessageText(message))
		}
	}
	if got := strings.Join(users, ","); got != "KEEP_INPUT,REVISED_INPUT" {
		t.Fatalf("visible inputs = %s", got)
	}
	for range 3 {
		select {
		case <-requests:
		default:
			t.Fatal("missing original model request")
		}
	}
	select {
	case body := <-requests:
		if !strings.Contains(body, "KEEP_INPUT") || !strings.Contains(body, "REVISED_INPUT") ||
			strings.Contains(body, "CHANGE_INPUT") || strings.Contains(body, "LATER_INPUT") {
			t.Fatalf("incorrect replacement request: %s", body)
		}
	default:
		t.Fatal("replacement did not reach the model")
	}
}
