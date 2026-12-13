package remote

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func TestClientMirrorOwnsFetchedSnapshot(t *testing.T) {
	fixture := newDomainStateHost(t, newDomainStateCore())
	host := httptest.NewServer(fixture.handler)
	defer host.Close()
	client, err := NewClient(host.URL, fixture.tokens[ScopeRead])
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	snapshot, err := client.Snapshot(t.Context(), "s_7")
	if err != nil {
		t.Fatal(err)
	}
	if epoch, _ := client.mirrorPosition(); epoch == "" {
		t.Fatal("HTTP snapshot did not identify its event stream epoch")
	}
	snapshot.Sessions[0].Goal.Objective = "local edit"
	snapshot.Messages["s_7"][0].Blocks[0].Text = "changed"
	if held := client.LocalSnapshot(); held.Sessions[0].Goal.Objective != "keep the goal" || held.Messages["s_7"][0].Blocks[0].Text != "hello" {
		t.Fatal("editing the HTTP result changed the mirror")
	}
}

func TestClientMirrorOwnsSnapshotFrames(t *testing.T) {
	var client Client
	frame := newDomainStateCore().snapshot
	if err := client.adoptFrame(&clientEventStream{}, contracts.Event{Snapshot: &frame}); err != nil {
		t.Fatal(err)
	}
	frame.Sessions[0].Title = "edited"
	delete(frame.Messages, "s_7")
	held := client.LocalSnapshot()
	if held.Sessions[0].Title != "Selected" || len(held.Messages["s_7"]) != 1 {
		t.Fatal("editing a published snapshot event changed the mirror")
	}
}

func TestClientMirrorRejectsOldListenerAfterSameRevisionRestart(t *testing.T) {
	client, err := NewClient("https://fixture.invalid", strings.Repeat("x", 24))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	old := &clientEventStream{epoch: "old"}
	before := contracts.Snapshot{Revision: 4, Files: []contracts.File{{ID: "old-file"}}}
	if err := client.adoptFrame(old, contracts.Event{Snapshot: &before}); err != nil {
		t.Fatal(err)
	}
	client.http.Transport = subscriptionTransport(func(*http.Request) (*http.Response, error) {
		stream := &clientEventStream{start: "old", epoch: "new"}
		next := contracts.Snapshot{Revision: 4, Sessions: []contracts.Session{{ID: "new-session"}}}
		if err := client.adoptFrame(stream, contracts.Event{Snapshot: &next, FilesUnchanged: true}); err != nil {
			t.Fatal(err)
		}
		reply := httptest.NewRecorder()
		reply.Header().Set(streamEpochHeader, "old")
		writeJSON(reply, before)
		return reply.Result(), nil
	})
	if _, err := client.Snapshot(t.Context()); !errors.Is(err, errSupersededHost) {
		t.Fatalf("exposed prior host response: %v", err)
	}
	before.Revision++
	if err := client.adoptFrame(old, contracts.Event{Snapshot: &before}); !errors.Is(err, errSupersededHost) {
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
			client, err := NewClient("https://fixture.invalid", strings.Repeat("x", 24))
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			if err := client.adoptFrame(&clientEventStream{}, contracts.Event{Snapshot: &contracts.Snapshot{Revision: 4}}); err != nil {
				t.Fatal(err)
			}
			client.http.Transport = subscriptionTransport(func(*http.Request) (*http.Response, error) {
				if tc.stream != 0 {
					if err := client.adoptFrame(&clientEventStream{}, contracts.Event{Snapshot: &contracts.Snapshot{Revision: tc.stream}}); err != nil {
						return nil, err
					}
				}
				recorder := httptest.NewRecorder()
				writeJSON(recorder, contracts.Snapshot{Revision: tc.reply})
				return recorder.Result(), nil
			})
			reply, err := client.Snapshot(t.Context())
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
func TestClientMirrorRetainsCollectionsMarkedUnchanged(t *testing.T) {
	var client Client
	full := contracts.Snapshot{
		Revision:       1,
		Files:          []contracts.File{{ID: "f1", Path: "a.go"}},
		WorkflowRuns:   []contracts.WorkflowRun{{ID: "wr1", Name: "build"}},
		AutomationRuns: []contracts.AutomationRun{{ID: "ar1", AutomationID: "a1"}},
		Sessions:       []contracts.Session{{ID: "s1"}},
	}
	if err := client.adoptFrame(&clientEventStream{}, contracts.Event{Snapshot: &full}); err != nil {
		t.Fatal(err)
	}
	partial := contracts.Snapshot{Revision: 2, Sessions: []contracts.Session{{ID: "s1", Title: "Renamed"}}}
	err := client.adoptFrame(&clientEventStream{}, contracts.Event{
		FilesUnchanged:          true,
		WorkflowRunsUnchanged:   true,
		AutomationRunsUnchanged: true,
		Snapshot:                &partial,
	})
	if err != nil {
		t.Fatal(err)
	}
	state := client.LocalSnapshot()
	if state.Revision != 2 || len(state.Sessions) != 1 || state.Sessions[0].Title != "Renamed" {
		t.Fatalf("partial snapshot did not land: %+v", state)
	}
	if len(state.Files) != 1 || state.Files[0].ID != "f1" {
		t.Fatalf("files were read as cleared: %+v", state.Files)
	}
	if len(state.WorkflowRuns) != 1 || state.WorkflowRuns[0].ID != "wr1" {
		t.Fatalf("workflow runs were read as cleared: %+v", state.WorkflowRuns)
	}
	if len(state.AutomationRuns) != 1 || state.AutomationRuns[0].ID != "ar1" {
		t.Fatalf("automation runs were read as cleared: %+v", state.AutomationRuns)
	}
}

// 完整快照仍然整份替换：保留只发生在宿主显式声明的那一刻。
func TestClientMirrorCompleteSnapshotClearsCollections(t *testing.T) {
	var client Client
	if err := client.adoptFrame(&clientEventStream{}, contracts.Event{Snapshot: &contracts.Snapshot{
		Revision: 1,
		Files:    []contracts.File{{ID: "f1"}},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := client.adoptFrame(&clientEventStream{}, contracts.Event{Snapshot: &contracts.Snapshot{Revision: 2}}); err != nil {
		t.Fatal(err)
	}
	if state := client.LocalSnapshot(); state.Files != nil {
		t.Fatalf("complete snapshot kept files: %+v", state.Files)
	}
}

// 补丁在镜像上合并；重放同一帧不报错也不改状态。
func TestClientMirrorAppliesPatchesAndToleratesReplay(t *testing.T) {
	var client Client
	if err := client.adoptFrame(&clientEventStream{}, contracts.Event{Snapshot: &contracts.Snapshot{Revision: 1}}); err != nil {
		t.Fatal(err)
	}
	sessions, _ := json.Marshal([]contracts.Session{{ID: "s1", Title: "First"}})
	patch := contracts.PatchSet{Revision: 2, Domains: []contracts.DomainPatch{{Domain: contracts.DomainSessions, Value: sessions}}}
	if err := client.adoptFrame(&clientEventStream{}, contracts.Event{Patch: &patch}); err != nil {
		t.Fatal(err)
	}
	if err := client.adoptFrame(&clientEventStream{}, contracts.Event{Patch: &patch}); err != nil {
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
	if err := client.adoptFrame(&clientEventStream{}, contracts.Event{Snapshot: &contracts.Snapshot{Revision: 1}}); err != nil {
		t.Fatal(err)
	}
	err := client.adoptFrame(&clientEventStream{}, contracts.Event{Patch: &contracts.PatchSet{
		Revision: 2,
		Domains:  []contracts.DomainPatch{{Domain: "not-a-section", Value: json.RawMessage(`[]`)}},
	}})
	if !errors.Is(err, contracts.ErrUnknownDomain) {
		t.Fatalf("unknown domain = %v", err)
	}
	if state := client.LocalSnapshot(); state.Revision != 1 {
		t.Fatalf("rejected patch advanced the mirror: %+v", state)
	}
}
