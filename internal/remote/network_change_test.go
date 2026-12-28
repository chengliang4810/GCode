package remote

import (
	"context"
	"encoding/json"
	"gcode/internal/contracts"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestNetworkChangeResumesLiveSubscription(t *testing.T) {
	var calls atomic.Int32
	client := protocolTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if n == 2 && r.Header.Get("Last-Event-ID") != "host:7" {
			t.Error("lost event cursor")
		}
		frames := make(chan contracts.Event, 1)
		frames <- contracts.Event{Kind: contracts.EventSnapshot, Sequence: 7, Revision: 1, Snapshot: &contracts.Snapshot{Revision: 1}}
		Server{}.writeEvents(w, r, "host", nil, frames, nil)
	})
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	events, err := client.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	next := streamEvents(t, events)
	if next().Kind != contracts.EventSnapshot {
		t.Fatal("missing initial snapshot")
	}
	client.NetworkChanged()
	for _, kind := range []contracts.EventKind{contracts.EventConnectionDisconnected, contracts.EventConnectionConnected, contracts.EventSnapshot} {
		if next().Kind != kind {
			t.Fatalf("expected %s", kind)
		}
	}
	if calls.Load() != 2 {
		t.Fatal("unexpected reconnect count")
	}
}

func TestNetworkChangeMovesFrameWithoutReplayingInput(t *testing.T) {
	var frames, clicks atomic.Int32
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var a ScreenAction
		if json.NewDecoder(r.Body).Decode(&a) != nil || a.Session != "grant" {
			t.Error("lost grant")
			w.WriteHeader(400)
			return
		}
		if a.Action == "click" {
			clicks.Add(1)
			panic(http.ErrAbortHandler)
		}
		if frames.Add(1) == 1 {
			close(started)
			<-r.Context().Done()
			return
		}
		_, _ = w.Write([]byte("image"))
	}))
	defer server.Close()
	client := clientOn(server.URL, "token", nil)
	defer client.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	go func() {
		select {
		case <-started:
			client.NetworkChanged()
		case <-ctx.Done():
		}
	}()
	data, err := client.Screen(ctx, ScreenAction{Session: "grant", Action: "frame"})
	if err != nil || string(data) != "image" || frames.Load() != 2 {
		t.Fatalf("frame after handoff: %v", err)
	}
	_, err = client.Screen(ctx, ScreenAction{Session: "grant", Action: "click"})
	if err == nil || clicks.Load() != 1 {
		t.Fatalf("unexpected input attempts: %d", clicks.Load())
	}
}
