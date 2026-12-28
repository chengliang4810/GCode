package model

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// Include request preparation, serialization and the local HTTP round trip.
// Build the history through the gateway so every continuation belongs to its prefix.
func BenchmarkMessagesToolHistory(b *testing.B) {
	for _, name := range []string{"plain", "thinking"} {
		b.Run(name, func(b *testing.B) {
			var calls atomic.Int32
			text := strings.Repeat("execution detail ", 128)
			var thinking string
			if name == "thinking" {
				thinking = "data: " + `{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"planning","signature":"opaque"}}` + "\n\n"
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				fmt.Fprint(w, thinking)
				fmt.Fprintf(w, "data: "+`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":"%s"}}`+"\n\n", text)
				fmt.Fprintf(w, "data: "+`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"c%d","name":"read","input":{"path":"file"}}}`+"\n\n", calls.Add(1))
				fmt.Fprint(w, "data: "+`{"type":"message_delta","delta":{"stop_reason":"tool_use"}}`+"\n\ndata: "+`{"type":"message_stop"}`+"\n\n")
			}))
			defer server.Close()
			p := Provider{ID: "p", Name: "p", Protocol: Messages, BaseURL: server.URL, Models: []Model{{ID: "model"}}}
			gw, err := NewClient().Bind(p, p.Models[0])
			if err != nil {
				b.Fatal(err)
			}
			req := Request{System: "stable prompt", History: []Message{{Role: "user", Text: "start"}},
				Tools: []Tool{{Name: "read", Description: "Read a file.", Parameters: map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}}}}},
			}
			for range 100 {
				result, err := gw.Stream(b.Context(), req, nil)
				if err != nil {
					b.Fatal(err)
				}
				req.History = append(req.History, result.Message, Message{Role: "tool", CallID: result.Message.Calls[0].ID, Text: text})
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := gw.Stream(b.Context(), req, nil); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
