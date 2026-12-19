package engine

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestSessionRecoveryAfterAbruptProcessExit(t *testing.T) {
	const key = "GCODE_TEST_SESSION_CRASH_DIRECTORY"
	const stop = 23
	if home := os.Getenv(key); home != "" {
		core := openStorageTestCore(t, home)
		core.mu.Lock()
		session := newTestSession(t, core, "", "committed title")
		core.state.Sessions[core.sessionIndex(session.ID)].Status = contracts.Working
		began := time.Unix(100, 0)
		budget := int64(24000)
		core.state.Sessions[core.sessionIndex(session.ID)].Goal = &contracts.SessionGoal{ID: "goal", Objective: "finish the file", Revision: 8, Status: contracts.GoalActive, ActiveSince: &began, LastSeenAt: began.Add(6 * time.Second), TimeUsedMS: 250, TokenBudget: &budget}
		core.state.Runs = []contracts.Run{{ID: "run", SessionID: session.ID, Status: contracts.RunStatusRunning, StartedAt: time.Now()}}
		core.appendUserLocked(session.ID, "change one file")
		core.appendTaskInputLocked(session, model.Message{Role: "user", Text: "change one file", UserInput: true, InputIDs: []string{core.state.Messages[session.ID][0].ID}})
		core.appendTaskInputLocked(session, model.Message{Role: "assistant", Calls: []model.Call{{ID: "done", Name: "write", Arguments: "{}"}, {ID: "pending", Name: "shell", Arguments: "{}"}}})
		core.appendTaskInputLocked(session, model.Message{Role: "tool", CallID: "done", Text: "result already recorded"})
		core.state.Messages[session.ID] = append(core.state.Messages[session.ID], contracts.Message{ID: "assistant", SessionID: session.ID, Role: "assistant", Streaming: true, Blocks: []contracts.Block{
			{Kind: "tool", Tool: &contracts.ToolCall{ID: "done", Status: "completed", Output: "result already recorded"}},
			{Kind: "tool", Tool: &contracts.ToolCall{ID: "pending", Status: "running"}},
		}})
		if err := core.persistProgressLocked(session.ID); err != nil {
			t.Fatal(err)
		}
		disk, err := core.readSessionDisk(session, core.sessionRecords[session.ID])
		if err != nil {
			t.Fatal(err)
		}
		disk.Session.Title = "unpublished title"
		batch, _, err := core.encodeSessionJournal(disk, disk.journal.revision, journalFork{}, "")
		if err != nil {
			t.Fatal(err)
		}
		folder, err := core.openStoredSessionDirectory(session.StorageRootID, session.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := storage.AppendSessionJournal(folder, disk.journal.position, batch.Write); err != nil {
			t.Fatal(err)
		}
		os.Exit(stop)
	}
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSessionRecoveryAfterAbruptProcessExit$")
	cmd.Env = append(os.Environ(), key+"="+home)
	output, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != stop {
		t.Fatalf("crash writer: %v\n%s", err, output)
	}
	for i := range 2 {
		core := openStorageTestCore(t, home)
		t.Cleanup(func() { _ = core.Close() })
		if len(core.state.Sessions) != 1 {
			t.Fatal("index did not recover the session")
		}
		session := core.state.Sessions[0]
		if goal := session.Goal; goal == nil || goal.Status != contracts.GoalPaused || goal.Revision != 9 || goal.ActiveSince != nil || goal.TimeUsedMS != 6250 || goal.TokenBudget == nil || *goal.TokenBudget != 24000 {
			t.Fatalf("index goal did not pause at the recorded time: %+v", goal)
		}
		if session.Title != "committed title" || session.Status != contracts.Idle || session.LastOutcome != "interrupted" || len(core.runs) != 0 {
			t.Fatal("interrupted execution restarted or uncommitted metadata leaked", session)
		}
		snap, err := core.Snapshot(ctx, session.ID)
		if err != nil || len(snap.Runs) != 1 || snap.Runs[0].Status != contracts.RunStatusInterrupted || len(snap.Messages[session.ID]) != 2 {
			t.Fatal("run was not settled", err)
		}
		response := snap.Messages[session.ID][1]
		if response.Streaming || response.Blocks[0].Tool.Status != "completed" || response.Blocks[1].Tool.Status != "interrupted" {
			t.Fatal("tool cards lost their completion boundary")
		}
		disk, err := core.readSessionDisk(session, core.sessionRecords[session.ID])
		if err != nil {
			t.Fatal(err)
		}
		if goal := disk.Session.Goal; goal == nil || goal.Status != contracts.GoalPaused || goal.Revision != 9 || goal.TimeUsedMS != 6250 || goal.Reason != "The host restarted. Resume the goal to continue." {
			t.Fatalf("recovered session goal differs from index: %+v", goal)
		}
		for _, view := range [][]model.Message{disk.History, disk.Context} {
			if len(view) != 4 || view[2].CallID != "done" || view[2].Text != "result already recorded" || view[3].CallID != "pending" || !view[3].IsError {
				t.Fatalf("restart %d discarded or duplicated a side effect: %+v", i, view)
			}
		}
		data, err := os.ReadFile(filepath.Join(core.storage.Directory(), "sessions", session.ID, storage.SessionJournal))
		if err != nil || bytes.Contains(data, []byte("unpublished title")) {
			t.Fatal("uncommitted revision survived the repair", err)
		}
		if err := core.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
