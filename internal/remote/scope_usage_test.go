package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	gcodehost "gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/projection"
	"gcode/internal/storage"
)

func TestScopedSnapshotSubscriptionAndUsageRoundTrip(t *testing.T) {
	hostStore, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	backend, err := gcodehost.Open(gcodehost.Options{Storage: hostStore})
	if err != nil {
		t.Fatal(err)
	}
	defer backend.Close()

	devices, token := testPairedDevices(t, hostauth.Admin)
	handler, err := (Server{Core: backend, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	defer host.Close()

	client, err := NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	setupCommandProvider(t, backend, false)
	updates, err := backend.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, key := range []string{"scope-one", "scope-two"} {
		req := contracts.SendMessage{Text: "Scoped transcript " + key, RequestID: key, ModelID: "test/model"}
		if err := client.SendMessage(ctx, req); err != nil {
			t.Fatal(err)
		}
		waiting := true
		for waiting {
			select {
			case event, ok := <-updates:
				if !ok {
					t.Fatal("session stream ended")
				}
				if event.Kind == "run.finished" {
					ids = append(ids, event.SessionID)
					waiting = false
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
	if len(ids) != 2 || ids[0] == "" || ids[1] == "" || ids[0] == ids[1] {
		t.Fatalf("missing independent transcripts: %v", ids)
	}
	summary, err := client.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.Messages) != 0 {
		t.Fatalf("unscoped snapshot retained transcript bodies: %d sessions", len(summary.Messages))
	}

	detail, err := client.Snapshot(ctx, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Messages[ids[0]]) == 0 || len(detail.Messages) != 1 {
		t.Fatalf("scoped snapshot returned the wrong transcript scope: %+v", detail.Messages)
	}
	if _, ok := detail.Messages[ids[1]]; ok {
		t.Fatal("scoped snapshot included an unrequested transcript")
	}

	if detail.Metrics[ids[0]].Summary.Totals.Requests == 0 || len(detail.Metrics[ids[0]].Turns) != 1 || len(detail.Metrics[ids[1]].Turns) != 0 {
		t.Fatalf("incorrect scope for usage summaries: %+v", detail.Metrics)
	}
	path, err := scopedPath("/v1/snapshot", ids[0])
	if err != nil {
		t.Fatal(err)
	}
	fields, err := requestJSON[map[string]json.RawMessage](ctx, client, http.MethodGet, path, nil, 64<<20)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"modelRequests", "attempts", "applicationUsage"} {
		if _, sent := fields[key]; sent {
			t.Fatalf("scoped snapshot sent host usage records under %s", key)
		}
	}

	events, err := client.Subscribe(ctx, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	select {
	case event, ok := <-events:
		if !ok || event.Snapshot == nil {
			t.Fatalf("scoped subscription closed without an initial snapshot: %+v", event)
		}
		if len(event.Snapshot.Messages[ids[0]]) == 0 || len(event.Snapshot.Messages) != 1 {
			t.Fatalf("scoped subscription returned the wrong transcript scope: %+v", event.Snapshot.Messages)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for scoped subscription snapshot")
	}

	usage, err := client.ReadApplicationUsage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := backend.ReadApplicationUsage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	saved.GeneratedAt = usage.GeneratedAt
	want, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(usage)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(got, []byte(`"days":`)) || !bytes.Contains(got, []byte(`"summary":`)) {
		t.Fatal("remote usage lost its days or summary field")
	}
	if !bytes.Equal(got, want) {
		t.Fatal("remote usage did not preserve the core-owned report")
	}

	data := got
	for _, message := range detail.Messages[ids[0]] {
		for _, block := range message.Blocks {
			if block.Text != "" && strings.Contains(string(data), block.Text) {
				t.Fatalf("usage response leaked transcript text %q", block.Text)
			}
			if block.Tool != nil && block.Tool.Output != "" && strings.Contains(string(data), block.Tool.Output) {
				t.Fatalf("usage response leaked tool output %q", block.Tool.Output)
			}
		}
	}
}

func TestRemoteStorageChangePreservesConnectionScope(t *testing.T) {
	core := openTestHost(t)
	client := openTestClient(t, core)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	events, err := client.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first := <-events
	if first.Snapshot == nil || first.Snapshot.Runtime == nil || !first.Snapshot.Runtime.Remote {
		t.Fatal("missing initial remote runtime")
	}
	before := first.Snapshot.Runtime
	target := t.TempDir()
	if err := core.ChangeStorage(ctx, contracts.ChangeStorage{Path: target}); err != nil {
		t.Fatal(err)
	}
	for event := range events {
		if event.Kind == contracts.EventError {
			t.Fatal(event.Error)
		}
		if event.Kind != contracts.EventStorageChanged {
			continue
		}
		next, changed, err := projection.FoldEvent(*first.Snapshot, event)
		if err != nil || !changed || event.Snapshot != nil || event.Replaces(contracts.DomainSessions) || next.Runtime == nil || !next.Runtime.Remote || next.Runtime.PendingDirectory != target || before.PendingDirectory != "" {
			t.Fatalf("storage update: changed=%t err=%v runtime=%+v", changed, err, next.Runtime)
		}
		local, err := core.Snapshot(ctx)
		if err != nil || local.Runtime == nil || local.Runtime.Remote || local.Runtime.PendingDirectory != target {
			t.Fatalf("local runtime=%+v err=%v", local.Runtime, err)
		}
		domain, err := client.State(ctx, string(contracts.DomainRuntime))
		if err != nil {
			t.Fatal(err)
		}
		var runtime contracts.RuntimeInfo
		if err := json.Unmarshal(domain.Value, &runtime); err != nil || runtime != *next.Runtime {
			t.Fatalf("remote runtime=%+v err=%v", runtime, err)
		}
		return
	}
	t.Fatal("missing storage update")
}
