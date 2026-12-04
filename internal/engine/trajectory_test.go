package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func setCallTrajectoryEnabled(t testing.TB, core *Engine, enabled bool) {
	t.Helper()
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	settings := state.Settings
	settings.General.CallTrajectoryEnabled = enabled
	if err := core.Execute(t.Context(), contracts.Command{Kind: "settings.update", Settings: &settings}); err != nil {
		t.Fatal(err)
	}
}

func TestCallTrajectoryTogglePreservesHistory(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		goalResponse(w, model.Chat, "reply", nil, true)
	}))
	ctx := t.Context()
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if state.Settings.General.CallTrajectoryEnabled {
		t.Fatal("call trajectory is enabled by default")
	}
	sendGoal(t, core, "Default disabled")
	state = waitSubagentState(t, core, runsFinished)
	session := state.Sessions[0]
	send := func(text string) {
		t.Helper()
		if err := core.Execute(ctx, contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{
			SessionID: session.ID, ModelID: "goal/model", Text: text,
		}}); err != nil {
			t.Fatal(err)
		}
		state = waitSubagentState(t, core, runsFinished, session.ID)
		if state.Sessions[0].LastOutcome != "completed" {
			t.Fatalf("model turn %q did not complete: %s", text, state.Sessions[0].LastOutcome)
		}
	}
	read := func() contracts.ModelTrajectory {
		t.Helper()
		report, err := core.ReadModelTrajectory(ctx, session.ID)
		if err != nil {
			t.Fatal(err)
		}
		return report
	}
	assertHidden := func() {
		t.Helper()
		if report := read(); report.SessionID != session.ID || len(report.Records) != 0 || report.Truncated {
			t.Fatalf("disabled trajectory returned a nonempty report: %+v", report)
		}
	}
	if session.LastOutcome != "completed" {
		t.Fatalf("default-disabled model turn did not complete: %s", session.LastOutcome)
	}
	dir := filepath.Join(core.storage.Directory(), "sessions", session.ID, "trajectory")
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("default-disabled turn created trajectory storage or lookup failed: %v", err)
	}
	// A regular file in place of the directory would make an enabled read fail.
	if err := os.WriteFile(dir, []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	assertHidden()
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}

	setCallTrajectoryEnabled(t, core, true)
	send("Enabled")
	before := read()
	if len(before.Records) != 1 || before.Records[0].CompletedAt == nil || before.Records[0].Response == nil ||
		before.Records[0].Response.Message.Text != "reply" {
		t.Fatalf("enabled turn did not return one completed model call: %+v", before)
	}
	staleRecorder := core.trajectoryRecorder(session, "stale-turn", "main")
	setCallTrajectoryEnabled(t, core, false)
	staleRecorder(model.Invocation{ID: "stale", Attempt: 1, StartedAt: time.Now()})
	send("Disabled again")
	assertHidden()

	setCallTrajectoryEnabled(t, core, true)
	if after := read(); !reflect.DeepEqual(after, before) {
		t.Fatalf("re-enabling did not restore exactly the original trajectory: before=%d after=%d", len(before.Records), len(after.Records))
	}
}

func TestTrajectoryEncodedContentAndTruncation(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	core, err := openExecutionFixture(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	setCallTrajectoryEnabled(t, core, true)
	if err := core.Execute(context.Background(), contracts.Command{Kind: "session.create", Name: "Encoding"}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	session := snapshot.Sessions[0]
	for _, tc := range []struct {
		name string
		text string
	}{
		{"normal", "中文\n<request>"},
		{"oversized", strings.Repeat("x", trajectoryRecordSize+1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record := contracts.ModelInvocation{
				SessionID: session.ID,
				Invocation: model.Invocation{
					ID: tc.name, Attempt: 1, StartedAt: time.Unix(1, 0), System: tc.text,
					Response: &model.Result{Message: model.Message{Role: "assistant", Text: "原始回复"}},
				},
			}
			if err := core.writeTrajectory(session, record); err != nil {
				t.Fatal(err)
			}
			if record.System != tc.text || record.Response.Message.Text != "原始回复" || record.Truncated {
				t.Fatal("saving diagnostics mutated the caller's request or response")
			}
			expected := record
			if tc.name == "oversized" {
				expected.Truncated = true
				expected.System = "[request context omitted: record size limit]"
				response := *record.Response
				response.Message = model.Message{Role: "assistant", Text: "[response content omitted: record size limit]"}
				expected.Response = &response
			}
			want, err := json.MarshalIndent(expected, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			folder, err := core.trajectoryDirectory(session, false)
			if err != nil {
				t.Fatal(err)
			}
			defer folder.Close()
			name := fmt.Sprintf("call-%019d-%s-%03d.json", record.StartedAt.UnixNano(), record.ID, record.Attempt)
			got, err := folder.ReadFile(name)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("saved trajectory differs from the expected JSON: %v", err)
			}
		})
	}
}

func TestTrajectoryOwnershipRetentionAndMissingHistory(t *testing.T) {
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionFixture(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	setCallTrajectoryEnabled(t, core, true)
	ctx := context.Background()
	if err := core.Execute(ctx, contracts.Command{Kind: "session.create", Name: "Trace"}); err != nil {
		t.Fatal(err)
	}
	snapshot, _ := core.Snapshot(ctx)
	session := snapshot.Sessions[0]
	empty, err := core.ReadModelTrajectory(ctx, session.ID)
	if err != nil || len(empty.Records) != 0 {
		t.Fatal("history without real diagnostics must remain empty")
	}
	record := core.trajectoryRecorder(session, "turn", "main")
	start := time.Now()
	for i := range trajectoryMaxRecords + 2 {
		record(model.Invocation{ID: "record", Attempt: i + 1, StartedAt: start.Add(time.Duration(i) * time.Millisecond),
			System: strings.Repeat("s", 64), Response: &model.Result{Message: model.Message{Role: "assistant", Text: "answer"}}})
	}
	report, err := core.ReadModelTrajectory(ctx, session.ID)
	if err != nil || len(report.Records) != trajectoryMaxRecords || !report.Truncated || report.Records[0].Attempt != 3 {
		t.Fatalf("trajectory retention lost recent records: records=%d truncated=%v error=%v", len(report.Records), report.Truncated, err)
	}
	if report.Records[0].Error == "" {
		t.Fatal("abandoned call was presented as still running")
	}
	record(model.Invocation{ID: "oversized", Attempt: 1, StartedAt: start.Add(time.Second),
		System: strings.Repeat("x", trajectoryRecordSize+1)})
	bounded, err := core.ReadModelTrajectory(ctx, session.ID)
	if err != nil || !bounded.Truncated || len(bounded.Records) == 0 ||
		!strings.Contains(bounded.Records[len(bounded.Records)-1].System, "omitted") {
		t.Fatal("oversized context was not explicitly bounded")
	}
	if _, err := core.ReadModelTrajectory(ctx, "../another-session"); err == nil {
		t.Fatal("foreign session path accepted")
	}
	folder, err := core.trajectoryDirectory(session, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := folder.WriteFile("user-note.txt", []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	const foreign = "call-0000000000000000001-foreign-001.json"
	if err := folder.WriteFile(foreign, []byte("foreign content"), 0600); err != nil {
		t.Fatal(err)
	}
	defer folder.Close()
	if err := core.Execute(ctx, contracts.Command{Kind: "session.delete", ID: session.ID}); err != nil {
		t.Fatal(err)
	}
	waitSessionCleanup(t, core)
	if _, err := folder.Stat("user-note.txt"); err != nil {
		t.Fatal("deleting diagnostics removed an unrelated file")
	}
	entries, err := folder.ReadFile("user-note.txt")
	if err != nil || string(entries) != "preserve" {
		t.Fatal("foreign content changed")
	}
	if content, err := folder.ReadFile(foreign); err != nil || string(content) != "foreign content" {
		t.Fatal("a filename pattern was mistaken for ownership")
	}
}
