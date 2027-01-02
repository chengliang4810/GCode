package hostkit

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
	"gcode/internal/model"
	"gcode/internal/projection"
	"gcode/internal/remote/wire"
)

func TestWatchShowsReplyBeforeCompletionAndAfterResubscribe(t *testing.T) {
	ctx := t.Context()
	pieces := make(chan string, 4)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		for {
			select {
			case <-r.Context().Done():
				return
			case part, ok := <-pieces:
				if !ok {
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
					return
				}
				data, _ := json.Marshal(part)
				fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", data)
				w.(http.Flusher).Flush()
			}
		}
	}))
	t.Cleanup(provider.Close)
	core, phone := mobileHost(t, func(h http.Handler) http.Handler { return h })
	cfg := model.Provider{ID: "local", Name: "Local", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "chat"}}}
	if err := core.SaveProvider(ctx, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: cfg}}); err != nil {
		t.Fatal(err)
	}
	if err := core.CreateSession(ctx, contracts.CreateSession{Name: "read"}); err != nil {
		t.Fatal(err)
	}
	id := nextView(t, phone, phone.Watch("")).Sessions[0].ID
	version := phone.Watch(id)
	nextView(t, phone, version)
	if err := core.SendMessage(ctx, contracts.SendMessage{SessionID: id, ModelID: "local/chat", Text: "start"}); err != nil {
		t.Fatal(err)
	}
	waitText := func(want string, working bool) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			frame := nextView(t, phone, version)
			if frame.SessionID != id || len(frame.Sessions) != 1 {
				t.Fatal("lost active session")
			}
			var text string
			for _, item := range frame.Messages {
				if item.Role == "assistant" {
					text += item.Text
				}
			}
			if !strings.HasPrefix(want, text) {
				t.Fatalf("unexpected reply %q, want prefix of %q", text, want)
			}
			row := frame.Sessions[0]
			if text == want && (working && row.RunID != "" && row.Status == string(contracts.Working) || !working && row.RunID == "" && row.Status == string(contracts.Idle)) {
				return
			}
		}
		t.Fatalf("no projection of %q (working=%t)", want, working)
	}
	first := "正在读取项目中的启动记录…"
	pieces <- first
	waitText(first, true)
	version = phone.Watch(id)
	waitText(first, true)
	pieces <- "\n第二段"
	pieces <- "\n\n最后一段"
	full := first + "\n第二段\n\n最后一段"
	waitText(full, true)
	close(pieces)
	waitText(full, false)
}

func TestLiveReplyTracksItsOwnRevisionAndRetry(t *testing.T) {
	const id = "chat"
	assistant := contracts.Message{SessionID: id, TurnID: "run", Role: "assistant", ID: "m", Streaming: true, Blocks: []contracts.Block{{Kind: "text", Text: "首段"}}}
	initial := contracts.Snapshot{Revision: 8, Messages: map[string][]contracts.Message{id: {assistant}}, Runs: []contracts.Run{{ID: "run", SessionID: id, Status: contracts.RunStatusRunning}}}
	var watch watchProjection
	apply := func(e contracts.Event) {
		t.Helper()
		if _, err := watch.apply(id, e); err != nil {
			t.Fatal(err)
		}
	}
	apply(contracts.Event{Snapshot: &initial, Revision: 8})
	settings := projection.SelectSections(contracts.Snapshot{Revision: 10}, []contracts.Domain{contracts.DomainSettings}, []string{id})
	apply(contracts.Event{Update: settings, Revision: 10})
	part := contracts.Event{Kind: contracts.EventMessageDelta, SessionID: id, RunID: "run", MessageID: "m", Revision: 9, BlockKind: "text", Text: "续"}
	apply(part)
	assertText := func(want string) {
		t.Helper()
		got := watch.snapshot().Messages[id]
		if len(got) != 1 || contracts.MessageText(got[0]) != want {
			t.Fatalf("projected %v, want %q", got, want)
		}
		if assistant.Blocks[0].Text != "首段" {
			t.Fatal("mutated snapshot")
		}
	}
	assertText("首段续")
	apply(part)
	for _, field := range []string{"message", "session", "run", "kind"} {
		bad := part
		bad.Revision = 11
		switch field {
		case "session":
			bad.SessionID = "other"
		case "run":
			bad.RunID = "other"
		case "message":
			bad.MessageID = "other"
		case "kind":
			bad.BlockKind = "tool"
		}
		apply(bad)
	}
	assertText("首段续")
	reset := assistant.Clone()
	reset.Blocks = nil
	apply(contracts.Event{Kind: contracts.EventMessageChanged, SessionID: id, RunID: "run", Revision: 12, Message: &reset})
	apply(part)
	part.Revision, part.BlockKind, part.Text, part.DeltaAt = 13, "reasoning", "隐藏", time.Unix(20, 0)
	apply(part)
	part.Revision, part.BlockKind, part.Text, part.DeltaAt = 14, "text", "替换", time.Unix(22, 0)
	apply(part)
	assertText("替换")
	if len(watch.reply.message.Blocks) != 2 || watch.reply.message.Blocks[0].Text != "隐藏" || watch.reply.message.Blocks[0].FinishedAt != part.DeltaAt || len(reset.Blocks) != 0 {
		t.Fatal("reasoning or retry alias")
	}
}

func TestWatchWaitsForRecoverySnapshotBeforeReplayingText(t *testing.T) {
	const id = "chat"
	start := contracts.Snapshot{
		Revision: 8,
		Messages: map[string][]contracts.Message{id: {{SessionID: id, TurnID: "old", ID: "old-text", Role: "assistant", Streaming: true, Blocks: []contracts.Block{{Kind: "text", Text: "前"}}}}},
		Runs:     []contracts.Run{{ID: "old", SessionID: id, Status: contracts.RunStatusRunning}},
	}
	var watch watchProjection
	accept := func(e contracts.Event, wantRefresh bool) {
		t.Helper()
		if changed, err := watch.apply(id, e); err != nil || changed != wantRefresh {
			t.Fatalf("event %v: refresh=%v, want %v, error=%v", e.Kind, changed, wantRefresh, err)
		}
	}
	accept(contracts.Event{Snapshot: &start, Revision: 8}, true)
	accept(contracts.Event{Kind: contracts.EventConnectionDisconnected}, true)
	accept(contracts.Event{Kind: contracts.EventConnectionConnected}, false)
	accept(contracts.Event{Kind: contracts.EventMessageChanged, SessionID: id, RunID: "old", Revision: 9}, false)
	part := contracts.Event{Kind: contracts.EventMessageDelta, SessionID: id, RunID: "old", MessageID: "old-text", Revision: 10, BlockKind: "text", Text: "前"}
	accept(part, false)
	if !watch.offline || contracts.MessageText(watch.snapshot().Messages[id][0]) != "前" {
		t.Fatal("incomplete replay duplicated a delta or enabled controls for the old run")
	}
	recovered := contracts.CloneSnapshot(start)
	recovered.Revision = 14
	recovered.Runs[0].ID = "new"
	msg := &recovered.Messages[id][0]
	msg.TurnID, msg.ID, msg.Blocks[0].Text = "new", "new-text", "新"
	accept(contracts.Event{Snapshot: &recovered, Revision: 14}, true)
	accept(part, false)
	if watch.offline || contracts.ActiveRunID(watch.snapshot(), id) != "new" || contracts.MessageText(watch.snapshot().Messages[id][0]) != "新" {
		t.Fatal("recovery did not expose exactly the new run's body and controls")
	}
}

func TestWatchSkipsUnrelatedMessageFrames(t *testing.T) {
	const id = "chat"
	var watch watchProjection
	message := contracts.Message{SessionID: "other", TurnID: "run", ID: "m", Role: "assistant", Streaming: true}
	changed := contracts.Event{Kind: contracts.EventMessageChanged, SessionID: "other", RunID: "run", Message: &message, Revision: 9}
	part := contracts.Event{Kind: contracts.EventMessageDelta, SessionID: "other", RunID: "run", MessageID: "m", Revision: 10, BlockKind: "text", Text: "乙"}
	for _, scope := range []string{id, ""} {
		for _, e := range []contracts.Event{changed, part} {
			if refresh, err := watch.apply(scope, e); err != nil || refresh {
				t.Errorf("scope %q, event %v: refresh=%v, error=%v", scope, e.Kind, refresh, err)
			}
		}
	}
	message.SessionID, changed.SessionID, part.SessionID = id, id, id
	for _, e := range []contracts.Event{changed, part} {
		if refresh, err := watch.apply(id, e); err != nil || !refresh {
			t.Fatalf("selected message %v did not request refresh: %v", e.Kind, err)
		}
	}
	if refresh, err := watch.apply(id, part); err != nil || refresh {
		t.Fatal("duplicate delta refreshed the transcript")
	}
}

func TestWatchTracksMessageDomainAcrossSessions(t *testing.T) {
	const id = "chat"
	base := contracts.Snapshot{
		Revision: 15,
		Messages: map[string][]contracts.Message{id: {{SessionID: id, TurnID: "run", ID: "m", Role: "assistant", Streaming: true, Blocks: []contracts.Block{{Kind: "text", Text: "首段"}}}}},
		Runs:     []contracts.Run{{ID: "run", SessionID: id, Status: contracts.RunStatusRunning}},
	}
	watch := watchProjection{base: base}
	apply := func(e contracts.Event, want string) {
		t.Helper()
		if _, err := watch.apply(id, e); err != nil {
			t.Fatal(err)
		}
		if got := contracts.MessageText(watch.snapshot().Messages[id][0]); got != want {
			t.Fatalf("after r%d got %q, want %q", e.Revision, got, want)
		}
	}
	part := contracts.Event{Kind: contracts.EventMessageDelta, SessionID: id, RunID: "run", MessageID: "m", Revision: 17, BlockKind: "text", Text: "续"}
	apply(part, "首段续")
	// B 的队列消息也能替换 A 的消息域。该域已经含有 A 的增量，只追加尚未覆盖的部分。
	next := contracts.CloneSnapshot(base)
	next.Revision = 18
	next.Messages[id][0].Blocks[0].Text = "首段续"
	update := projection.SelectSections(next, []contracts.Domain{contracts.DomainMessages}, []string{id})
	apply(contracts.Event{Update: update, SessionID: "other", Revision: 18}, "首段续")
	apply(part, "首段续")
	part.Revision, part.Text = 19, "尾"
	apply(part, "首段续尾")
	if contracts.MessageText(update.State.Messages[id][0]) != "首段续" || contracts.MessageText(base.Messages[id][0]) != "首段" {
		t.Fatal("rendering modified a borrowed snapshot")
	}
}

func TestWatchMessageEntryPatchInvalidatesOnlyTheUpdatedReply(t *testing.T) {
	const id = "chat"
	assistant := contracts.Message{ID: "tail", SessionID: id, Role: "assistant", TurnID: "run", Streaming: true,
		Blocks: []contracts.Block{{ID: "reply", Kind: "text", Text: "A"}}}
	base := contracts.Snapshot{
		Revision: 1,
		Runs:     []contracts.Run{{ID: "run", SessionID: id, Status: contracts.RunStatusRunning}},
		Messages: map[string][]contracts.Message{id: {
			{ID: "input", Role: "user", Blocks: []contracts.Block{{ID: "prompt", Kind: "text", Text: "继续"}}},
			assistant,
		}},
	}
	state := watchProjection{base: base}
	check := func(e contracts.Event, want string) {
		t.Helper()
		if changed, err := state.apply(id, e); err != nil || !changed {
			t.Fatalf("revision %d: changed=%v, err=%v", e.Revision, changed, err)
		}
		frame, _ := state.frame(id, hostauth.Control, false)
		var got view
		if err := json.Unmarshal([]byte(frame), &got); err != nil {
			t.Fatal(err)
		}
		if want == "" {
			if len(got.Messages) != 1 || got.Messages[0].Role != "user" {
				t.Fatalf("deleted reply was restored: %+v", got.Messages)
			}
		} else if len(got.Messages) != 2 || got.Messages[1].Text != want {
			t.Fatalf("revision %d: messages=%+v, want reply %q", e.Revision, got.Messages, want)
		}
	}
	patch := func(revision uint64, ops ...wire.PatchOp) contracts.Event {
		return contracts.Event{Revision: revision, Update: &wire.PatchSet{Revision: revision, Ops: ops}}
	}
	delta := contracts.Event{Kind: contracts.EventMessageDelta, Revision: 2, SessionID: id, RunID: "run",
		MessageID: "tail", BlockKind: "text", Text: "B"}
	check(delta, "AB")
	check(patch(3,
		wire.PatchOp{Domain: contracts.DomainMessages, Op: wire.PatchOpUpsertMessage, SessionID: id, ID: "input",
			Value: json.RawMessage(`{"id":"input","role":"user","blocks":[{"kind":"text","text":"修订"}]}`)},
		wire.PatchOp{Domain: contracts.DomainMessages, Op: wire.PatchOpRemoveMessage, SessionID: "other", ID: "tail"},
	), "AB")
	replacement := assistant.Clone()
	replacement.Blocks[0].Text = "新"
	value, err := json.Marshal(replacement)
	if err != nil {
		t.Fatal(err)
	}
	check(patch(4, wire.PatchOp{Domain: contracts.DomainMessages, Op: wire.PatchOpUpsertMessage,
		SessionID: id, ID: "tail", Value: value}), "新")
	if changed, err := state.apply(id, delta); err != nil || changed {
		t.Fatalf("replayed delta changed replacement: %v", err)
	}
	delta.Revision, delta.Text = 5, "尾"
	check(delta, "新尾")
	check(patch(6, wire.PatchOp{Domain: contracts.DomainMessages, Op: wire.PatchOpRemoveMessage,
		SessionID: id, ID: "tail"}), "")
	if base.Messages[id][1].Blocks[0].Text != "A" {
		t.Fatal("changed a borrowed snapshot")
	}
}

func TestWatchStreamMatchesFullProjection(t *testing.T) {
	const id = "chat"
	base := contracts.Snapshot{
		Revision: 1,
		Sessions: []contracts.Session{{ID: id, Status: contracts.Working}},
		Runs:     []contracts.Run{{ID: "run", SessionID: id, Status: contracts.RunStatusRunning}},
		Queue:    []contracts.QueuedMessage{{SessionID: id, ID: "queued", Text: "下一条"}},
		Messages: map[string][]contracts.Message{id: {
			{ID: "old", Role: "assistant", Blocks: []contracts.Block{{ID: "a", Kind: "text", Text: "旧回复"}}},
			{ID: "input", Role: "user", Blocks: []contracts.Block{{ID: "b", Kind: "text", Text: "继续"}}},
			{ID: "first", SessionID: id, Role: "assistant", TurnID: "run", Blocks: []contracts.Block{{ID: "c", Kind: "text", Text: "前段"}}},
			{ID: "live", SessionID: id, Role: "assistant", TurnID: "run", Streaming: true, Blocks: []contracts.Block{{ID: "d", Kind: "text", Text: "尾段"}}},
		}},
	}
	state := watchProjection{base: base}
	check := func(event contracts.Event) {
		t.Helper()
		if changed, err := state.apply(id, event); err != nil || !changed {
			t.Fatalf("event %v: changed=%v err=%v", event.Kind, changed, err)
		}
		for _, scope := range []hostauth.Scope{hostauth.Control, hostauth.Read} {
			want, tick := project(state.snapshot(), id, scope, state.offline, false)
			got, live := state.frame(id, scope, false)
			if got != want || live != tick {
				t.Fatalf("projection mismatch at revision %d for %s\n%s\n%s", event.Revision, scope, got, want)
			}
		}
	}
	part := contracts.Event{
		Kind: contracts.EventMessageDelta, SessionID: id, RunID: "run",
		MessageID: "live", BlockKind: "text", Text: "<继续>",
	}
	for part.Revision = 2; part.Revision < 200; part.Revision++ {
		check(part)
	}
	if len(state.history) != 2 || base.Messages[id][3].Blocks[0].Text != "尾段" {
		t.Fatal("cached a live continuation or modified the original history")
	}
	next := contracts.CloneSnapshot(base)
	next.Revision = 200
	next.Settings.General.CompactMode = true
	next.Messages[id][0].Blocks[0].Text = "已修订"
	check(contracts.Event{Revision: next.Revision, Snapshot: &next})
	part.Revision++
	check(part)
	check(contracts.Event{Kind: contracts.EventConnectionDisconnected})
	if state.history != nil {
		t.Fatal("retained stream rows after disconnect")
	}
}
