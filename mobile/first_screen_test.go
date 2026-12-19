package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/remote"
	"gcode/internal/remote/wire"
)

func TestLargeConversationListThroughRelayDoesNotFetchFullSnapshot(t *testing.T) {
	fixture := newRelayFixture(t)
	certificate, roots := selfSigned(t, "127.0.0.1")
	previousRoots := testRoots
	testRoots = roots
	t.Cleanup(func() { testRoots = previousRoots })

	snapshot := contracts.Snapshot{
		SchemaVersion: contracts.SchemaVersion,
		Revision:      42,
		SessionGroups: []contracts.SessionGroup{{ID: "group-1", Title: "Saved conversations"}},
	}
	for i := range 112 {
		snapshot.Sessions = append(snapshot.Sessions, contracts.Session{
			ID: fmt.Sprintf("session-%03d", i), Title: fmt.Sprintf("Conversation %d", i), GroupID: "group-1",
		})
	}
	// Full snapshots also carry automation history. None of it is needed to list conversations.
	snapshot.AutomationRuns = []contracts.AutomationRun{{ID: "automation-1", Error: strings.Repeat("automation history\n", 200_000)}}
	handler, err := (remote.Server{Core: firstScreenCore{snapshot: snapshot}, Devices: fixture.devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	var fullReads atomic.Int32
	serveHost(t, fixture, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/snapshot" && !r.URL.Query().Has("shell") {
			fullReads.Add(1)
			// Simulate the tunnel ending midway through this large response.
			record := httptest.NewRecorder()
			handler.ServeHTTP(record, r)
			const prefix = 64 << 10
			if record.Code != http.StatusOK || record.Body.Len() <= prefix {
				t.Errorf("full fixture response: HTTP %d, %d bytes", record.Code, record.Body.Len())
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Length", strconv.Itoa(record.Body.Len()))
			w.WriteHeader(record.Code)
			_, _ = w.Write(record.Body.Bytes()[:prefix])
			return
		}
		handler.ServeHTTP(w, r)
	}), certificate)

	target, err := parseTarget(fixture.wsURL + "#" + fixture.hostID)
	if err != nil {
		t.Fatal(err)
	}
	client, err := remote.NewClientVia(target.address, fixture.clientToken, dialerFor(target, fixture.clientToken))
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
	if len(first.Sessions) != 112 || len(first.SessionGroups) != 1 || first.SessionGroups[0].ID != "group-1" || len(first.Messages) != 0 {
		t.Fatalf("first screen: %d sessions, %d groups, %d message lists", len(first.Sessions), len(first.SessionGroups), len(first.Messages))
	}
}

type firstScreenCore struct {
	contracts.Service
	snapshot contracts.Snapshot
}

func (c firstScreenCore) Snapshot(_ context.Context, sessionIDs ...string) (contracts.Snapshot, error) {
	return contracts.SessionProjection(c.snapshot, sessionIDs), nil
}
