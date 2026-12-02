package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestTeamProcessRestartPreservesPendingQuestionAndBlocksUnknownEffect(t *testing.T) {
	home := t.TempDir()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, binary, "-test.run=^TestTeamCrashWorker$")
	child.Env = append(os.Environ(), "GCODE_TEST_TEAM_CRASH_HOME="+home)
	child.Stdout, child.Stderr = os.Stdout, os.Stderr
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = child.Process.Kill() })
	marker := filepath.Join(home, "after-effect")
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			_ = child.Wait()
			t.Fatal("child did not reach the persisted effect")
		case <-time.After(20 * time.Millisecond):
		}
	}
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = child.Wait()
	core := openStorageTestCore(t, home)
	defer core.Close()
	core.mu.Lock()
	defer core.mu.Unlock()
	if len(core.state.TeamRuns) != 1 || core.state.TeamRuns[0].Status != "paused" {
		t.Fatalf("restart woke the team: %+v", core.state.TeamRuns)
	}
	team := core.state.TeamRuns[0]
	if len(team.Tasks) != 2 || team.Tasks[0].Status != "completed" || team.Tasks[1].OwnerID != team.Members[0].ID {
		t.Fatalf("task progress or ownership lost: %+v", team)
	}
	memberID := team.Members[0].SessionID
	if err := core.ensureSessionDataLocked(memberID); err != nil {
		t.Fatal(err)
	}
	if err := core.ensureSessionDataLocked(team.SessionID); err != nil {
		t.Fatal(err)
	}
	if question := core.lookupTeamQuestionLocked(team.SessionID, "question-before-crash"); question == nil || question.Resolved {
		t.Fatal("waiting question disappeared or was settled at startup")
	}
	if block := core.teamSessionBlockLocked(memberID); block != "Bash (uncertain-call)" {
		t.Fatalf("uncertain effect was replayable: %q", block)
	}
	calls := pendingTeamCalls(core.context[memberID])
	if len(calls) != 1 || calls[0].ID != "uncertain-call" {
		t.Fatalf("lost pending action or replayed a completed tool: %+v", calls)
	}
	if err := core.executeTeamCommandLocked(contracts.Command{Kind: "team.resolve", Team: &contracts.TeamCommand{
		TeamID: team.ID, MemberID: team.Members[0].ID, CallID: "uncertain-call",
		Action: "completed", Text: "verified the existing file",
	}}); err != nil {
		t.Fatal(err)
	}
	if block := core.teamSessionBlockLocked(memberID); block != "" || len(pendingTeamCalls(core.context[memberID])) != 0 {
		t.Fatal("verified action was not settled")
	}
}

func TestTeamCrashWorker(t *testing.T) {
	home := os.Getenv("GCODE_TEST_TEAM_CRASH_HOME")
	if home == "" {
		return
	}
	core := openStorageTestCore(t, home)
	core.mu.Lock()
	lead := newTestSession(t, core, "", "Team lead")
	member := newTestSession(t, core, "", "Worker")
	index := core.sessionIndex(member.ID)
	member.TeamID, member.TeamMemberID, member.ParentSessionID = "team", "worker", lead.ID
	core.state.Sessions[index] = member
	core.state.TeamRuns = []contracts.TeamRun{{
		ID: "team", SessionID: lead.ID, Name: "Test team", Status: "active",
		Members: []contracts.TeamMember{{ID: member.TeamMemberID, SessionID: member.ID, Status: "running"}},
		Tasks:   []contracts.TeamTask{{ID: "done", Status: "completed", Result: "saved"}, {ID: "todo", Status: "running", OwnerID: member.TeamMemberID}},
	}}
	core.state.Messages[lead.ID] = []contracts.Message{{
		ID: "wait", SessionID: lead.ID, Streaming: true,
		Blocks: []contracts.Block{{Kind: "question", Question: &contracts.Question{
			ID: "question-before-crash", Pages: []contracts.QuestionPage{{Question: "Keep going?"}},
		}}},
	}}
	core.saveTeamQuestionLocked(lead.ID, "question-before-crash")
	call := model.Call{ID: "uncertain-call", Name: "Bash", Arguments: `{"command":"write file"}`}
	core.history[member.ID] = []model.Message{
		{Role: "assistant", Calls: []model.Call{{ID: "saved", Name: "Read"}}},
		{Role: "tool", CallID: "saved", Text: "read once"},
		{Role: "assistant", Calls: []model.Call{call}},
	}
	core.context[member.ID] = model.CloneMessages(core.history[member.ID])
	if err := core.persistLocked(lead.ID, member.ID); err != nil {
		t.Fatal(err)
	}
	core.mu.Unlock()
	_, release, err := core.beforeTeamTool(t.Context(), member, &activeRun{}, call, false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	// Model an external effect with no tool receipt. The parent kills this
	// process after observing it, so Engine.Close never flushes the session.
	if err := os.WriteFile(filepath.Join(home, "after-effect"), []byte("executed once"), 0600); err != nil {
		t.Fatal(err)
	}
	<-t.Context().Done()
}

func TestTeamWorkspaceRejectsStaleWriteAndRecoversKnownWrite(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	core.mu.Lock()
	lead := newTestSession(t, core, "", "team lead")
	worker := newTestSession(t, core, "", "team member")
	worker.CWD, worker.TeamID, worker.TeamMemberID = lead.CWD, "team", "worker"
	core.state.Sessions[core.sessionIndex(worker.ID)] = worker
	core.state.TeamRuns = []contracts.TeamRun{{ID: "team", SessionID: lead.ID, Status: "active"}}
	core.mu.Unlock()
	target := filepath.Join(lead.CWD, "shared.txt")
	if err := os.WriteFile(target, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	arguments, _ := json.Marshal(map[string]string{"file_path": "shared.txt", "content": "verified"})
	read := model.Call{ID: "read", Name: "Read", Arguments: `{"file_path":"shared.txt"}`}
	write := model.Call{ID: "write", Name: "Write", Arguments: string(arguments)}
	_, release, err := core.beforeTeamTool(t.Context(), worker, &activeRun{}, read, false)
	if err != nil {
		t.Fatal(err)
	}
	release()
	if err := os.WriteFile(target, []byte("new by another member"), 0600); err != nil {
		t.Fatal(err)
	}
	_, release, err = core.beforeTeamTool(t.Context(), worker, &activeRun{}, write, false)
	if err == nil {
		release()
		t.Fatal("stale write was accepted")
	}
	_, release, err = core.beforeTeamTool(t.Context(), worker, &activeRun{}, read, false)
	if err != nil {
		t.Fatal(err)
	}
	release()
	core.mu.Lock()
	core.context[worker.ID] = []model.Message{{Role: "assistant", Calls: []model.Call{write}}}
	core.mu.Unlock()
	_, release, err = core.beforeTeamTool(t.Context(), worker, &activeRun{}, write, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("verified"), 0600); err != nil {
		release()
		t.Fatal(err)
	}
	release()
	core.mu.Lock()
	defer core.mu.Unlock()
	if err := core.verifyTeamEffectsLocked(worker.ID); err != nil {
		t.Fatal(err)
	}
	if calls := pendingTeamCalls(core.context[worker.ID]); len(calls) != 0 {
		t.Fatalf("verifiable write left replayable: %s", fmt.Sprint(calls))
	}
}

func TestTeamMailboxCommitsConsumptionWithModelHistory(t *testing.T) {
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	core.mu.Lock()
	defer core.mu.Unlock()
	lead := newTestSession(t, core, "", "Mail")
	core.state.TeamRuns = []contracts.TeamRun{{
		ID: "team", SessionID: lead.ID, Status: "active",
		Messages: []contracts.TeamMessage{{ID: "result", From: "worker", To: "lead", Text: "complete"}},
	}}
	messages := core.pendingTeamMessageLocked(lead.ID)
	if len(messages) != 1 {
		t.Fatalf("initial inbox = %+v", messages)
	}
	core.history[lead.ID] = append(core.history[lead.ID], messages[0])
	core.context[lead.ID] = model.CloneMessages(core.history[lead.ID])
	if _, err := core.recordTeamExecutionLocked(lead.ID, "", messages[0]); err != nil {
		t.Fatal(err)
	}
	disk, err := core.readSessionDisk(lead, core.sessionRecords[lead.ID])
	if err != nil {
		t.Fatal(err)
	}
	if got := core.pendingTeamMessageLocked(lead.ID); len(got) > 0 ||
		!slices.Contains(disk.Teams[0].Messages[0].Delivered, lead.ID) || disk.History[0].TeamMessageID != "result" {
		t.Fatalf("mail consumption was not committed with history: %+v", disk.Teams)
	}
}

func TestTeamUsageCountsOnlyItsOwnRuns(t *testing.T) {
	core := &Engine{state: contracts.Snapshot{
		TeamRuns: []contracts.TeamRun{{ID: "team", SessionID: "lead", Members: []contracts.TeamMember{{SessionID: "worker"}}}},
		Runs: []contracts.Run{
			{ID: "other", SessionID: "lead"},
			{ID: "lead-run", SessionID: "lead", TeamID: "team"},
			{ID: "worker-run", SessionID: "worker", TeamID: "team"},
			{ID: "worker-run", SessionID: "worker", TeamID: "team"},
		},
		Metrics: map[string]contracts.ConversationMetrics{
			"lead": {
				Total: contracts.ExecutionMetrics{Totals: contracts.ModelRequestTotals{Input: 3001}},
				OwnTurns: map[string]contracts.ExecutionMetrics{
					"other":    {Totals: contracts.ModelRequestTotals{Input: 3000}},
					"lead-run": {Totals: contracts.ModelRequestTotals{Input: 1}},
				},
			},
			"worker": {OwnTurns: map[string]contracts.ExecutionMetrics{
				"worker-run": {Totals: contracts.ModelRequestTotals{Input: 32}},
			}},
		},
	}}
	snapshot := core.state
	core.projectTeamUsageLocked(&snapshot)
	team := snapshot.TeamRuns[0]
	if team.Usage.Input != 33 || team.LeadUsage.Input != 1 || team.Members[0].Usage.Input != 32 ||
		core.state.TeamRuns[0].Members[0].Usage.Input != 0 {
		t.Fatalf("team usage was double counted or aliased: %+v", team)
	}
}

func TestTeamUnknownEffectWithoutHistoryStillBlocks(t *testing.T) {
	core := &Engine{
		teamCheckpoints: map[string]teamCheckpoint{
			"worker": {Effects: map[string]teamEffect{
				"interrupted": {Call: model.Call{ID: "interrupted", Name: "Bash"}},
			}},
		},
	}
	if blocked := core.teamSessionBlockLocked("worker"); blocked == "" {
		t.Fatal("an unconfirmed effect became replayable after losing its tool history")
	}
	if err := core.stageTeamEffectLocked("worker", "interrupted", "retry", ""); err == nil {
		t.Fatal("an absent tool call was accepted for retry")
	}
	if err := core.stageTeamEffectLocked("worker", "interrupted", "completed", "Verified"); err != nil {
		t.Fatal(err)
	}
	if blocked := core.teamSessionBlockLocked("worker"); blocked != "" {
		t.Fatalf("confirmed effect remains blocked: %s", blocked)
	}
}
