package model

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

type retryEndpoint struct {
	mu     sync.Mutex
	bodies []string
}

func (e *retryEndpoint) requests() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.bodies)
}

func retryGateway(t *testing.T, protocol Protocol, reply func(http.ResponseWriter, int)) (*Gateway, *retryEndpoint) {
	t.Helper()
	endpoint := &retryEndpoint{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		endpoint.mu.Lock()
		endpoint.bodies = append(endpoint.bodies, string(data))
		attempt := len(endpoint.bodies)
		endpoint.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		reply(w, attempt)
	}))
	t.Cleanup(server.Close)
	provider := Provider{ID: "p", Name: "P", Protocol: protocol, BaseURL: server.URL, APIKey: "private-secret", Models: []Model{{ID: "m"}}}
	gateway, err := newTestClient().Bind(provider, provider.Models[0])
	if err != nil {
		t.Fatal(err)
	}
	return gateway, endpoint
}

func TestRetryReasoningWithoutAnswer(t *testing.T) {
	for _, tc := range []struct {
		name     string
		protocol Protocol
		stream   string
	}{
		{"chat missing finish", Chat, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"planning\"}}]}\n\ndata: [DONE]\n\n"},
		{"chat other", Chat, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"planning\"},\"finish_reason\":\"other\"}]}\n\ndata: [DONE]\n\n"},
		{"chat EOF", Chat, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"planning\"}}]}\n\n"},
		{"responses sealed", Responses, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[{\"type\":\"reasoning\",\"encrypted_content\":\"sealed\"}]}}\n\n"},
		{"messages redacted", Messages, "data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"redacted_thinking\",\"data\":\"sealed\"}}\n\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gw, ep := retryGateway(t, tc.protocol, func(w http.ResponseWriter, _ int) { fmt.Fprint(w, tc.stream) })
			result, err := gw.Stream(t.Context(), Request{}, nil)
			if !errors.Is(err, ErrStreamInterrupted) || len(ep.requests()) != 3 || result.Message.Continuation != nil || len(result.Message.Calls) != 0 {
				t.Fatalf("attempts=%d result=%+v err=%v", len(ep.requests()), result, err)
			}
		})
	}
}

func TestReasoningDoesNotOverrideTerminalStop(t *testing.T) {
	for _, stop := range []string{"length", "content_filter"} {
		gw, ep := retryGateway(t, Chat, func(w http.ResponseWriter, _ int) {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"planning\"},\"finish_reason\":%q}]}\n\ndata: [DONE]\n\n", stop)
		})
		if _, err := gw.Stream(t.Context(), Request{}, nil); err == nil || len(ep.requests()) != 1 {
			t.Fatalf("%s: attempts=%d err=%v", stop, len(ep.requests()), err)
		}
	}
}

func TestRetryReasoningAfterToolKeepsHistory(t *testing.T) {
	gw, ep := retryGateway(t, Chat, func(w http.ResponseWriter, attempt int) {
		if attempt == 1 {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"  \",\"reasoning_content\":\"planning\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":42,\"completion_tokens\":5}}\n\n")
		} else {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"done\"},\"finish_reason\":\"stop\"}]}\n\n")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	})
	req := Request{History: []Message{
		{Role: "assistant", Calls: []Call{{ID: "c1", Name: "write", Arguments: "{}"}}},
		{Role: "tool", CallID: "c1", Text: "saved"},
	}}
	var attempts []Result
	result, err := gw.StreamWithAttempts(t.Context(), req, nil, func(r Result) error {
		attempts = append(attempts, r)
		return nil
	})
	bodies := ep.requests()
	if err != nil || result.Message.Text != "done" || result.Message.Reasoning != "" || len(bodies) != 2 ||
		bodies[0] != bodies[1] || !strings.Contains(bodies[1], "saved") || len(attempts) != 2 ||
		attempts[0].Usage.Output != 5 || attempts[0].Message.Continuation != nil {
		t.Fatalf("requests=%v attempts=%+v err=%v", bodies, attempts, err)
	}
}

func TestRetryUsesOneDeadlineAcrossAttempts(t *testing.T) {
	gateway, endpoint := retryGateway(t, Chat, func(w http.ResponseWriter, n int) {
		w.Header().Set("Retry-After", "5")
		http.Error(w, "temporary", http.StatusServiceUnavailable)
	})
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	var observed bool
	_, err := gateway.Stream(ctx, Request{}, func(d Delta) error {
		observed = observed || d.Retry != nil
		return nil
	})
	if !observed || !errors.Is(err, context.DeadlineExceeded) || len(endpoint.requests()) != 1 {
		t.Fatalf("retried=%t attempts=%d err=%v", observed, len(endpoint.requests()), err)
	}
}

func TestRetryConnectionRefusedIsBoundedAndCancelable(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	for _, stop := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		provider := Provider{ID: "local", Name: "Local", Protocol: Chat, BaseURL: "http://" + address, Models: []Model{{ID: "test"}}}
		gateway, err := newTestClient().Bind(provider, provider.Models[0])
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		retries := 0
		_, err = gateway.Stream(ctx, Request{}, func(delta Delta) error {
			if delta.Retry != nil {
				retries++
				if stop {
					cancel()
				}
			}
			return nil
		})
		cancel()
		if err == nil || (stop && (!errors.Is(err, context.Canceled) || retries != 1)) || (!stop && retries != DefaultMaxRetries) {
			t.Fatalf("stop %v: retries=%d err=%v", stop, retries, err)
		}
	}
}

func TestRetryNetworkWaitPreservesOrdinaryBudget(t *testing.T) {
	gateway, endpoint := retryGateway(t, Chat, func(w http.ResponseWriter, attempt int) {
		if attempt <= 2 {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"recovered\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	})
	gateway.retry.MaxRetries = 2
	online := gateway.http
	dialer := &net.Dialer{Deadline: time.Unix(1, 0)}
	offline := &http.Client{Transport: &http.Transport{DialContext: dialer.DialContext}}

	// A real expired dial deadline interrupts both retries, including the last one.
	outages := []int{12, 1}
	var retries, waits, attempts int
	result, err := gateway.StreamWithAttempts(t.Context(), Request{}, func(delta Delta) error {
		state := delta.Retry
		if state == nil {
			return nil
		}
		switch state.Reason {
		case "server":
			retries++
			if retries > len(outages) || state.Attempt != retries || state.MaxRetries != 2 {
				t.Fatalf("ordinary retries changed across outage: %+v", state)
			}
			waits = 0
			gateway.http = offline
		case RetryWaitingForNetwork:
			waits++
			if retries == 0 || state.Attempt != waits || waits > outages[retries-1] {
				t.Fatalf("unexpected network wait: %+v", state)
			}
			if waits == outages[retries-1] {
				gateway.http = online
			}
		default:
			t.Fatalf("unexpected retry: %+v", state)
		}
		return nil
	}, func(Result) error {
		attempts++
		return nil
	})
	if err != nil || result.Message.Text != "recovered" || retries != 2 || attempts != 16 || len(endpoint.requests()) != 3 {
		t.Fatalf("recovery failed: retries=%d attempts=%d result=%+v err=%v", retries, attempts, result, err)
	}
}

func TestRetryMixedFailuresShareOneRequestAndBudget(t *testing.T) {
	gateway, endpoint := retryGateway(t, Chat, func(w http.ResponseWriter, attempt int) {
		switch attempt {
		case 1:
			panic(http.ErrAbortHandler)
		case 2:
			w.Header().Set("Retry-After", "0")
			http.Error(w, "busy", http.StatusServiceUnavailable)
		case 3:
			_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"discard this\",\"tool_calls\":[{\"index\":0,\"id\":\"incomplete\",\"function\":{\"name\":\"Write\",\"arguments\":\"{}\"}}]}}],\"usage\":{\"prompt_tokens\":7,\"completion_tokens\":2}}\n\n"+
				`data: {"choices":[{"delta":{"tool_calls":[{"`)
		default:
			_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"complete\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			return
		}
	})
	var states []RetryStatus
	var attempts []Result
	result, err := gateway.StreamWithAttempts(t.Context(), Request{History: []Message{{Role: "user", Text: "original"}}},
		func(delta Delta) error {
			if delta.Retry != nil {
				states = append(states, *delta.Retry)
			}
			return nil
		}, func(result Result) error { attempts = append(attempts, result); return nil })
	payloads := endpoint.requests()
	if err != nil || result.Message.Text != "complete" || len(result.Message.Calls) != 0 ||
		len(payloads) != 4 || len(attempts) != 4 || len(states) != 3 {
		t.Fatalf("mixed recovery failed: result=%+v err=%v attempts=%d states=%+v", result, err, len(attempts), states)
	}
	for i, state := range states {
		if state.Attempt != i+1 || state.MaxRetries != DefaultMaxRetries {
			t.Fatalf("unexpected retry budget: states=%+v", states)
		}
	}
	if states[2].Reason != "stream_interrupted" || len(attempts[2].Message.Calls) != 0 {
		t.Fatalf("truncated stream exposed calls or used the wrong retry reason: retry=%+v calls=%+v",
			states[2], attempts[2].Message.Calls)
	}
	if attempts[2].Usage.Input != 7 || attempts[2].Usage.Output != 2 {
		t.Fatal("discarded generation lost its observed billable usage")
	}
	for _, payload := range payloads[1:] {
		if payload != payloads[0] {
			t.Fatal("retry changed the accepted request or committed incomplete output")
		}
	}
}

func TestRetryInvalidToolCallWithoutPublishingAnyCalls(t *testing.T) {
	gateway, endpoint := retryGateway(t, Chat, func(w http.ResponseWriter, attempt int) {
		if attempt == 1 {
			_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"valid","function":{"name":"Write","arguments":"{}"}},{"index":1,"id":"invalid","function":{"name":"Write","arguments":"{"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":12,"completion_tokens":7}}`+"\n\ndata: [DONE]\n\n")
			return
		}
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"recovered\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	})
	var retries []RetryStatus
	var attempts []Result
	result, err := gateway.StreamWithAttempts(t.Context(), Request{History: []Message{{Role: "user", Text: "original"}}},
		func(delta Delta) error {
			if delta.Retry != nil {
				retries = append(retries, *delta.Retry)
			}
			return nil
		}, func(result Result) error { attempts = append(attempts, result); return nil })
	payloads := endpoint.requests()
	if err != nil || result.Message.Text != "recovered" || len(payloads) != 2 || len(attempts) != 2 {
		t.Fatalf("invalid call was not recovered: result=%+v err=%v requests=%d", result, err, len(payloads))
	}
	if len(attempts[0].Message.Calls) != 0 || attempts[0].Usage.Output != 7 {
		t.Fatal("failed batch published executable calls or lost usage")
	}
	if payloads[0] != payloads[1] || len(retries) != 1 || retries[0].Reason != "invalid_tool_call" {
		t.Fatalf("retry changed request or classification: %+v", retries)
	}
}

func TestRetryChatToolCallIndexConflict(t *testing.T) {
	for _, test := range []struct {
		name       string
		indexField string
		exhaust    bool
	}{
		{name: "repeated index recovers", indexField: `"index":0,`},
		{name: "omitted index recovers"},
		{name: "repeated index exhausts budget", indexField: `"index":0,`, exhaust: true},
		{name: "omitted index exhausts budget", exhaust: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			bad := `data: {"choices":[{"delta":{"tool_calls":[{` + test.indexField + `"id":"call-a","function":{"name":"Read","arguments":"{\"path\":\"a\"}"}},{` + test.indexField + `"id":"call-b","function":{"name":"Read","arguments":"{\"path\":\"b\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":12,"completion_tokens":7}}` + "\n\ndata: [DONE]\n\n"
			good := `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call-a","function":{"name":"Read","arguments":"{\"path\":\"a\"}"}},{"index":1,"id":"call-b","function":{"name":"Read","arguments":"{\"path\":\"b\"}"}}]},"finish_reason":"tool_calls"}]}` + "\n\ndata: [DONE]\n\n"

			gateway, endpoint := retryGateway(t, Chat, func(w http.ResponseWriter, attempt int) {
				if attempt == 1 || test.exhaust {
					_, _ = io.WriteString(w, bad)
					return
				}
				_, _ = io.WriteString(w, good)
			})
			gateway.retry.MaxRetries = 2
			var attempts []Result
			var retries []RetryStatus
			result, err := gateway.StreamWithAttempts(t.Context(), Request{History: []Message{{Role: "user", Text: "original"}}},
				func(delta Delta) error {
					if delta.Retry != nil {
						retries = append(retries, *delta.Retry)
					}
					return nil
				}, func(result Result) error { attempts = append(attempts, result); return nil })
			wantAttempts := 2
			if test.exhaust {
				wantAttempts = 3
				if err == nil || len(result.Message.Calls) != 0 {
					t.Fatalf("exhausted conflict was accepted: calls=%v err=%v", result.Message.Calls, err)
				}
			} else if err != nil || !reflect.DeepEqual(result.Message.Calls, []Call{
				{ID: "call-a", Name: "Read", Arguments: `{"path":"a"}`},
				{ID: "call-b", Name: "Read", Arguments: `{"path":"b"}`},
			}) {
				t.Fatalf("conflict did not recover independent calls: calls=%v err=%v", result.Message.Calls, err)
			}
			payloads := endpoint.requests()
			if len(payloads) != wantAttempts || len(attempts) != wantAttempts || len(retries) != wantAttempts-1 {
				t.Fatalf("unexpected retry counts: requests=%d attempts=%d retries=%d", len(payloads), len(attempts), len(retries))
			}
			for i, payload := range payloads {
				if payload != payloads[0] {
					t.Fatal("retry changed the accepted request")
				}
				if i == wantAttempts-1 && !test.exhaust {
					continue
				}
				if len(attempts[i].Message.Calls) != 0 || attempts[i].Usage.Input != 12 || attempts[i].Usage.Output != 7 {
					t.Fatal("rejected response published calls or lost usage")
				}
			}
			for i, retry := range retries {
				if retry.Reason != "invalid_tool_call" || retry.Attempt != i+1 || retry.MaxRetries != 2 {
					t.Fatalf("conflict bypassed the shared retry budget: %+v", retry)
				}
			}
		})
	}
}

func TestRetryDoesNotRepeatOversizedStream(t *testing.T) {
	retries := 0
	body := "data: " + strings.Repeat("x", maxStreamEventBytes) + "\n\n"
	gateway, endpoint := retryGateway(t, Chat, func(w http.ResponseWriter, attempt int) {
		_, _ = io.WriteString(w, body)
	})
	_, err := gateway.Stream(t.Context(), Request{}, func(delta Delta) error {
		if delta.Retry != nil {
			retries++
		}
		return nil
	})
	calls := len(endpoint.requests())
	if !errors.Is(err, ErrStreamLimit) || calls != 1 || retries != 0 {
		t.Fatalf("oversized stream retried: calls=%d retries=%d error=%v", calls, retries, err)
	}
}

func TestRetryBudgetIsTenAdditionalAttemptsPerRequest(t *testing.T) {
	gateway, endpoint := retryGateway(t, Chat, func(w http.ResponseWriter, attempt int) {
		w.WriteHeader(503)
		_, _ = io.WriteString(w, fmt.Sprintf(`{"attempt":%d}`, attempt))
	})
	for request := 1; request <= 2; request++ {
		states := 0
		_, err := gateway.Stream(t.Context(), Request{}, func(delta Delta) error {
			if delta.Retry != nil {
				states++
				if delta.Retry.Attempt != states {
					t.Fatal("budget leaked from an earlier request")
				}
			}
			return nil
		})
		calls := len(endpoint.requests())
		if err == nil || calls != request*11 || states != 10 {
			t.Fatalf("request %d: calls=%d retries=%d err=%v", request, calls, states, err)
		}
	}
}

func TestRetryFailureClassification(t *testing.T) {
	for _, test := range []struct {
		name   string
		err    error
		reason string
		retry  bool
	}{
		{"cancel", context.Canceled, "cancelled", false},
		{"transport deadline", context.DeadlineExceeded, "timeout", true},
		{"dial deadline", &net.OpError{Op: "dial", Err: context.DeadlineExceeded}, RetryWaitingForNetwork, true},
		{"transient DNS", &net.DNSError{IsTemporary: true}, RetryWaitingForNetwork, true},
		{"unknown host", &url.Error{Err: &net.DNSError{IsNotFound: true}}, RetryWaitingForNetwork, true},
		{"network unreachable", &url.Error{Err: syscall.ENETUNREACH}, RetryWaitingForNetwork, true},
		{"connection refused", &url.Error{Err: syscall.ECONNREFUSED}, "network", true},
		{"certificate", providerConnectionError("connect", x509.UnknownAuthorityError{}, ""), "tls", false},
		{"auth", &ProviderError{HTTPStatus: 401}, "authentication", false},
		{"bad parameters", &ProviderError{HTTPStatus: 400}, "invalid_request", false},
		{"quota before rate limit", &ProviderError{HTTPStatus: 429, detail: `{"error":{"code":"insufficient_quota"}}`}, "quota", false},
		{"daily quota", &ProviderError{HTTPStatus: 429, detail: "You've hit your daily usage limit"}, "quota", false},
		{"expired credit", &ProviderError{HTTPStatus: 429, detail: `{"code":"insufficient_quota","error":{"message":"unavailable"}}`}, "quota", false},
		{"short quota window", &ProviderError{HTTPStatus: 429, detail: "Quota exceeded for requests per minute"}, "rate_limited", true},
		{"rate code", &ProviderError{HTTPStatus: 429, detail: `{"error":{"code":"rate_limit_exceeded","type":"invalid_request_error"}}`}, "rate_limited", true},
		{"payment required", &ProviderError{HTTPStatus: 402}, "quota", false},
		{"no credit", &ProviderError{HTTPStatus: 429, detail: `{"error":{"type":"rate_limit_error","message":"Your credit balance is too low"}}`}, "quota", false},
		{"balance message", &ProviderError{HTTPStatus: 503, detail: "账户余额不足，请充值"}, "quota", false},
		{"billing SSE", &ProviderError{HTTPStatus: 200, detail: `{"type":"response.failed","response":{"error":{"code":"usage_limit_reached"}}}`}, "quota", false},
		{"rate window", &ProviderError{HTTPStatus: 429, detail: `{"error":{"message":"Rate limit exceeded for tokens per minute"}}`}, "rate_limited", true},
		{"nested SSE", &ProviderError{HTTPStatus: 200, detail: `{"type":"response.failed","response":{"error":{"code":"server_error"}}}`}, "server", true},
		{"auth overrides transient type", &ProviderError{HTTPStatus: 403, detail: `{"error":{"type":"server_error"}}`}, "authentication", false},
		{"client input is terminal", &ProviderError{HTTPStatus: 400, detail: `{"error":{"type":"api_error"}}`}, "invalid_request", false},
		{"conflict", &ProviderError{HTTPStatus: 409}, "conflict", true},
		{"rate limit", &ProviderError{HTTPStatus: 429}, "rate_limited", true},
		{"http timeout", &ProviderError{HTTPStatus: 408}, "timeout", true},
		{"server", &ProviderError{HTTPStatus: 503}, "server", true},
		{"sse overloaded", &ProviderError{HTTPStatus: 200, detail: `{"error":{"type":"overloaded_error"}}`}, "server", true},
		{"incomplete stream", ErrStreamInterrupted, "stream_interrupted", true},
		{"http2 reset before headers", providerConnectionError("connect", &url.Error{Op: "Post", URL: "https://fixture.invalid", Err: errors.New("stream error: stream ID 21; INTERNAL_ERROR; received from peer")}, ""), "network", true},
		{"http2 reset in stream", providerConnectionError("read", &streamReadError{cause: errors.New("http2 reset")}, ""), "network", true},
		{"protocol violation", errors.New("model returned duplicate tool call IDs"), "unknown", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := ClassifyFailure(test.err)
			if got.Reason != test.reason || got.Retryable != test.retry {
				t.Fatalf("classification=%+v want=%s retry=%v", got, test.reason, test.retry)
			}
		})
	}
}

func TestRetryDelayMatchesReferenceAndHonorsRetryAfter(t *testing.T) {
	policy := DefaultRetryPolicy()
	policy.Jitter = false
	var delays []time.Duration
	for retry := 1; retry <= 7; retry++ {
		delays = append(delays, policy.delay(retry, nil))
	}
	if !reflect.DeepEqual(delays, []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 32 * time.Second, time.Minute, time.Minute}) {
		t.Fatal(delays)
	}
	after := 15 * time.Second
	if policy.delay(1, &after) != after {
		t.Fatal("Retry-After not honoured")
	}
	policy.Jitter = true
	for i := 0; i < 100; i++ {
		if delay := policy.delay(1, nil); delay < time.Second || delay > 2*time.Second {
			t.Fatal(delay)
		}
		if delay := policy.delay(1, &after); delay < after || delay > after+5*time.Second {
			t.Fatal(delay)
		}
	}
	now := time.Date(2026, 11, 4, 7, 0, 0, 0, time.UTC)
	for _, value := range []string{"90", now.Add(90 * time.Second).Format(http.TimeFormat)} {
		if got := parseRetryAfter(value, now); got == nil || *got != 90*time.Second {
			t.Fatalf("%q = %v", value, got)
		}
	}
}

func TestProviderRetryAfterPriorityAndBackoffFloor(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		milliseconds, seconds string
		want                  time.Duration
	}{
		{"125.5", "3", 125500 * time.Microsecond},
		{"-4", "1.25", 1250 * time.Millisecond},
		{"NaN", "0.75", 750 * time.Millisecond},
		{"Inf", "30", 30 * time.Second},
		{"", "0", 0},
	} {
		h := make(http.Header)
		h.Set("retry-after-ms", tc.milliseconds)
		h.Set("Retry-After", tc.seconds)
		d := providerRetryAfter(h, now)
		if d == nil || *d != tc.want {
			t.Errorf("%+v: delay %v", tc, d)
		}
	}
	p := DefaultRetryPolicy()
	p.Jitter = false
	short := 100 * time.Millisecond
	if d := p.delay(3, &short); d != 8*time.Second {
		t.Fatalf("short hint bypassed backoff: %v", d)
	}
	for _, value := range []string{"NaN", "-1", "+Inf", "fast"} {
		if retryInterval(value, time.Second) != nil {
			t.Fatalf("accepted %q", value)
		}
	}
}

func TestRetryLongServerDelayStopsHTTPAndSSE(t *testing.T) {
	for _, status := range []int{200, 429} {
		gw, ep := retryGateway(t, Responses, func(w http.ResponseWriter, n int) {
			w.Header().Set("Retry-After", "0")
			w.Header().Set("retry-after-ms", "60000.1")
			w.WriteHeader(status)
			if status == 200 {
				fmt.Fprint(w, "data: "+`{"type":"response.failed","response":{"error":{"code":"rate_limit_exceeded"}}}`+"\n\n")
			}
		})
		_, err := gw.Stream(t.Context(), Request{}, nil)
		f := ClassifyFailure(err)
		if f.Reason != "rate_limited" || f.RetryAfter == nil || *f.RetryAfter <= time.Minute || len(ep.requests()) != 1 {
			t.Fatalf("HTTP %d: %+v, %d requests", status, f, len(ep.requests()))
		}
	}
}

func TestRetryCancellationAndConsumerFailureStopImmediately(t *testing.T) {
	for _, consumer := range []bool{false, true} {
		t.Run(fmt.Sprint(consumer), func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			gateway, endpoint := retryGateway(t, Chat, func(w http.ResponseWriter, attempt int) {
				w.WriteHeader(503)
				_, _ = io.WriteString(w, "busy")
			})

			sentinel := errors.New("cannot publish")
			_, err := gateway.Stream(ctx, Request{}, func(delta Delta) error {
				if delta.Retry == nil {
					return nil
				}
				if consumer {
					return sentinel
				}
				cancel()
				return nil
			})
			want := error(context.Canceled)
			if consumer {
				want = sentinel
			}
			calls := len(endpoint.requests())
			if calls != 1 || !errors.Is(err, want) {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
		})
	}
}

func TestRetryDoesNotRetryConsumerTimeout(t *testing.T) {
	gateway, endpoint := retryGateway(t, Chat, func(w http.ResponseWriter, attempt int) {
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"output\"}}]}\n\n")
	})
	_, err := gateway.Stream(t.Context(), Request{}, func(Delta) error { return context.DeadlineExceeded })
	calls := len(endpoint.requests())
	if !errors.Is(err, context.DeadlineExceeded) || calls != 1 {
		t.Fatalf("consumer timeout was treated as network failure: calls=%d err=%v", calls, err)
	}
}

func TestRetrySharedAcrossAllProtocols(t *testing.T) {
	for _, test := range []struct {
		protocol Protocol
		complete string
	}{
		{Chat, "data: {\"choices\":[{\"delta\":{\"content\":\"complete\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"},
		{Responses, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"role\":\"assistant\",\"content\":[{\"type\":\"output_text\",\"text\":\"complete\"}]}]}}\n\n"},
		{Messages, "data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"complete\"}}\n\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n"},
	} {
		t.Run(string(test.protocol), func(t *testing.T) {
			retries := 0
			gateway, endpoint := retryGateway(t, test.protocol, func(w http.ResponseWriter, attempt int) {
				switch attempt {
				case 1:
					w.WriteHeader(503)
					_, _ = io.WriteString(w, "busy")
				case 2:
					_, _ = io.WriteString(w, "")
					return // Missing completion marker.
				case 3:
					if test.protocol == Responses {
						_, _ = io.WriteString(w, "event: error\ndata: "+`{"type":"error","sequence_number":0,"code":"upstream_http2_stream_error","message":"Upstream HTTP/2 stream failed","param":null}`+"\n\n")
						return
					}
					_, _ = io.WriteString(w, test.complete)
				default:
					_, _ = io.WriteString(w, test.complete)
					return
				}
			})
			result, err := gateway.Stream(t.Context(), Request{}, func(delta Delta) error {
				if delta.Retry != nil {
					retries++
					if delta.Retry.Attempt != retries {
						t.Fatal("HTTP and stream failures used separate budgets")
					}
				}
				return nil
			})
			wantRetries := 2
			if test.protocol == Responses {
				wantRetries++
			}
			calls := len(endpoint.requests())
			if err != nil || calls != wantRetries+1 || retries != wantRetries || result.Message.Text != "complete" {
				t.Fatalf("calls=%d retries=%d result=%+v error=%v", calls, retries, result, err)
			}
		})
	}
}
