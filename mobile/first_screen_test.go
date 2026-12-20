package main

import (
	"errors"
	"fmt"
	"gcode/internal/relaydial"
	"gcode/internal/testenv/relaytest"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/remote"
	"gcode/internal/remote/wire"
)

func TestLargeConversationListThroughRelayDoesNotFetchFullSnapshot(t *testing.T) {
	fixture := relaytest.New(t)
	certificate, _ := relaytest.Certificate(t, "127.0.0.1")

	core := openMobileHost(t)
	const count = 112
	if err := core.CreateGroup(t.Context(), contracts.CreateGroup{Text: "Saved conversations"}); err != nil {
		t.Fatal(err)
	}
	for i := range count {
		if err := core.CreateSession(t.Context(), contracts.CreateSession{Name: fmt.Sprintf("Conversation %d %s", i, strings.Repeat("sample ", 12))}); err != nil {
			t.Fatal(err)
		}
	}
	handler, err := (remote.Server{Core: core, Devices: fixture.Devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	var fullReads atomic.Int32
	fixture.Serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/snapshot" && !r.URL.Query().Has("shell") {
			fullReads.Add(1)
			http.Error(w, "unexpected full read", http.StatusRequestEntityTooLarge)
			return
		}
		handler.ServeHTTP(w, r)
	}), certificate, nil)

	target, err := contracts.ParseTarget(fixture.Address(t, certificate))
	if err != nil {
		t.Fatal(err)
	}
	client, err := relaydial.NewClient(target, fixture.Token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	if _, err := client.Shell(t.Context()); !errors.Is(err, wire.ErrShellOverBudget) {
		t.Fatalf("expected the session list to exceed the shell budget: %v", err)
	}
	first, err := newLink().firstScreen(t.Context(), client)
	if err != nil {
		t.Fatalf("load the conversation list through the relay: %v (full snapshot requests: %d)", err, fullReads.Load())
	}
	if got := fullReads.Load(); got != 0 {
		t.Fatalf("loading a conversation list requested %d full snapshots", got)
	}
	if len(first.Sessions) != count || len(first.SessionGroups) != 1 || first.SessionGroups[0].Title != "Saved conversations" || len(first.Messages) != 0 {
		t.Fatalf("first screen: %d sessions, %d groups, %d message lists", len(first.Sessions), len(first.SessionGroups), len(first.Messages))
	}
}
