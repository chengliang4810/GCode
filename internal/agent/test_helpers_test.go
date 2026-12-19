package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/model"
)

func newAgentTestClient() *model.Client {
	client := model.NewClient()
	retry := model.DefaultRetryPolicy()
	retry.Wait = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
	client.RetryPolicy = &retry
	return client
}

type chatStep struct {
	reply    string
	calls    []model.Call
	contains []string
	inspect  func(string)
	status   int
}

func chatService(t *testing.T, steps ...chatStep) *model.Gateway {
	t.Helper()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := int(requests.Add(1)) - 1
		if i >= len(steps) {
			http.Error(w, "unexpected request", 400)
			return
		}
		step := steps[i]
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if !json.Valid(raw) {
			t.Error("invalid chat request")
		}
		for _, wanted := range step.contains {
			if !strings.Contains(string(raw), wanted) {
				t.Errorf("request %d omitted %q", i, wanted)
			}
		}
		if step.inspect != nil {
			step.inspect(string(raw))
		}
		if step.status != 0 {
			w.WriteHeader(step.status)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		delta := map[string]any{"content": step.reply}
		reason := "stop"
		if len(step.calls) > 0 {
			parts := make([]map[string]any, len(step.calls))
			for j, c := range step.calls {
				parts[j] = map[string]any{"index": j, "id": c.ID, "type": "function", "function": map[string]string{"name": c.Name, "arguments": c.Arguments}}
			}
			delta = map[string]any{"tool_calls": parts}
			reason = "tool_calls"
		}
		event, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": delta, "finish_reason": reason}}})
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", event)
	}))
	t.Cleanup(func() {
		server.Close()
		if n := int(requests.Load()); n != len(steps) {
			t.Errorf("chat requests=%d want %d", n, len(steps))
		}
	})
	p := model.Provider{ID: "chat", Name: "Chat", Protocol: model.Chat, BaseURL: server.URL, Models: []model.Model{{ID: "m"}}}
	client, err := newAgentTestClient().Bind(p, p.Models[0])
	if err != nil {
		t.Fatal(err)
	}
	return client
}
