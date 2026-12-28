package model

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const completeChat = "data: " + `{"choices":[{"delta":{"content":"finished"},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"

func TestIdleStreamInterruptsHeartbeatsWithoutPublishingCalls(t *testing.T) {
	var attempts atomic.Int32
	disconnected := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if attempts.Add(1) > 1 {
			fmt.Fprint(w, completeChat)
			return
		}
		defer close(disconnected)
		fmt.Fprint(w, "data: "+`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"first","function":{"name":"write","arguments":"{"}}]}}],"usage":{"prompt_tokens":99,"completion_tokens":2}}`+"\n\n")
		w.(http.Flusher).Flush()
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case <-tick.C:
				if _, err := fmt.Fprint(w, ": ping\n\ndata: "+`{"choices":[]}`+"\n\n"); err != nil {
					return
				}
				w.(http.Flusher).Flush()
			}
		}
	}))
	defer server.Close()
	p := Provider{ID: "p", Name: "p", Protocol: Chat, BaseURL: server.URL, Models: []Model{{ID: "m"}}}
	gw, err := newTestClient().Bind(p, p.Models[0])
	if err != nil {
		t.Fatal(err)
	}
	if gw.StreamIdleTimeout != time.Minute {
		t.Fatal(gw.StreamIdleTimeout)
	}
	gw.StreamIdleTimeout = 150 * time.Millisecond
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	var states []RetryStatus
	var recorded []Result
	got, err := gw.StreamWithAttempts(ctx, Request{}, func(d Delta) error {
		if d.Retry != nil {
			states = append(states, *d.Retry)
		}
		return nil
	}, func(result Result) error {
		recorded = append(recorded, result)
		return nil
	})
	if err != nil || got.Message.Text != "finished" || len(states) != 1 || states[0].Reason != "timeout" || attempts.Load() != 2 {
		t.Fatalf("attempts=%d states=%+v result=%+v err=%v", attempts.Load(), states, got, err)
	}
	if len(recorded) != 2 || recorded[0].Usage.Input != 99 || len(recorded[0].Message.Calls) != 0 || recorded[0].Message.Continuation != nil {
		t.Fatalf("interrupted call leaked or usage lost: %+v", recorded)
	}
	select {
	case <-disconnected:
	case <-ctx.Done():
		t.Fatal("first HTTP request was not cancelled")
	}
}

func TestIdleStreamCountsModelProgressAndExcludesSlowConsumer(t *testing.T) {
	gw, ep := retryGateway(t, Chat, func(w http.ResponseWriter, _ int) {
		for range 5 {
			fmt.Fprint(w, "data: "+`{"choices":[{"delta":{"content":"."}}]}`+"\n\n")
			w.(http.Flusher).Flush()
			time.Sleep(60 * time.Millisecond)
		}
		fmt.Fprint(w, completeChat)
	})
	gw.StreamIdleTimeout = 180 * time.Millisecond
	gw.retry.MaxRetries = 0
	got, err := gw.Stream(t.Context(), Request{}, func(d Delta) error {
		if d.Text == "finished" {
			time.Sleep(250 * time.Millisecond)
		}
		return nil
	})
	if err != nil || got.Message.Text != ".....finished" || len(ep.requests()) != 1 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestIdleStreamRespectsParentCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	gw, ep := retryGateway(t, Responses, func(w http.ResponseWriter, _ int) {
		fmt.Fprint(w, "data: "+`{"type":"response.output_text.delta","delta":"first"}`+"\n\n")
		w.(http.Flusher).Flush()
		<-ctx.Done()
	})
	_, err := gw.Stream(ctx, Request{}, func(d Delta) error {
		if d.Retry != nil {
			t.Error("retried cancellation")
		}
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) || len(ep.requests()) != 1 {
		t.Fatalf("cancellation %v, requests %d", err, len(ep.requests()))
	}
}

func TestEmptyStreamStopsAfterThreeAttempts(t *testing.T) {
	for _, body := range []string{"", ": heartbeat\n\ndata: \n\n", "data: [DONE]\n\n"} {
		gw, ep := retryGateway(t, Chat, func(w http.ResponseWriter, _ int) { fmt.Fprint(w, body) })
		_, err := gw.Stream(t.Context(), Request{}, nil)
		if !errors.Is(err, ErrStreamInterrupted) || len(ep.requests()) != 3 {
			t.Fatalf("%q: attempts=%d err=%v", body, len(ep.requests()), err)
		}
	}
}
