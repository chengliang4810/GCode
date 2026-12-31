package hostkit

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/i18n"
	"gcode/internal/model"
	"gcode/internal/remote"
	"gcode/internal/storage"
)

func TestWatchIdleAndReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		check := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		disk, err := storage.Open(storage.Options{Home: t.TempDir()})
		check(err)
		core, err := host.Open(host.Options{Storage: disk})
		check(err)
		defer core.Close()
		check(core.CreateSession(t.Context(), contracts.CreateSession{Name: "first"}))
		check(core.CreateSession(t.Context(), contracts.CreateSession{Name: "second"}))
		devices, err := remote.OpenDevices(t.TempDir())
		check(err)
		code, _, err := devices.BootstrapCode()
		check(err)
		device, token, err := devices.Pair(code, "phone")
		check(err)
		handler, err := (remote.Server{Core: core, Devices: devices}).Handler()
		check(err)
		server := httptest.NewTestServer(t, handler)
		transport := server.Client().Transport.(*http.Transport)
		client, err := remote.NewClientVia("https://example.com", token, transport.DialTLSContext)
		check(err)
		ctx, cancel := context.WithCancel(t.Context())
		phone := &Client{client: client, ctx: ctx, cancel: cancel}
		defer phone.Close()
		list := nextView(t, phone, phone.Watch(""))
		if len(list.Sessions) != 2 || !list.CanManageMemory {
			t.Fatal("missing sessions or admin grant")
		}
		id := list.Sessions[0].ID
		version := phone.Watch(id)
		if v := nextView(t, phone, version); v.SessionID != id || v.Offline {
			t.Fatal("missing selected session")
		}
		select {
		case <-phone.updates:
			t.Fatal("unexpected idle frame")
		case <-time.After(16 * time.Second):
		}
		server.CloseClientConnections()
		if v := nextView(t, phone, version); !v.Offline || v.SessionID != id || len(v.Sessions) != 2 {
			t.Fatal("disconnection lost the last view")
		}
		title := "changed offline"
		check(core.UpdateSession(t.Context(), contracts.UpdateSession{ID: id, Title: &title}))
		if v := nextView(t, phone, version); v.Offline || v.SessionID != id || len(v.Sessions) != 2 || v.Sessions[0].Title != title || !v.CanManageMemory {
			t.Fatalf("stale reconnect: %+v", v)
		}
		for _, title := range []string{"unread", "latest"} {
			check(phone.Rename(id, title))
			synctest.Sleep(50 * time.Millisecond)
		}
		if v := nextView(t, phone, version); len(v.Sessions) != 2 || v.Sessions[0].Title != "latest" {
			t.Fatal("slow reader missed the latest frame")
		}
		waiting := make(chan string, 1)
		go func() { waiting <- phone.Next(version) }()
		synctest.Wait()
		work := nextView(t, phone, phone.WatchWork())
		if <-waiting != "" || work.Memory == nil || !work.CanManageMemory || work.SessionID != "" {
			t.Fatal("new watch did not replace the blocked session watch")
		}
		check(devices.Revoke(device.ID))
		version = phone.Watch(id)
		var v view
		check(json.Unmarshal([]byte(phone.Next(version)), &v))
		if v.Error == "" || phone.Next(version) != "" {
			t.Fatal("revoked watch did not end with an error frame")
		}
	})
}

func TestWatchToolDuration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		call := contracts.ToolCall{ID: "call", Name: "shell", Status: "running", StartedAt: start}
		state := contracts.Snapshot{
			Sessions: []contracts.Session{{ID: "active", Status: contracts.Working}, {ID: "other", Status: contracts.Working}},
			Messages: map[string][]contracts.Message{
				"active": {{ID: "m", Role: "assistant", Streaming: true, Blocks: []contracts.Block{
					{ID: "start", Kind: "tool", Tool: &call},
					{ID: "note", Kind: "text", Text: "progress"},
				}}},
				"other": {{ID: "n", Role: "assistant", Streaming: true, Blocks: []contracts.Block{
					{Kind: "tool", Tool: &contracts.ToolCall{Name: "read", Status: "running"}},
					{Kind: "tool", Tool: &contracts.ToolCall{Name: "request_user_input", StartedAt: start, Status: "running"}},
					{Kind: "reasoning", Text: "thinking", StartedAt: start},
				}}},
			},
		}
		for _, id := range []string{"", "other"} {
			if _, live := project(state, id, hostauth.Control, false, false); live {
				t.Fatalf("unexpected clock for %q", id)
			}
		}
		check := func(wantLive bool, duration string) {
			t.Helper()
			raw, live := project(state, "active", hostauth.Read, false, false)
			var v view
			if err := json.Unmarshal([]byte(raw), &v); err != nil {
				t.Fatal(err)
			}
			if live != wantLive || len(v.Messages) != 2 || len(v.Messages[0].Activity) != 1 || v.Messages[0].Activity[0].Duration != duration {
				t.Fatalf("live=%v messages=%+v, want live=%v duration=%q", live, v.Messages, wantLive, duration)
			}
		}
		check(true, "")
		call.StartedAt = start.Add(-time.Second)
		check(true, i18n.Duration("zh", 1000))
		end := time.Now()
		done := call
		done.Status, done.FinishedAt = "completed", &end
		m := &state.Messages["active"][0]
		m.Blocks = append(m.Blocks, contracts.Block{ID: "end", Kind: "tool", Tool: &done})
		check(false, i18n.Duration("zh", 1000))
	})
}

func TestWatchRunningToolTicksUntilSettled(t *testing.T) {
	releaseTool, finishReply := make(chan struct{}), make(chan struct{})
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/page" {
			select {
			case <-r.Context().Done():
			case <-releaseTool:
				fmt.Fprint(w, "page content")
			}
			return
		}
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		select {
		case <-releaseTool:
			select {
			case <-r.Context().Done():
			case <-finishReply:
				fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"done"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
			}
		default:
			args, _ := json.Marshal(`{"url":"http://` + r.Host + `/page"}`)
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"fetch","function":{"name":"web_fetch","arguments":%s}}]},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n", args)
		}
	}))
	t.Cleanup(provider.Close)
	core, phone := mobileHost(t, func(h http.Handler) http.Handler { return h })
	cfg := model.Provider{ID: "test", Name: "Test", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "chat"}}}
	if err := core.SaveProvider(t.Context(), contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: cfg}}); err != nil {
		t.Fatal(err)
	}
	if err := core.CreateSession(t.Context(), contracts.CreateSession{Name: "fetch"}); err != nil {
		t.Fatal(err)
	}
	id := nextView(t, phone, phone.Watch("")).Sessions[0].ID
	version := phone.Watch(id)
	nextView(t, phone, version)
	if err := core.SendMessage(t.Context(), contracts.SendMessage{SessionID: id, ModelID: "test/chat", Text: "read page"}); err != nil {
		t.Fatal(err)
	}
	waitTool := func(status string, session contracts.SessionStatus) view {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			frame := nextView(t, phone, version)
			if frame.SessionID != id || len(frame.Sessions) != 1 {
				t.Fatal("watch lost its session")
			}
			if frame.Sessions[0].Status == string(session) && len(frame.Messages) >= 2 && len(frame.Messages[1].Activity) == 1 {
				step := frame.Messages[1].Activity[0]
				if step.Status == status && step.Duration != "" {
					return frame
				}
			}
		}
		t.Fatalf("no timed %s tool in %s session", status, session)
		return view{}
	}
	waitTool("running", contracts.Working)
	version = phone.Watch(id)
	waitTool("running", contracts.Working)
	close(releaseTool)
	settled := waitTool("done", contracts.Working)
	close(finishReply)
	final := waitTool("done", contracts.Idle)
	if final.Messages[1].Activity[0].Duration != settled.Messages[1].Activity[0].Duration || len(final.Alerts) != 1 || final.Alerts[0].SessionID != id {
		t.Fatal("final frame lost the settled duration or completion alert")
	}
}
