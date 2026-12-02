package model

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"gcode/internal/appinfo"
)

// Providers see whichever User-Agent reaches them, so every outbound model
// request has to announce GCode instead of Go's default client name.
func TestModelRequestsAnnounceApplicationIdentity(t *testing.T) {
	var listed, streamed string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			listed = r.Header.Get("User-Agent")
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data":[{"id":"model"}]}`)
			return
		}
		streamed = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)

	client := newTestClient()
	provider := Provider{ID: "test", Name: "Test", Protocol: Chat, BaseURL: server.URL, APIKey: "test-secret", Models: []Model{{ID: "model"}}}
	if _, err := client.ListModels(t.Context(), provider); err != nil {
		t.Fatal(err)
	}
	gateway, err := client.Bind(provider, provider.Models[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gateway.Stream(t.Context(), Request{History: []Message{{Role: "user", Text: "test"}}}, nil); err != nil {
		t.Fatal(err)
	}
	for name, sent := range map[string]string{"model list": listed, "stream": streamed} {
		if sent != appinfo.UserAgent {
			t.Errorf("%s request announced %q, want %q", name, sent, appinfo.UserAgent)
		}
	}
}
