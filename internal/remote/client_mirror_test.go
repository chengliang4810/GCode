package remote

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
	"gcode/internal/projection"
	"gcode/internal/remote/wire"
)

func TestClientMirrorOwnsFetchedSnapshot(t *testing.T) {
	fixture := serveTestHost(t, openSnapshotHost(t, domainData()))
	host := httptest.NewServer(fixture.handler)
	defer host.Close()
	client, err := NewClient(host.URL, fixture.tokens[hostauth.Read])
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	snapshot, err := client.Snapshot(t.Context(), "session00007")
	if err != nil {
		t.Fatal(err)
	}
	if epoch, _ := client.mirrorPosition(); epoch == "" {
		t.Fatal("HTTP snapshot did not identify its event stream epoch")
	}
	snapshot.Sessions[0].Goal.Objective = "local edit"
	snapshot.Messages["session00007"][0].Blocks[0].Text = "changed"
	if held := client.LocalSnapshot(); held.Sessions[0].Goal.Objective != "keep the goal" || held.Messages["session00007"][0].Blocks[0].Text != "hello" {
		t.Fatal("editing the HTTP result changed the mirror")
	}
}

func TestClientMirrorOwnsSnapshotFrames(t *testing.T) {
	var client Client
	frame := domainData()
	if err := client.adoptFrame(t.Context(), &clientEventStream{}, &contracts.Event{Snapshot: &frame}, nil); err != nil {
		t.Fatal(err)
	}
	frame.Sessions[0].Title = "edited"
	delete(frame.Messages, "session00007")
	held := client.LocalSnapshot()
	if held.Sessions[0].Title != "Selected" || len(held.Messages["session00007"]) != 1 {
		t.Fatal("editing a published snapshot event changed the mirror")
	}
}

func TestClientMirrorDecodedViewIncludesEntryOperations(t *testing.T) {
	const id = "session00007"
	scope := []string{id}
	client := Client{local: domainData()}
	next := domainData()
	next.Revision++
	next.Sessions[0].Title = "Running"
	next.Sessions[1].Title = strings.Repeat("unrelated", 100)
	client.local.Sessions[1].Title = next.Sessions[1].Title
	next.Messages[id][0].Blocks[0].Text = "updated"
	domains := []contracts.Domain{contracts.DomainSessions, contracts.DomainMessages}
	scoped := projection.SelectSections(next, domains, scope)
	patch, ok := wire.EncodePatch(contracts.EventRunStarted, id, domains, scoped.State, 12, nil)
	if !ok || len(patch.Ops) != 1 || patch.Ops[0].Domain != contracts.DomainSessions || !patch.Replaces(contracts.DomainMessages) {
		t.Fatal("expected a session entry operation and a complete message domain")
	}
	frame := contracts.Event{Kind: contracts.EventRunStarted, SessionID: id, Revision: next.Revision, Update: &patch}
	if err := client.adoptFrame(t.Context(), &clientEventStream{}, &frame, scope); err != nil {
		t.Fatal(err)
	}
	view, ok := frame.Update.(*projection.Sections)
	if !ok || !view.Replaces(contracts.DomainSessions) || !view.Replaces(contracts.DomainMessages) || len(view.Domains) != 2 {
		t.Fatalf("incomplete decoded projection: %T", frame.Update)
	}
	if view.State.Revision != next.Revision || view.State.Sessions[0].Title != "Running" || len(view.State.Messages) != 1 || view.State.Messages[id][0].Blocks[0].Text != "updated" {
		t.Fatal("decoded projection lost the patch or included unrequested messages")
	}
	view.State.Sessions[0].Title = "subscriber edit"
	view.State.Messages[id][0].Blocks[0].Text = "subscriber edit"
	if held := client.LocalSnapshot(); held.Sessions[0].Title != "Running" || held.Messages[id][0].Blocks[0].Text != "updated" {
		t.Fatal("a decoded view shares the mirror's storage")
	}
}

func TestClientMirrorLateSubscriptionFrame(t *testing.T) {
	const a, b = "session00007", "session00009"
	for _, tc := range []struct {
		name   string
		cancel bool
		want   string
	}{
		{"canceled", true, b},
		{"still active", false, a},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := openTestClient(t, openSnapshotHost(t, domainData()))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			old, err := client.openEventStream(ctx, "/v1/events?sessionId="+a, eventCursor{}, eventReadTimeout)
			if err != nil {
				t.Fatal(err)
			}
			defer old.Close()
			// 把 A 停在解码完成、尚未写镜像的位置，等同一宿主的 B 先写入。
			late, _, err := old.readEvent(bufio.NewScanner(old))
			if err != nil {
				t.Fatal(err)
			}
			if late.Snapshot == nil || len(late.Snapshot.Messages[a]) != 1 {
				t.Fatal("missing A snapshot")
			}
			if tc.cancel {
				cancel()
			}
			current, err := client.Subscribe(t.Context(), b)
			if err != nil {
				t.Fatal(err)
			}
			first := streamEvents(t, current)()
			if first.Snapshot == nil || first.Snapshot.Revision != late.Snapshot.Revision || len(client.LocalSnapshot().Messages[b]) != 1 {
				t.Fatal("missing same-revision B snapshot")
			}
			err = client.adoptFrame(ctx, old, &late, nil)
			got := client.LocalSnapshot()
			if len(got.Messages) != 1 || len(got.Messages[tc.want]) != 1 {
				t.Fatalf("mirror r%d: A=%d B=%d, want only %s", got.Revision, len(got.Messages[a]), len(got.Messages[b]), tc.want)
			}
			if !errors.Is(err, ctx.Err()) {
				t.Fatalf("adoptFrame error = %v, want %v", err, ctx.Err())
			}
		})
	}
}

func TestClientMirrorRejectsCanceledPatch(t *testing.T) {
	before := domainData()
	client := Client{epoch: "host", localTag: "current", local: before}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	next := contracts.Snapshot{Revision: before.Revision + 1}
	patch := projection.SelectSections(next, []contracts.Domain{contracts.DomainSessions}, nil)
	err := client.adoptFrame(ctx, &clientEventStream{epoch: "host"}, &contracts.Event{Update: patch}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled patch: %v", err)
	}
	if got := client.LocalSnapshot(); got.Revision != before.Revision || len(got.Sessions) != len(before.Sessions) || client.localTag != "current" {
		t.Fatalf("mirror r%d: sessions=%d tag=%q", got.Revision, len(got.Sessions), client.localTag)
	}
}

func gatedSnapshot(t *testing.T, epoch string, snapshot contracts.Snapshot) (*Client, func(func()) (contracts.Snapshot, error)) {
	t.Helper()
	started := make(chan struct{})
	ready := make(chan struct{})
	client := protocolTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-r.Context().Done():
			return
		case <-ready:
		}
		w.Header().Set(streamEpochHeader, epoch)
		writeJSON(w, snapshot)
	})
	return client, func(update func()) (contracts.Snapshot, error) {
		t.Helper()
		result := make(chan error, 1)
		var reply contracts.Snapshot
		go func() {
			var err error
			reply, err = client.Snapshot(t.Context())
			result <- err
		}()
		release := sync.OnceFunc(func() { close(ready) })
		defer release()
		select {
		case err := <-result:
			return reply, err
		case <-started:
		}
		update()
		release()
		err := <-result
		return reply, err
	}
}

func TestClientMirrorRejectsOldListenerAfterSameRevisionRestart(t *testing.T) {
	old := &clientEventStream{epoch: "old"}
	before := contracts.Snapshot{Revision: 4, Files: []contracts.File{{ID: "old-file"}}}
	client, fetch := gatedSnapshot(t, "old", before)
	if err := client.adoptFrame(t.Context(), old, &contracts.Event{Snapshot: &before}, nil); err != nil {
		t.Fatal(err)
	}
	_, err := fetch(func() {
		stream := &clientEventStream{start: "old", epoch: "new"}
		next := contracts.Snapshot{Revision: 4, Sessions: []contracts.Session{{ID: "new-session"}}}
		if err := client.adoptFrame(t.Context(), stream, &contracts.Event{Snapshot: &next}, nil); err != nil {
			t.Fatal(err)
		}
	})
	if !errors.Is(err, errSupersededHost) {
		t.Fatalf("exposed prior host response: %v", err)
	}
	before.Revision++
	if err := client.adoptFrame(t.Context(), old, &contracts.Event{Snapshot: &before}, nil); !errors.Is(err, errSupersededHost) {
		t.Fatalf("accepted frame from old connection: %v", err)
	}
	held := client.LocalSnapshot()
	if len(held.Files) != 0 || len(held.Sessions) != 1 || held.Sessions[0].ID != "new-session" {
		t.Fatal("state from the previous listener survived the restart")
	}
}

func TestClientMirrorHandlesInFlightSnapshot(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stream uint64
		reply  uint64
		want   uint64
	}{
		{"newer stream wins", 6, 5, 6},
		{"newer read wins", 6, 7, 7},
		{"host reset before read", 0, 1, 1},
		{"host reset during read", 1, 5, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, fetch := gatedSnapshot(t, "", contracts.Snapshot{Revision: tc.reply})
			if err := client.adoptFrame(t.Context(), &clientEventStream{}, &contracts.Event{Snapshot: &contracts.Snapshot{Revision: 4}}, nil); err != nil {
				t.Fatal(err)
			}
			reply, err := fetch(func() {
				if tc.stream != 0 {
					if err := client.adoptFrame(t.Context(), &clientEventStream{}, &contracts.Event{Snapshot: &contracts.Snapshot{Revision: tc.stream}}, nil); err != nil {
						t.Fatal(err)
					}
				}
			})
			if err != nil || reply.Revision != tc.reply {
				t.Fatalf("fetched revision = %d, err = %v", reply.Revision, err)
			}
			if got := client.SnapshotRevision(); got != tc.want {
				t.Fatalf("mirror revision = %d, want %d", got, tc.want)
			}
		})
	}
}

// 宿主会按订阅者省略没变的集合；镜像必须与桌面应用器同一条折叠规则，
// 否则远程客户端会把“没变”读成“清空”。
func TestClientMirrorSessionUpdateRetainsFiles(t *testing.T) {
	var client Client
	full := contracts.Snapshot{
		Revision: 1,
		Files:    []contracts.File{{ID: "f1", Path: "a.go"}},
		Sessions: []contracts.Session{{ID: "s1"}},
	}
	if err := client.adoptFrame(t.Context(), &clientEventStream{}, &contracts.Event{Snapshot: &full}, nil); err != nil {
		t.Fatal(err)
	}
	partial := contracts.Snapshot{Revision: 2, Sessions: []contracts.Session{{ID: "s1", Title: "Renamed"}}}
	err := client.adoptFrame(t.Context(), &clientEventStream{}, &contracts.Event{
		Update: projection.SelectSections(partial, []contracts.Domain{contracts.DomainSessions}, nil),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	state := client.LocalSnapshot()
	if state.Revision != 2 || len(state.Sessions) != 1 || state.Sessions[0].Title != "Renamed" {
		t.Fatalf("session update did not land: %+v", state)
	}
	if len(state.Files) != 1 || state.Files[0].ID != "f1" {
		t.Fatalf("files were read as cleared: %+v", state.Files)
	}

}

// 完整快照仍然整份替换：保留只发生在宿主显式声明的那一刻。
func TestClientMirrorCompleteSnapshotClearsCollections(t *testing.T) {
	var client Client
	if err := client.adoptFrame(t.Context(), &clientEventStream{}, &contracts.Event{Snapshot: &contracts.Snapshot{
		Revision: 1,
		Files:    []contracts.File{{ID: "f1"}},
	}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := client.adoptFrame(t.Context(), &clientEventStream{}, &contracts.Event{Snapshot: &contracts.Snapshot{Revision: 2}}, nil); err != nil {
		t.Fatal(err)
	}
	if state := client.LocalSnapshot(); state.Files != nil {
		t.Fatalf("complete snapshot kept files: %+v", state.Files)
	}
}

// 补丁在镜像上合并；重放同一帧不报错也不改状态。
func TestClientMirrorAppliesPatchesAndToleratesReplay(t *testing.T) {
	var client Client
	if err := client.adoptFrame(t.Context(), &clientEventStream{}, &contracts.Event{Snapshot: &contracts.Snapshot{Revision: 1}}, nil); err != nil {
		t.Fatal(err)
	}
	sessions, _ := json.Marshal([]contracts.Session{{ID: "s1", Title: "First"}})
	patch := wire.PatchSet{Revision: 2, Domains: []wire.DomainPatch{{Domain: contracts.DomainSessions, Value: sessions}}}
	if err := client.adoptFrame(t.Context(), &clientEventStream{}, &contracts.Event{Update: &patch}, nil); err != nil {
		t.Fatal(err)
	}
	if err := client.adoptFrame(t.Context(), &clientEventStream{}, &contracts.Event{Update: &patch}, nil); err != nil {
		t.Fatalf("replayed patch = %v", err)
	}
	state := client.LocalSnapshot()
	if state.Revision != 2 || len(state.Sessions) != 1 || state.Sessions[0].Title != "First" {
		t.Fatalf("patch mirror = %+v", state)
	}
}

// 未知域必须整帧拒绝，镜像保持原样。
func TestClientMirrorRejectsUnknownDomain(t *testing.T) {
	var client Client
	if err := client.adoptFrame(t.Context(), &clientEventStream{}, &contracts.Event{Snapshot: &contracts.Snapshot{Revision: 1}}, nil); err != nil {
		t.Fatal(err)
	}
	err := client.adoptFrame(t.Context(), &clientEventStream{}, &contracts.Event{Update: &wire.PatchSet{
		Revision: 2,
		Domains:  []wire.DomainPatch{{Domain: "not-a-section", Value: json.RawMessage(`[]`)}},
	}}, nil)
	if !errors.Is(err, wire.ErrUnknownDomain) {
		t.Fatalf("unknown domain = %v", err)
	}
	if state := client.LocalSnapshot(); state.Revision != 1 {
		t.Fatalf("rejected patch advanced the mirror: %+v", state)
	}
}
