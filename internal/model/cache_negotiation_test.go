package model

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const cacheMessagesCompletion = "data: " + `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}` + "\n\ndata: " + `{"type":"message_delta","delta":{"stop_reason":"end_turn"}}` + "\n\ndata: " + `{"type":"message_stop"}` + "\n\n"

func TestCacheSessionHeaderOmittedWithoutSharedPrefix(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Session-Id") != "" {
			t.Error("unrelated request used conversation routing")
		}
		fmt.Fprint(w, cacheMessagesCompletion)
	}))
	defer server.Close()
	p := Provider{ID: "p", Name: "p", Protocol: Messages, BaseURL: server.URL, Models: []Model{{ID: "m"}}}
	gw, err := newTestClient().Bind(p, p.Models[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, req := range []Request{{System: "title"}, {System: "excerpt", CacheRoot: "private", BoundedSummary: true}} {
		if _, err := gw.Stream(t.Context(), req, nil); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCacheHintRejectionIsLearnedOnlyForTheBoundTarget(t *testing.T) {
	for _, tc := range []struct {
		protocol                    Protocol
		hint, rejection, completion string
	}{
		{Messages, "cache_control",
			`{"error":{"type":"invalid_request_error","message":"messages.1.content.0.cache_control: Extra inputs are not permitted"}}`,
			cacheMessagesCompletion},
		{Responses, "prompt_cache_key",
			`{"type":"response.failed","response":{"error":{"code":"unsupported_parameter","param":"prompt_cache_key"}}}`,
			"data: " + `{"type":"response.completed","response":{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}]}}` + "\n\n"},
	} {
		t.Run(string(tc.protocol), func(t *testing.T) {
			bodies := make(chan string, 20)
			headers := make(chan string, 20)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}
				headers <- r.Header.Get("X-Session-Id")
				bodies <- string(raw)
				if len(bodies) == 1 {
					if tc.protocol == Messages {
						w.WriteHeader(http.StatusBadRequest)
						fmt.Fprint(w, tc.rejection)
					} else {
						fmt.Fprint(w, "event: response.failed\ndata: "+tc.rejection+"\n\n")
					}
					return
				}
				fmt.Fprint(w, tc.completion)
			}))
			defer server.Close()
			client := newTestClient()
			provider := Provider{ID: "p", Name: "p", Protocol: tc.protocol, BaseURL: server.URL, APIKey: "one", Models: []Model{{ID: "m"}, {ID: "other"}}}
			temp := 0.25
			input := Request{CacheRoot: "private-session", System: "unchanged", Temperature: &temp,
				History: []Message{{Role: "user", Text: "read"}, {Role: "assistant", Calls: []Call{{ID: "c", Name: "read", Arguments: `{"cache_control":"business-data","number":9007199254740993}`}}}, {Role: "tool", CallID: "c", Text: "ok"}}}
			var retries, attempts int
			for i, model := range []int{0, 0, 1, 0} {
				if i == 3 {
					provider.APIKey = "two"
				}
				gw, err := client.Bind(provider, provider.Models[model])
				if err != nil {
					t.Fatal(err)
				}
				got, err := gw.StreamWithAttempts(t.Context(), input, func(d Delta) error {
					if d.Retry != nil {
						if d.Retry.Reason != retryWithoutCache {
							t.Errorf("unexpected retry %+v", d.Retry)
						}
						retries++
					}
					return nil
				}, func(Result) error { attempts++; return nil })
				if err != nil || got.Message.Text != "ok" {
					t.Fatalf("call %d: %+v %v", i, got, err)
				}
			}
			if retries != 1 || attempts != 5 || len(bodies) != 5 {
				t.Fatalf("retries=%d attempts=%d bodies=%d", retries, attempts, len(bodies))
			}
			var firstPlain string
			var firstKey string
			var sessionID string
			for i, expectHint := range []bool{true, false, false, true, true} {
				raw := <-bodies
				id := <-headers
				if i == 0 {
					sessionID = id
				}
				if tc.protocol == Messages && (len(id) != 36 || strings.Contains(id, input.CacheRoot) || (id == sessionID) != (i < 3)) {
					t.Errorf("attempt %d did not preserve session routing across retries or isolate targets", i)
				}
				if !strings.Contains(raw, "business-data") || !strings.Contains(raw, "9007199254740993") || !strings.Contains(raw, `"temperature":0.25`) || strings.Contains(raw, input.CacheRoot) {
					t.Fatalf("request %d changed business data or exposed the session key", i)
				}
				hinted := strings.Contains(raw, `"`+tc.hint+`":`)
				if tc.protocol == Messages {
					hinted = strings.Contains(raw, `"cache_control":{"type":"ephemeral"}`)
				}
				if hinted != expectHint {
					t.Fatalf("request %d hinted=%v", i, hinted)
				}
				if i == 1 {
					firstPlain = raw
				}
				if i == 2 && raw != firstPlain {
					t.Fatal("learned request differs from the verified request")
				}
				if tc.protocol == Responses && hinted {
					var body struct {
						Key string `json:"prompt_cache_key"`
					}
					if err := json.Unmarshal([]byte(raw), &body); err != nil || len(body.Key) != 64 || body.Key == firstKey {
						t.Fatalf("request %d unscoped key %q: %v", i, body.Key, err)
					}
					if i == 0 {
						firstKey = body.Key
					}
				}
			}
		})
	}
}

func TestCacheNegotiationNeverReplaysOutputOrUnrelatedErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		reply  string
	}{
		{"authentication", 401, `{"error":{"message":"unsupported cache_control"}}`},
		{"billing", 400, `{"error":{"code":"insufficient_quota","message":"unsupported cache_control"}}`},
		{"echoed request", 400, `{"error":{"message":"unsupported parameter: temperature"},"request":{"cache_control":{}}}`},
		{"field value", 422, `{"error":{"message":"invalid cache_control TTL"}}`},
		{"after text", 200, "data: " + `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"partial"}}` + "\n\ndata: " + `{"type":"error","error":{"message":"unsupported cache_control"}}` + "\n\n"},
		{"after usage", 200, "data: " + `{"type":"message_start","message":{"usage":{"input_tokens":15}}}` + "\n\ndata: " + `{"error":{"message":"unsupported cache_control"}}` + "\n\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gw, ep := retryGateway(t, Messages, func(w http.ResponseWriter, _ int) {
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.reply)
			})
			_, err := gw.Stream(t.Context(), Request{System: "system"}, nil)
			if err == nil || len(ep.requests()) != 1 {
				t.Fatalf("requests=%d error=%v", len(ep.requests()), err)
			}
		})
	}
}

func TestCacheNegotiationFailureDoesNotDisableHints(t *testing.T) {
	gw, ep := retryGateway(t, Messages, func(w http.ResponseWriter, _ int) {
		fmt.Fprint(w, "data: "+`{"error":{"type":"invalid_request_error","message":"cache_control is not supported"}}`+"\n\n")
	})
	for range 2 {
		if _, err := gw.Stream(t.Context(), Request{System: "system"}, nil); err == nil {
			t.Fatal("expected second rejection")
		}
	}
	reqs := ep.requests()
	if len(reqs) != 4 || reqs[0] != reqs[2] || reqs[1] != reqs[3] || reqs[0] == reqs[1] {
		t.Fatalf("expected exactly one attempt without hints per call, got %d requests", len(reqs))
	}
}
