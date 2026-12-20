package testenv

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func DelayedTitle(t *testing.T) (string, func()) {
	t.Helper()
	ready := make(chan struct{})
	release := sync.OnceFunc(func() { close(ready) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		text, input, output := "Complete.", 100, 20
		if bytes.Contains(body, []byte("Create a concise conversation title")) {
			select {
			case <-r.Context().Done():
				return
			case <-ready:
			}
			text, input, output = "Updated title", 10, 2
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":%d,\"completion_tokens\":%d}}\n\ndata: [DONE]\n\n", text, input, output)
	}))
	t.Cleanup(server.Close)
	t.Cleanup(release)
	return server.URL, release
}
