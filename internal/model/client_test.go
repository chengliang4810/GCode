package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestGatewayWireCapturePreservesInvalidStreamingEvent(t *testing.T) {
	const raw = "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\ndata: not-json\n\n"
	sent := make(chan []byte, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sent <- body
		fmt.Fprint(w, raw)
	}))
	defer server.Close()
	provider := Provider{ID: "test", Name: "Test", Protocol: Chat, BaseURL: server.URL, APIKey: "test-secret", Models: []Model{{ID: "model"}}}
	gateway, err := newTestClient().Bind(provider, provider.Models[0])
	if err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	if err := os.Chmod(parent, 0700); err != nil {
		t.Fatal(err)
	}
	gateway.WireCaptureDirectory = parent
	_, err = gateway.Stream(t.Context(), Request{History: []Message{{Role: "user", Text: "test"}}}, nil)
	if err == nil || !strings.Contains(err.Error(), "invalid model streaming event") {
		t.Fatalf("expected invalid event, got %v", err)
	}
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected one capture, got %v: %v", entries, err)
	}
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(parent, entries[0].Name(), name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if request := read("request.json"); request != string(<-sent) || strings.Contains(request, "test-secret") {
		t.Fatal("capture differs from sent body or contains authentication")
	}
	if read("response.body") != raw || !strings.Contains(read("metadata.json"), `"responseComplete":true`) {
		t.Fatal("capture lost the original response")
	}
}

func TestGatewayWireCaptureDirectoryRecovery(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "data", "model-wire")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			if err := os.RemoveAll(parent); err != nil {
				t.Error(err)
			}
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"answer\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	provider := Provider{ID: "test", Name: "Test", Protocol: Chat, BaseURL: server.URL, Models: []Model{{ID: "model"}}}
	gateway, err := newTestClient().Bind(provider, provider.Models[0])
	if err != nil {
		t.Fatal(err)
	}
	gateway.WireCaptureDirectory = parent
	stream := func() {
		t.Helper()
		result, err := gateway.Stream(t.Context(), Request{}, nil)
		if err != nil || result.Message.Text != "answer" {
			t.Fatalf("expected successful reply, got %q: %v", result.Message.Text, err)
		}
	}
	stream()
	stream()
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected one rebuilt capture, got %v: %v", entries, err)
	}
	for _, name := range []string{"request.json", "response.body", "metadata.json"} {
		if _, err := os.Stat(filepath.Join(parent, entries[0].Name(), name)); err != nil {
			t.Fatal(err)
		}
	}
	blocked := filepath.Join(filepath.Dir(parent), "blocked")
	if err := os.WriteFile(blocked, nil, 0600); err != nil {
		t.Fatal(err)
	}
	gateway.WireCaptureDirectory = blocked
	stream()
}

func TestGatewayRecordsRequestAndFirstTokenTiming(t *testing.T) {
	for _, output := range []bool{false, true} {
		t.Run(fmt.Sprint(output), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				time.Sleep(30 * time.Millisecond) // prefill before response headers
				w.Header().Set("Content-Type", "text/event-stream")
				content := "{}"
				if output {
					content = `{"content":"timed answer"}`
				}
				fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":%s,\"finish_reason\":\"stop\"}]}\n\n", content)
				w.(http.Flusher).Flush()
				time.Sleep(20 * time.Millisecond)
				fmt.Fprint(w, "data: [DONE]\n\n")
			}))
			defer server.Close()
			provider := Provider{ID: "timing", Name: "Timing", Protocol: Chat, BaseURL: server.URL, Models: []Model{{ID: "model"}}}
			gateway, err := newTestClient().Bind(provider, provider.Models[0])
			if err != nil {
				t.Fatal(err)
			}
			result, err := gateway.Stream(t.Context(), Request{}, nil)
			if err != nil || result.RequestDuration < 40*time.Millisecond || result.FirstTokenObserved != output {
				t.Fatalf("request timing not observed: %+v %v", result, err)
			}
			if output && (result.FirstTokenLatency < 20*time.Millisecond || result.DecodeDuration < 15*time.Millisecond ||
				result.FirstTokenLatency+result.DecodeDuration > result.RequestDuration) {
				t.Fatalf("TTFT includes decode or loses header wait: %+v", result)
			}
			if !output && (result.FirstTokenLatency != 0 || result.DecodeDuration != 0) {
				t.Fatal("empty stream invented first-token timing")
			}
		})
	}
}

func TestGatewayMapsUniformInputToThreeProtocols(t *testing.T) {
	for _, protocol := range []Protocol{Chat, Responses, Messages} {
		t.Run(string(protocol), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}
				encoded, _ := json.Marshal(body)
				for _, value := range []string{"uniform-system", "look at image", "aGVsbG8=", "inspect", "A tool"} {
					if !strings.Contains(string(encoded), value) {
						t.Errorf("uniform content %q missing: %s", value, encoded)
					}
				}
				for _, field := range []string{"Provider", "Protocol", "BaseURL", "APIKey"} {
					if _, exists := body[field]; exists {
						t.Errorf("configuration leaked into model input: %s", field)
					}
				}
				switch protocol {
				case Chat:
					if r.URL.Path != "/custom/v1/chat/completions" ||
						r.Header.Get("Authorization") != "Bearer configured-key" ||
						body["reasoning_effort"] == nil || string(body["max_completion_tokens"]) != "64000" {
						t.Error("chat adapter lost endpoint, credentials or capability mapping")
					}
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
				case Responses:
					if r.URL.Path != "/custom/v1/responses" ||
						r.Header.Get("Authorization") != "Bearer configured-key" ||
						body["reasoning"] == nil || string(body["max_output_tokens"]) != "64000" {
						t.Error("responses adapter lost endpoint, credentials or capability mapping")
					}
					fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"ok\"}]}]}}\n\n")
				case Messages:
					if r.URL.Path != "/custom/v1/messages" ||
						r.Header.Get("x-api-key") != "configured-key" ||
						r.Header.Get("anthropic-version") != "2023-06-01" ||
						body["thinking"] == nil || string(body["max_tokens"]) != "64000" {
						t.Error("messages adapter lost endpoint, credentials or capability mapping")
					}
					fmt.Fprint(w, "data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"ok\"}}\n\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n")
				}
			}))
			defer server.Close()
			provider := Provider{
				ID: "custom", Name: "User supplied", Protocol: protocol,
				BaseURL: server.URL + "/custom/v1/", APIKey: "configured-key",
				Models: []Model{{ID: "user-model", ReasoningLevels: []string{"high"}, MaxOutput: 384_000}},
			}
			gateway, err := newTestClient().Bind(provider, provider.Models[0])
			if err != nil {
				t.Fatal(err)
			}
			// A bound model uses its frozen configuration even if the UI edits
			// the original channel while this run is active.
			provider.APIKey = "edited-key"
			provider.Models[0].ID = "edited-model"
			provider.Models[0].ReasoningLevels[0] = "low"
			result, err := gateway.Stream(context.Background(), Request{
				System: "uniform-system", Effort: "high",
				History: []Message{{
					Role: "user", Text: "look at image",
					Images: []Image{{MIME: "image/png", Data: "aGVsbG8="}},
				}},
				Tools: []Tool{{
					Name: "inspect", Description: "A tool",
					Parameters: map[string]any{"type": "object", "properties": map[string]any{}},
				}},
			}, nil)
			if err != nil || result.Message.Text != "ok" || result.Stop != StopComplete {
				t.Fatalf("uniform output missing: %+v %v", result, err)
			}
		})
	}
}

func TestClientResolvesProviderBaseURL(t *testing.T) {
	for _, protocol := range []struct {
		name Protocol
		path string
		wire string
	}{
		{Chat, "/chat/completions", "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"},
		{Responses, "/responses", "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"ok\"}]}]}}\n\n"},
		{Messages, "/messages", "data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"ok\"}}\n\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n"},
	} {
		t.Run(string(protocol.name), func(t *testing.T) {
			for _, base := range []struct{ name, input, prefix string }{
				{"root", "", "/v1"},
				{"root-slash", "/", "/v1"},
				{"version", "/v1", "/v1"},
				{"version-slash", "/v1/", "/v1"},
				{"gateway", "/gateway", "/gateway/v1"},
				{"gateway-version", "/gateway/v1/", "/gateway/v1"},
				{"similar-version", "/v10", "/v10/v1"},
				{"version-in-prefix", "/v1/gateway", "/v1/gateway/v1"},
				{"escaped-prefix", "/tenant%2Fgateway/v1/", "/tenant%2Fgateway/v1"},
			} {
				t.Run(base.name, func(t *testing.T) {
					calls := 0
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						calls++
						switch {
						case r.Method == http.MethodGet && r.URL.EscapedPath() == base.prefix+"/models":
							fmt.Fprint(w, `{"data":[{"id":"model"}]}`)
						case r.Method == http.MethodPost && r.URL.EscapedPath() == base.prefix+protocol.path:
							w.Header().Set("Content-Type", "text/event-stream")
							fmt.Fprint(w, protocol.wire)
						default:
							t.Errorf("unexpected request: %s %s", r.Method, r.URL.EscapedPath())
							http.Error(w, "wrong API path", http.StatusMethodNotAllowed)
						}
					}))
					defer server.Close()
					provider := Provider{ID: "custom", Name: "Custom", Protocol: protocol.name,
						BaseURL: server.URL + base.input, Models: []Model{{ID: "model"}}}
					client := newTestClient()
					models, err := client.ListModels(t.Context(), provider)
					if err != nil || len(models) != 1 || models[0] != "model" {
						t.Errorf("model list failed: models=%v err=%v", models, err)
					}
					gateway, err := client.Bind(provider, provider.Models[0])
					if err != nil {
						t.Fatal(err)
					}
					result, err := gateway.Stream(t.Context(), Request{History: []Message{{Role: "user", Text: "hello"}}}, nil)
					if err != nil || result.Message.Text != "ok" {
						t.Fatalf("model request failed: result=%+v err=%v", result, err)
					}
					if calls != 2 || gateway.provider.BaseURL != provider.BaseURL {
						t.Fatal("request routing retried or rewrote the configured Base URL")
					}
				})
			}
		})
	}
}

func TestBindRejectsDisabledConfiguration(t *testing.T) {
	for _, kind := range []string{"provider", "model", "stale enabled model"} {
		t.Run(kind, func(t *testing.T) {
			provider := Provider{
				ID: "p", Name: "P", Protocol: Chat, BaseURL: "https://example.test/v1",
				Models: []Model{{ID: "m"}},
			}
			selected := provider.Models[0]
			if kind == "provider" {
				provider.Disabled = true
			} else {
				provider.Models[0].Disabled = true
				if kind == "model" {
					selected = provider.Models[0]
				}
			}
			if _, err := newTestClient().Bind(provider, selected); err == nil {
				t.Fatal("disabled configuration was accepted")
			}
		})
	}
}

func TestBindRejectsInvalidConfigurationWithoutDefaultFallback(t *testing.T) {
	for _, name := range []string{"protocol", "endpoint", "missing endpoint", "no models", "unconfigured model", "different capabilities"} {
		t.Run(name, func(t *testing.T) {
			provider := Provider{
				ID: "p", Name: "Custom", Protocol: Chat, BaseURL: "https://custom.example/v1",
				Models: []Model{{ID: "m"}},
			}
			selected := provider.Models[0]
			switch name {
			case "protocol":
				provider.Protocol = "unknown"
			case "endpoint":
				provider.BaseURL = "not a URL"
			case "missing endpoint":
				provider.BaseURL = ""
			case "no models":
				provider.Models = nil
			case "unconfigured model":
				selected.ID = "missing"
			case "different capabilities":
				selected.ReasoningLevels = []string{"high"}
			}
			if _, err := newTestClient().Bind(provider, selected); err == nil {
				t.Fatal("invalid configuration silently selected a default")
			}
		})
	}
}

func TestGatewayCancelsAnInFlightStream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	provider := Provider{
		ID: "p", Name: "Custom", Protocol: Chat, BaseURL: server.URL, Models: []Model{{ID: "m"}},
	}
	gateway, err := newTestClient().Bind(provider, provider.Models[0])
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result, err := gateway.Stream(ctx, Request{}, func(Delta) error {
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) || len(result.Message.Calls) != 0 {
		t.Fatalf("canceled stream completed or exposed calls: %+v %v", result, err)
	}
}

func TestAutomaticSummaryUsesSameRetryAndLeavesNormalModelSettingsIntact(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body struct {
			Model     string
			Reasoning struct{ Effort string }
			MaxOutput int `json:"max_output_tokens"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		wantEffort, wantOutput := "low", 4096
		if calls == 3 {
			wantEffort, wantOutput = "max", 64000
		}
		if body.Model != "m" || body.Reasoning.Effort != wantEffort || body.MaxOutput != wantOutput {
			t.Errorf("request %d: model=%q effort=%q output=%d", calls, body.Model, body.Reasoning.Effort, body.MaxOutput)
		}
		if calls == 1 {
			http.Error(w, "temporary failure", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"ok\"}]}]}}\n\n")
	}))
	defer server.Close()
	selected := Model{ID: "m", ReasoningLevels: []string{"max", "low"}, MaxOutput: 64000, ContextWindow: 275000}
	p := Provider{ID: "p", Name: "test", Protocol: Responses, BaseURL: server.URL, Models: []Model{selected}}
	client := newTestClient()
	ctx, cancel := context.WithTimeout(t.Context(), RequestTimeout)
	defer cancel()
	deadline, _ := ctx.Deadline()
	retries := 0
	client.RetryPolicy.Wait = func(retryCtx context.Context, _ time.Duration) error {
		retries++
		if got, ok := retryCtx.Deadline(); !ok || !got.Equal(deadline) {
			t.Fatal("retry acquired a new time budget")
		}
		return nil
	}
	gateway, err := client.Bind(p, selected)
	if err != nil {
		t.Fatal(err)
	}
	for _, req := range []Request{{Effort: "max", ContextChange: "summary", AutomaticSummary: true}, {Effort: "max"}} {
		if _, err = gateway.Stream(ctx, req, nil); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 3 || retries != 1 {
		t.Fatalf("physical requests=%d backoffs=%d", calls, retries)
	}
}

func TestAutomaticSummarySelectsConfiguredEffort(t *testing.T) {
	for _, tc := range []struct {
		name, current, want string
		levels              []string
	}{
		{"unconfigured", "", "", nil}, {"preserve none", "none", "none", []string{"none", "low"}},
		{"preserve minimal", "minimal", "minimal", []string{"minimal", "low"}},
		{"only higher levels", "max", "medium", []string{"max", "high", "medium"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := (Model{ReasoningLevels: tc.levels}).automaticSummaryEffort(tc.current); got != tc.want {
				t.Errorf("effort=%q want %q", got, tc.want)
			}
		})
	}
}
