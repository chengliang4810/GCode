package remote

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
	"gcode/internal/projection"
	"gcode/internal/remote/wire"
)

func TestWorkspaceSnapshotAcrossFileBudget(t *testing.T) {
	// The race build repeatedly serializes 65 MiB for both warm and cold clients.
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	core := openTestHost(t)
	dir := t.TempDir()
	const size = 13 << 20
	for i := range 5 {
		name := fmt.Sprintf("%d.txt", i)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Repeat(name[:1], size)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: dir}}); err != nil {
		t.Fatal(err)
	}
	client := openTestClient(t, core)
	state, err := client.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.CreateSession(ctx, contracts.CreateSession{ProjectID: state.Projects[0].ID}); err != nil {
		t.Fatal(err)
	}
	state, err = client.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sessionID := state.Sessions[0].ID
	events, err := client.Subscribe(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	next := streamEvents(t, events)
	initial := next()
	if initial.Snapshot == nil {
		t.Fatalf("missing initial snapshot: %s", initial.Kind)
	}
	view := *initial.Snapshot
	consume := func(kind contracts.EventKind) {
		t.Helper()
		for {
			ev := next()
			if ev.Kind == contracts.EventError {
				t.Fatalf("subscription: %s", ev.Error)
			}
			view, _, err = projection.FoldEvent(view, ev)
			if err != nil {
				t.Fatal(err)
			}
			if ev.Kind == kind {
				return
			}
		}
	}
	want := make(map[string]contracts.File)
	check := func(label string, files []contracts.File) {
		t.Helper()
		for id, file := range want {
			i := slices.IndexFunc(files, func(f contracts.File) bool { return f.ID == id })
			if i < 0 || files[i] != file {
				t.Fatalf("%s lost file %s at version %d after %d loads", label, id, file.Version, len(want))
			}
		}
	}
	for i := range 5 {
		name := fmt.Sprintf("%d.txt", i)
		result, err := client.ReadLinkedFile(ctx, contracts.LinkedFileRequest{SessionID: sessionID, Path: name})
		if err != nil || !result.File.Loaded || result.File.Content != strings.Repeat(name[:1], size) {
			t.Fatalf("read %s: %v (%d bytes)", name, err, len(result.File.Content))
		}
		want[result.File.ID] = result.File
		if i >= 3 {
			reply, err := client.State(ctx, "files")
			if err != nil {
				t.Fatalf("files domain after %d loads: %v", i+1, err)
			}
			var files []contracts.File
			if err := json.Unmarshal(reply.Value, &files); err != nil {
				t.Fatal(err)
			}
			check("domain", files)
			snapshot, err := client.Snapshot(ctx, sessionID)
			if err != nil {
				t.Fatalf("snapshot after %d loads: %v", i+1, err)
			}
			check("snapshot", snapshot.Files)
		}
		consume(contracts.EventFileRead)
		check("incremental subscription", view.Files)
		check("live mirror", client.LocalSnapshot().Files)
	}
	// A cold device has no cached bodies to hide an incomplete transfer.
	cold := openTestClient(t, core)
	reply, err := cold.State(ctx, "files")
	if err != nil {
		t.Fatal(err)
	}
	var files []contracts.File
	if err := json.Unmarshal(reply.Value, &files); err != nil {
		t.Fatal(err)
	}
	check("cold domain", files)
	coldSnapshot, err := cold.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	check("cold snapshot", coldSnapshot.Files)
	response, _, err := client.requestProjection(ctx, "/v1/snapshot", eventCursor{})
	if err != nil {
		t.Fatal(err)
	}
	sizeOnWire, err := io.Copy(io.Discard, response.Body)
	response.Body.Close()
	if err != nil || sizeOnWire > 128<<10 {
		t.Fatalf("unchanged snapshot resent loaded buffers: %d bytes, %v", sizeOnWire, err)
	}
	t.Logf("65 MiB loaded, unchanged snapshot %d bytes", sizeOnWire)
	client.NetworkChanged()
	consume(contracts.EventConnectionConnected)
	consume(contracts.EventSnapshot)
	check("resumed subscription", view.Files)
	check("mirror", client.LocalSnapshot().Files)

	for _, name := range []string{"4.txt", "0.txt"} {
		id := state.Projects[0].ID + ":" + name
		file := want[id]
		file.Content = "saved " + name
		if err := client.ChangeFile(ctx, contracts.ChangeFile{Action: contracts.FileSave, ID: id, DocumentID: file.DocumentID, Text: file.Content, Version: file.Version}); err != nil {
			t.Fatal(err)
		}
		file.Version = contracts.FileVersion([]byte(file.Content))
		want[id] = file
		consume(contracts.EventProjectFilesChanged)
		check("edit", view.Files)
		if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(data) != file.Content {
			t.Fatalf("saved %s = %d bytes: %v", name, len(data), err)
		}
	}
	hostSnapshot, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	check("host", hostSnapshot.Files)
}

func TestWorkspaceProjectionDeltaAndRejection(t *testing.T) {
	original := strings.Repeat("原文😁", partBytes/4)
	files := []contracts.File{
		{ID: "a", Kind: "file", Loaded: true, Content: original, Version: contracts.FileVersion([]byte(original))},
		{ID: "b", Kind: "file", Loaded: true, Version: contracts.FileVersion(nil)},
		{ID: "c", Kind: "file"},
	}
	before := contracts.Snapshot{Revision: 10, Files: files}
	after := contracts.Snapshot{Revision: 11, Files: slices.Clone(files)}
	after.Files[1].Content = "保存"
	after.Files[1].Version = contracts.FileVersion([]byte("保存"))
	events := make(chan contracts.Event, 2)
	events <- contracts.Event{Kind: contracts.EventSnapshot, Snapshot: &before, Sequence: 5}
	events <- contracts.Event{Kind: contracts.EventFileRead, Sequence: 6,
		Update: projection.SelectSections(after, []contracts.Domain{contracts.DomainFiles}, nil)}
	close(events)
	response := httptest.NewRecorder()
	Server{}.writeEvents(response, httptest.NewRequest(http.MethodGet, "/v1/events", nil), "stream", nil, events, nil)
	stream := &clientEventStream{}
	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(nil, 2*partBytes)
	first, cursor, err := stream.readEvent(scanner)
	if err != nil || cursor != "stream:5" || first.Snapshot == nil || !slices.Equal(first.Snapshot.Files, before.Files) {
		t.Fatalf("cold subscription lost loaded, empty or unopened state: %s, %v", cursor, err)
	}
	change, cursor, err := stream.readEvent(scanner)
	patch, ok := change.Update.(*projectionPatch)
	if err != nil || cursor != "stream:6" || !ok || len(patch.bodies.files) != 1 || patch.bodies.files["b"] != "保存" {
		t.Fatalf("delta did not carry just b: %s, %v", cursor, err)
	}
	if len(patch.Ops) != 1 || patch.Ops[0].ID != "b" || patch.Ops[0].Op != wire.PatchOpUpsert {
		t.Fatal("file.read replaced the unchanged tree")
	}
	if before.Files[0].Content != original || after.Files[1].Content != "保存" {
		t.Fatal("transfer mutated a host buffer")
	}
	for _, tc := range []struct {
		name string
		body map[string]string
	}{
		{"missing body", nil},
		{"wrong version", map[string]string{"b": "stale"}},
		{"unexpected file", map[string]string{"b": "保存", "removed": "old"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := *patch
			bad.bodies.files = tc.body
			next := *first.Snapshot
			if applied, err := bad.ApplyTo(&next); err == nil || applied || next.Revision != 10 || !slices.Equal(next.Files, files) {
				t.Fatal("invalid file patch committed partial state")
			}
		})
	}
	updated, applied, err := projection.FoldEvent(*first.Snapshot, change)
	if err != nil || !applied || !slices.Equal(updated.Files, after.Files) || !slices.Equal(first.Snapshot.Files, files) {
		t.Fatalf("delta lost a prior file or modified the old snapshot: %v", err)
	}
}

func TestWorkspaceProjectionLongMessagePatch(t *testing.T) {
	state := protocolData(2, 3, 1)
	state.Messages["session00001"][1].Blocks[0].Text = strings.Repeat("会话", partBytes)
	events := make(chan contracts.Event, 1)
	events <- contracts.Event{Kind: contracts.EventRunFinished, SessionID: "session00000", Sequence: 7,
		Update: projection.SelectSections(state, []contracts.Domain{contracts.DomainMessages}, []string{"session00000", "session00001"})}
	close(events)
	response := httptest.NewRecorder()
	Server{}.writeEvents(response, httptest.NewRequest(http.MethodGet, "/v1/events", nil), "stream", nil, events, nil)
	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(nil, 2*partBytes)
	event, cursor, err := new(clientEventStream).readEvent(scanner)
	if err != nil || cursor != "stream:7" {
		t.Fatalf("invalid message patch: %s, %v", cursor, err)
	}
	for range 2 {
		view := contracts.Snapshot{Messages: map[string][]contracts.Message{"other": {{ID: "retained"}}}}
		view, applied, err := projection.FoldEvent(view, event)
		if err != nil || !applied || len(view.Messages["other"]) != 1 {
			t.Fatalf("patch dropped unrelated session: %v", err)
		}
		for id, messages := range state.Messages {
			got := view.Messages[id]
			if len(got) != len(messages) || got[1].Blocks[0].Text != messages[1].Blocks[0].Text {
				t.Fatalf("bad transcript for %s", id)
			}
			got[1].Blocks[0].Text = "edited by consumer"
		}
	}
}

func TestWorkspaceSnapshotLongTranscript(t *testing.T) {
	count := 65
	if testing.Short() {
		count = 3
	}
	data := protocolData(1, count, 1)
	id := data.Sessions[0].ID
	for i := range data.Messages[id] {
		data.Messages[id][i].Blocks[0].Text = strings.Repeat("a", 1<<20) + fmt.Sprint(i)
	}
	core := openSnapshotHost(t, data)
	for _, encoding := range []string{"identity", "gzip"} {
		t.Run(encoding, func(t *testing.T) {
			client := openTestClient(t, core)
			client.http.Transport.(*http.Transport).DisableCompression = encoding == "identity"
			check := func(snapshot contracts.Snapshot) {
				t.Helper()
				got := snapshot.Messages[id]
				if len(got) != len(data.Messages[id]) {
					t.Fatalf("received %d messages", len(got))
				}
				for i, m := range got {
					if m.ID != data.Messages[id][i].ID || m.Blocks[0].Text != data.Messages[id][i].Blocks[0].Text {
						t.Fatalf("message %d lost or reordered", i)
					}
				}
			}
			snapshot, err := client.Snapshot(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			check(snapshot)
			if encoding == "identity" {
				reply, err := client.State(t.Context(), "messages", id)
				if err != nil {
					t.Fatal(err)
				}
				var state contracts.Snapshot
				if err := json.Unmarshal(reply.Value, &state.Messages); err != nil {
					t.Fatal(err)
				}
				check(state)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			events, err := client.Subscribe(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			next := streamEventsWithin(t, events, 2*time.Minute)
			for i := range 2 {
				if i > 0 {
					client.NetworkChanged()
					if next().Kind != contracts.EventConnectionDisconnected || next().Kind != contracts.EventConnectionConnected {
						t.Fatal("missing connection transition")
					}
				}
				event := next()
				if event.Snapshot == nil {
					t.Fatalf("expected complete snapshot, got %s", event.Kind)
				}
				check(*event.Snapshot)
				check(client.LocalSnapshot())
			}
		})
	}
}

// Break a real subscription just after a non-final record has been flushed.
type interruptProjection struct {
	http.ResponseWriter
	isPart bool
}

func (w *interruptProjection) Write(data []byte) (int, error) {
	if bytes.Contains(data, []byte("event: projection")) {
		w.isPart = true
	}
	return w.ResponseWriter.Write(data)
}

func (w *interruptProjection) Flush() {
	w.ResponseWriter.(http.Flusher).Flush()
	if w.isPart {
		panic(http.ErrAbortHandler)
	}
}

func TestWorkspaceSnapshotInterruptedFile(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	core := openTestHost(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: dir}}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.CreateSession(ctx, contracts.CreateSession{ProjectID: state.Projects[0].ID}); err != nil {
		t.Fatal(err)
	}
	state, err = core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	request := contracts.LinkedFileRequest{SessionID: state.Sessions[0].ID, Path: "a.txt"}
	before, err := core.ReadWorkspaceLinkedFile(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	host := serveTestHost(t, core)
	var attempts atomic.Int32
	cursor := make(chan string, 1)
	reconnect := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/events" {
			switch attempts.Add(1) {
			case 1:
				w = &interruptProjection{ResponseWriter: w}
			case 2:
				cursor <- r.Header.Get("Last-Event-ID")
				select {
				case <-reconnect:
				case <-r.Context().Done():
					return
				}
			}
		}
		host.handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, host.tokens[hostauth.Read])
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	client.http.Transport.(*http.Transport).DisableCompression = true
	if _, err := client.Snapshot(ctx); err != nil {
		t.Fatal(err)
	}
	events, err := client.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	next := streamEvents(t, events)
	initial := next()
	if initial.Snapshot == nil || initial.Snapshot.Files[0] != before.File {
		t.Fatal("missing original file")
	}
	// The original text fits the editor, even though its JSON exceeds 64 MiB.
	text := strings.Repeat("<", 12<<20)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	if err := core.ChangeFile(ctx, contracts.ChangeFile{Action: contracts.FileOpen, ID: before.File.ID}); err != nil {
		t.Fatal(err)
	}
	last := initial.Sequence
	for {
		event := next()
		if event.Kind == contracts.EventConnectionDisconnected {
			break
		}
		if event.Kind != contracts.EventProjectFilesChanged {
			t.Fatalf("unexpected event before disconnect: %s", event.Kind)
		}
		last = event.Sequence
	}
	if held := client.LocalSnapshot(); held.Files[0] != before.File {
		t.Fatal("a partial transfer replaced the previous file")
	}
	close(reconnect)
	if next().Kind != contracts.EventConnectionConnected {
		t.Fatal("subscription did not recover")
	}
	if got := <-cursor; !strings.HasSuffix(got, fmt.Sprintf(":%d", last)) {
		t.Fatalf("advanced past unassembled file: %s, expected sequence %d", got, last)
	}
	for {
		event := next()
		if event.Snapshot != nil {
			f := event.Snapshot.Files[0]
			if f.Content != text || !f.Loaded || f.Version != contracts.FileVersion([]byte(text)) {
				t.Fatal("resumed stream did not restore changed version")
			}
			break
		}
	}
}
