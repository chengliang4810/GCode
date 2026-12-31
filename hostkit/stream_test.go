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
	"gcode/internal/model"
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
	// 传输层可能已经折叠了下一帧的设置更新，但没有折叠当前正文增量。
	mirror := func() contracts.Snapshot {
		state := contracts.CloneSnapshot(initial)
		state.Revision = 10
		return state
	}
	var reply liveReply
	apply := func(e contracts.Event) { reply.apply(id, e, mirror) }
	apply(contracts.Event{Snapshot: &initial, Revision: 8})
	part := contracts.Event{Kind: contracts.EventMessageDelta, SessionID: id, RunID: "run", MessageID: "m", Revision: 9, BlockKind: "text", Text: "续"}
	apply(part)
	assertText := func(want string) {
		t.Helper()
		got := reply.merge(mirror()).Messages[id]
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
	if len(reply.message.Blocks) != 2 || reply.message.Blocks[0].Text != "隐藏" || reply.message.Blocks[0].FinishedAt != part.DeltaAt || len(reset.Blocks) != 0 {
		t.Fatal("reasoning or retry alias")
	}
	apply(contracts.Event{Kind: contracts.EventConnectionDisconnected})
	apply(contracts.Event{Kind: contracts.EventConnectionConnected})
	apply(part)
	assertText("替换")
	apply(contracts.Event{Snapshot: &contracts.Snapshot{Revision: 15}, Revision: 15})
	assertText("首段")
}
