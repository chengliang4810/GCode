package remote

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/host/subscription"
	"gcode/internal/model"
	"gcode/internal/projection"
	"gcode/internal/session"
	"gcode/internal/workspace"
)

func TestWorkspaceSnapshotLargeShellChanges(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	state := protocolData(2, 1, 1)
	session := &state.Sessions[0]
	session.CWD = t.TempDir()
	rows, minimumBytes := 360000, projectionLimit
	if testing.Short() {
		rows, minimumBytes = 2*changePageLines, partBytes
	}
	write := func(line string) {
		t.Helper()
		for _, name := range []string{"a.txt", "b.txt"} {
			if err := os.WriteFile(filepath.Join(session.CWD, name), []byte(strings.Repeat(line+"\n", rows)), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	write("a")
	before := workspace.BeforeShell(session.CWD)
	write("b")
	captured := before.Changes(*session, model.Call{ID: "shell-rewrite", Name: "shell"})
	plans := workspace.PlanChanges(state.Changes, session.ID, captured)
	plans.Compute()
	plans.Apply(&state, *session)
	if len(state.Changes) != 2 {
		t.Fatalf("captured %d changes", len(state.Changes))
	}
	for _, change := range state.Changes {
		if change.ContentUnavailable || change.Additions != rows || change.Deletions != rows ||
			len(change.Hunks) != 1 || len(change.Hunks[0].Lines) != 2*rows {
			t.Fatalf("%s did not produce the full diff", change.Path)
		}
	}
	raw, err := json.Marshal(state.Changes)
	if err != nil || len(raw) <= minimumBytes {
		t.Fatalf("changes encoded to %d bytes: %v", len(raw), err)
	}
	t.Logf("%d bytes per file, %d diff lines, %d bytes in the changes domain", 2*rows, 4*rows, len(raw))
	check := func(source string, got []contracts.Change) {
		t.Helper()
		if len(got) != len(state.Changes) {
			t.Fatalf("%s returned %d changes", source, len(got))
		}
		for i, want := range state.Changes {
			c := got[i]
			if c.ID != want.ID || c.Path != want.Path || c.SessionID != want.SessionID ||
				c.OldContent != want.OldContent || c.NewContent != want.NewContent ||
				c.Additions != rows || c.Deletions != rows || len(c.Hunks) != 1 ||
				c.Hunks[0].Header != want.Hunks[0].Header || !slices.Equal(c.Hunks[0].Lines, want.Hunks[0].Lines) {
				t.Fatalf("%s altered %s", source, want.Path)
			}
		}
	}
	core := openSnapshotHost(t, state)
	local, err := core.Snapshot(ctx, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	check("persisted host", local.Changes)
	client := openTestClient(t, core)
	client.http.Transport.(*http.Transport).DisableCompression = true
	if other, err := client.Snapshot(ctx, state.Sessions[1].ID); err != nil || len(other.Changes) != 0 {
		t.Fatalf("unrelated session received %d changes: %v", len(other.Changes), err)
	}
	snapshot, err := client.Snapshot(ctx, session.ID)
	if err != nil {
		t.Fatalf("scoped HTTP snapshot: %v", err)
	}
	check("HTTP snapshot", snapshot.Changes)
	reply, err := client.State(ctx, "changes", session.ID)
	if err != nil {
		t.Fatal(err)
	}
	var domain []contracts.Change
	if err := json.Unmarshal(reply.Value, &domain); err != nil {
		t.Fatal(err)
	}
	check("domain", domain)
	events, err := client.Subscribe(ctx, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	next := func() contracts.Event {
		t.Helper()
		select {
		case event, ok := <-events:
			if !ok {
				t.Fatal("subscription closed")
			}
			return event
		case <-ctx.Done():
			t.Fatal(ctx.Err())
			return contracts.Event{}
		}
	}
	initial := next()
	if initial.Snapshot == nil {
		t.Fatalf("missing subscription snapshot: %s", initial.Kind)
	}
	check("subscription", initial.Snapshot.Changes)
	view := *initial.Snapshot
	if err := core.DeleteSession(ctx, contracts.DeleteSession{ID: state.Sessions[1].ID}); err != nil {
		t.Fatal(err)
	}
	event := next()
	if event.Kind != contracts.EventSessionDeleted || !event.Replaces(contracts.DomainChanges) {
		t.Fatalf("expected changes update, got %s", event.Kind)
	}
	view, applied, err := projection.FoldEvent(view, event)
	if !applied || err != nil {
		t.Fatalf("apply: %v", err)
	}
	check("stream patch", view.Changes)
	view.Changes[0].Hunks[0].Lines[0].Text = "client edit"
	check("mirror", client.LocalSnapshot().Changes)
	client.NetworkChanged()
	if next().Kind != contracts.EventConnectionDisconnected || next().Kind != contracts.EventConnectionConnected {
		t.Fatal("missing connection transition")
	}
	resumed := next()
	if resumed.Snapshot == nil {
		t.Fatalf("no resumed snapshot: %s", resumed.Kind)
	}
	check("resumed subscription", resumed.Snapshot.Changes)
}

func TestWorkspaceProjectionLargeEditMessage(t *testing.T) {
	s := contracts.Session{ID: "editing", CWD: t.TempDir()}
	path := filepath.Join(s.CWD, "large.txt")
	const rows = 560000
	// Two small edits at opposite ends leave no common prefix or suffix.
	original := "first\n" + strings.Repeat("x\n", rows) + "last\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	call := model.Call{ID: "replace-ends", Name: "edit", Arguments: `{"path":"large.txt","edits":[{"oldText":"first","newText":"start"},{"oldText":"last","newText":"end"}]}`}
	m := contracts.Message{ID: "reply", SessionID: s.ID, Role: "assistant"}
	session.ShowTool(&m, session.NewToolCall(call, time.Now()), false)
	before := workspace.BeforeEdit(path)
	tools, owner := agent.NewToolSet(t.Context(), agent.RunToolOptions{})
	defer owner.Close()
	index := slices.IndexFunc(tools, func(tool agent.Tool) bool { return tool.Definition().Name == call.Name })
	if index < 0 || before == nil {
		t.Fatal("edit tool or baseline unavailable")
	}
	read := slices.IndexFunc(tools, func(tool agent.Tool) bool { return tool.Definition().Name == "read" })
	if read < 0 {
		t.Fatal("read tool unavailable")
	}
	for _, offset := range []int{1, rows + 2} {
		args, err := json.Marshal(map[string]any{"path": "large.txt", "offset": offset, "limit": 1})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tools[read].Execute(t.Context(), s.CWD, args); err != nil {
			t.Fatal(err)
		}
	}
	out, err := tools[index].Execute(t.Context(), s.CWD, json.RawMessage(call.Arguments))
	if err != nil {
		t.Fatal(err)
	}
	changes := before.Changes(s, call)
	if len(changes) != 1 || len(changes[0].Hunks) != 1 || len(changes[0].Hunks[0].Lines) != 2*(rows+2) {
		t.Fatal("missing full edit diff")
	}
	session.FinishTool(&m, agent.ToolEnded{Call: call, Output: out.Text}, time.Now(), changes)
	data, err := json.Marshal(m.Blocks[0].Tool.Diff)
	if err != nil || len(data) <= projectionLimit {
		t.Fatalf("single edit diff encoded to %d bytes: %v", len(data), err)
	}
	t.Logf("edit of %d bytes produced a %d-byte diff", len(original), len(data))
	var feed subscription.Feed
	events := feed.Subscribe(contracts.Snapshot{}, []string{s.ID}, nil)
	<-events
	feed.Publish(contracts.Event{Kind: contracts.EventMessageChanged, SessionID: s.ID, Message: &m}, nil, nil, nil)
	feed.Remove(events)
	req := httptest.NewRequest(http.MethodGet, "/v1/events", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	response := httptest.NewRecorder()
	Server{}.writeEvents(response, req, "stream", nil, events, nil)
	reader, err := gzip.NewReader(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(nil, 2*partBytes)
	event, cursor, err := new(clientEventStream).readEvent(scanner)
	if err != nil || cursor != "stream:1" || event.Message == nil || len(event.Message.Blocks) != 1 {
		t.Fatalf("missing live edit: %s, %v", cursor, err)
	}
	got := event.Message.Blocks[0].Tool.Diff
	want := changes[0]
	if got == nil || got.ID != want.ID || got.OldContent != original || got.NewContent != want.NewContent ||
		len(got.Hunks) != 1 || !slices.Equal(got.Hunks[0].Lines, want.Hunks[0].Lines) {
		t.Fatal("segmented edit lost changes")
	}
}

func TestWorkspaceProjectionChangePages(t *testing.T) {
	s := contracts.Session{ID: "editing", CWD: t.TempDir()}
	path := filepath.Join(s.CWD, "small.txt")
	rows := changePageLines/2 + 1
	if err := os.WriteFile(path, []byte(strings.Repeat("a\n", rows)), 0600); err != nil {
		t.Fatal(err)
	}
	before := workspace.BeforeEdit(path)
	if before == nil {
		t.Fatal("missing edit baseline")
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("b\n", rows)), 0600); err != nil {
		t.Fatal(err)
	}
	state := contracts.Snapshot{Revision: 12, Changes: before.Changes(s, model.Call{ID: "change", Name: "edit"})}
	patch := projection.SelectSections(state, []contracts.Domain{contracts.DomainChanges}, []string{s.ID})
	events := make(chan contracts.Event, 1)
	events <- contracts.Event{Kind: contracts.EventSessionNavigated, SessionID: s.ID, Sequence: 7, Update: patch}
	close(events)
	response := httptest.NewRecorder()
	Server{}.writeEvents(response, httptest.NewRequest(http.MethodGet, "/v1/events", nil), "stream", nil, events, nil)
	if len(patch.State.Changes) != 1 || len(patch.State.Changes[0].Hunks) != 1 ||
		len(patch.State.Changes[0].Hunks[0].Lines) != 2*rows || patch.State.Changes[0].NewContent == "" {
		t.Fatal("projection mutated the host's diff")
	}
	stream := response.Body.Bytes()
	final := bytes.Index(stream, []byte("id: stream:7"))
	if final < 0 || bytes.Count(stream, []byte(`"hunk":1`)) != 2 {
		t.Fatal("expected two pages and a final cursor")
	}
	read := func(data []byte) (contracts.Event, string, error) {
		scanner := bufio.NewScanner(bytes.NewReader(data))
		scanner.Buffer(nil, 2*partBytes)
		return new(clientEventStream).readEvent(scanner)
	}
	if event, cursor, err := read(stream[:final]); err == nil || cursor != "" || event.Update != nil {
		t.Fatal("an incomplete transfer advanced the subscription")
	}
	event, cursor, err := read(stream)
	if err != nil || cursor != "stream:7" {
		t.Fatalf("complete transfer: %s, %v", cursor, err)
	}
	old := contracts.Snapshot{Revision: 11, Changes: []contracts.Change{{ID: "retained"}}}
	next, applied, err := projection.FoldEvent(old, event)
	if !applied || err != nil || len(next.Changes) != 1 || len(next.Changes[0].Hunks) != 1 ||
		!slices.Equal(next.Changes[0].Hunks[0].Lines, state.Changes[0].Hunks[0].Lines) {
		t.Fatalf("incomplete diff after folding a valid patch: %v", err)
	}
	// Drop the last page, but preserve consecutive transport numbering. The
	// hunk's declared length must prevent committing a plausible prefix.
	records := bytes.Split(stream, []byte("\n\n"))
	if len(records) != 5 {
		t.Fatalf("expected body, two pages and metadata, got %d records", len(records)-1)
	}
	records[2] = bytes.Replace(records[3], []byte(`"part":4`), []byte(`"part":3`), 1)
	broken, _, err := read(bytes.Join(records[:3], []byte("\n\n")))
	if err != nil || broken.Update == nil {
		t.Fatalf("damaged patch did not reach domain validation: %v", err)
	}
	if applied, err := broken.Update.ApplyTo(&old); err == nil || applied || old.Revision != 11 ||
		len(old.Changes) != 1 || old.Changes[0].ID != "retained" {
		t.Fatal("missing page replaced the previous changes")
	}
}

func TestWorkspaceProjectionChangeWire(t *testing.T) {
	hunks := []contracts.DiffHunk{
		{Lines: []contracts.DiffLine{
			{Kind: "deletion", Text: "中文\n\t\x00\"\\<>&\u2028\u2029", OldLine: 123456},
			{Kind: "addition", Text: `,"oldLine":7,"newLine":8}`, NewLine: 654321},
		}},
		{Lines: []contracts.DiffLine{{Kind: "addition", Text: strings.Repeat("x", partBytes), NewLine: 1}}},
		{Lines: []contracts.DiffLine{{Kind: "deletion", Text: "\xff", OldLine: 3}}},
		{Lines: []contracts.DiffLine{{Kind: "context", Text: "unchanged", OldLine: 3, NewLine: 2}}},
	}
	changes := []contracts.Change{{Hunks: hunks}}
	var reader projectionReader
	pages, parts := 0, 0
	writer := projectionWriter{
		observe: func(key projectionKey, data []byte) error {
			if key.Hunk == 0 {
				return nil
			}
			pages++
			want, err := json.Marshal(hunks[pages-1].Lines)
			if err != nil || key.Hunk != pages || !bytes.Equal(data, want) {
				t.Fatalf("page %d changed the snapshot tag input: %v", pages, err)
			}
			return nil
		},
		write: func(line []byte, final bool) error {
			parts++
			var part projectionPart
			if err := json.Unmarshal(line, &part); err != nil {
				return err
			}
			want, err := json.Marshal(part)
			if err != nil || final || part.Number != parts || part.Change != 1 || !bytes.Equal(line, want) {
				t.Fatalf("part %d changed the wire encoding: %v", parts, err)
			}
			_, err = reader.accept(line)
			return err
		},
	}
	if err := writer.changes(changes); err != nil {
		t.Fatal(err)
	}
	if pages != len(hunks) || parts != len(hunks)+2 {
		t.Fatalf("got %d pages in %d parts", pages, parts)
	}
	if err := reader.bodies.restoreChanges(changes); err != nil {
		t.Fatal(err)
	}
	for i, h := range hunks {
		data, err := json.Marshal(h.Lines)
		if err != nil {
			t.Fatal(err)
		}
		var want []contracts.DiffLine
		if err := json.Unmarshal(data, &want); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(changes[0].Hunks[i].Lines, want) {
			t.Fatalf("changed lines in hunk %d", i+1)
		}
	}
}

func TestWorkspaceProjectionChangePageValidation(t *testing.T) {
	const line = `{"kind":"deletion","text":"a","oldLine":1,"newLine":0}`
	for _, tc := range []struct{ name, raw string }{
		{"reordered", `[{"newLine":3, "kind":"addition","text":"b","oldLine":0}]`},
		{"escaped", `[{"kind":"addition","text":"\uD83D\uDE00\/","oldLine":0,"newLine":2}]`},
		{"truncated", "[" + line},
		{"too many", "[" + line + "," + line + "]"},
		{"leading zero", "[" + strings.Replace(line, ":1", ":01", 1) + "]"},
		{"plus sign", "[" + strings.Replace(line, ":1", ":+1", 1) + "]"},
		{"overflow", "[" + strings.Replace(line, ":1", ":18446744073709551616", 1) + "]"},
		{"bad escape", "[" + strings.Replace(line, `"a"`, `"\x61"`, 1) + "]"},
		{"trailing data", "[" + line + "]0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var bodies projectionBodies
			if err := bodies.acceptChange(projectionKey{Change: 1}, []byte(`{"counts":[1]}`)); err != nil {
				t.Fatal(err)
			}
			var want []contracts.DiffLine
			valid := json.Unmarshal([]byte(tc.raw), &want) == nil && len(want) == 1
			err := bodies.acceptChange(projectionKey{Change: 1, Hunk: 1}, []byte(tc.raw))
			if (err == nil) != valid {
				t.Fatalf("accepted=%v want %v, error %v", err == nil, valid, err)
			}
			changes := []contracts.Change{{Hunks: []contracts.DiffHunk{{}}}}
			err = bodies.restoreChanges(changes)
			if (err == nil) != valid || valid && !slices.Equal(changes[0].Hunks[0].Lines, want) {
				t.Fatalf("restore mismatch: %v", err)
			}
		})
	}
}

func TestWorkspaceProjectionChangePartValidation(t *testing.T) {
	for _, tc := range []struct{ name, encoded string }{
		{"standard", "YQ=="},
		{"escaped", `\u0059Q==`},
		{"raw carriage return", "Y\rQ=="},
		{"raw newline", "YQ\n=="},
		{"bad alphabet", "Y!Q="},
		{"missing padding", "YQ"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line := []byte(`{"part":1,"change":1,"more":true,"data":"` + tc.encoded + `"}`)
			var want projectionPart
			valid := json.Unmarshal(line, &want) == nil
			var reader projectionReader
			_, err := reader.accept(line)
			if (err == nil) != valid || valid && !bytes.Equal(reader.buf.Bytes(), want.Data) {
				t.Fatalf("accepted=%v want %v, error %v", err == nil, valid, err)
			}
		})
	}
}
