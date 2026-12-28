package legion

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
)

func TestRolledBackCandidateDoesNotReuseDiscardedBinding(t *testing.T) {
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	must(t, os.Mkdir(repo, 0700))
	_, err := gitworkspace.Output(t.Context(), repo, "init", "-b", "main")
	must(t, err)
	s, err := Open(base)
	must(t, err)
	must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionCreateSquad, Template: contracts.LegionAssault, ProjectID: "p"}))
	must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionDeploy, SquadID: s.Snapshot().Squads[0].ID, Task: "compare"}))
	plan := claim(t, s, contracts.LegionPlanning)
	must(t, s.Started(plan.JobID, "plan"))
	must(t, s.Finish(plan.JobID, `{"plan":"compare three approaches"}`, nil))
	must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionConfirm, OperationID: plan.OperationID}))
	job := claim(t, s, contracts.LegionImplementing)
	tree := filepath.Join(base, "provisional")
	_, err = gitworkspace.Output(t.Context(), repo, "worktree", "add", "--orphan", "-b", job.Branch, "--", tree)
	must(t, err)
	must(t, s.StartedIn(job.JobID, "provisional-session", tree, job.Branch))
	_, err = gitworkspace.Output(t.Context(), repo, "worktree", "remove", "--", tree)
	must(t, err)
	must(t, s.FailStart(job.JobID, errors.New("unable to save execution history")))
	reopened, err := Open(base)
	must(t, err)
	operation := reopened.Snapshot().Operations[0]
	rolledBack := operation.Jobs[1]
	if operation.Stage != contracts.LegionFailed || rolledBack.SessionID != "" || rolledBack.WorktreePath != "" || rolledBack.Branch != "" {
		t.Fatalf("kept an unaccepted session or tree: %+v", rolledBack)
	}
	must(t, reopened.Edit(contracts.EditLegion{Action: contracts.LegionRetry, OperationID: plan.OperationID}))
	for range 3 {
		retry := claim(t, reopened, contracts.LegionImplementing)
		if retry.MemberID == job.MemberID {
			if !retry.Worktree || retry.WorktreePath != "" || retry.Branch == job.Branch {
				t.Fatalf("retry should request a fresh checkout: %+v", retry)
			}
			return
		}
	}
	t.Fatal("retry skipped the rolled back candidate")
}

func TestRaceRequiresSeparateGitWorktrees(t *testing.T) {
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	must(t, os.Mkdir(repo, 0700))
	_, err := gitworkspace.Output(t.Context(), repo, "init", "-b", "main")
	must(t, err)
	s, err := Open(base)
	must(t, err)
	must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionCreateSquad, Template: contracts.LegionAssault, ProjectID: "project"}))
	squad := s.Snapshot().Squads[0]
	must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionDeploy, SquadID: squad.ID, Task: "解决同一问题"}))
	plan := claim(t, s, contracts.LegionPlanning)
	must(t, s.Started(plan.JobID, "plan"))
	must(t, s.Finish(plan.JobID, `{"plan":"比较三个独立实现"}`, nil))
	must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionConfirm, OperationID: plan.OperationID}))
	var candidates []Dispatch
	for i := range 3 {
		d := claim(t, s, contracts.LegionImplementing)
		if !d.Worktree || d.WorktreePath != "" || d.Branch == "" || !strings.Contains(d.Prompt, "解决同一问题") {
			t.Fatalf("missing isolated checkout request: %+v", d)
		}
		session := fmt.Sprintf("candidate-%d", i)
		if s.Started(d.JobID, session) == nil ||
			s.StartedIn(d.JobID, session, repo, "main") == nil {
			t.Fatal("race ran in primary checkout")
		}
		if i > 0 {
			first := candidates[0]
			if s.StartedIn(d.JobID, session, first.WorktreePath, first.Branch) == nil {
				t.Fatal("shared candidate worktree")
			}
		}
		d.WorktreePath = filepath.Join(base, session)
		d.Branch = "feat/" + d.Branch
		_, err := gitworkspace.Output(t.Context(), repo, "worktree", "add", "--orphan", "-b", d.Branch, "--", d.WorktreePath)
		must(t, err)
		if s.StartedIn(d.JobID, session, d.WorktreePath, "not-the-branch") == nil {
			t.Fatal("unverified branch")
		}
		must(t, s.StartedIn(d.JobID, session, d.WorktreePath, d.Branch))
		candidates = append(candidates, d)
		must(t, os.WriteFile(filepath.Join(d.WorktreePath, "answer.txt"), []byte(d.MemberID), 0600))
	}
	if _, err := os.Stat(filepath.Join(repo, "answer.txt")); !os.IsNotExist(err) {
		t.Fatalf("primary checkout modified: %v", err)
	}
	for i, d := range candidates {
		data, err := os.ReadFile(filepath.Join(d.WorktreePath, "answer.txt"))
		must(t, err)
		if string(data) != d.MemberID {
			t.Fatal("candidate overwritten")
		}
		if i == 1 {
			err = fmt.Errorf("candidate interrupted")
		}
		must(t, s.Finish(d.JobID, "各自的实现 "+d.MemberID, err))
	}
	idle(t, s)
	must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionRetry, OperationID: plan.OperationID}))
	again := claim(t, s, contracts.LegionImplementing)
	second := candidates[1]
	if again.JobID == second.JobID || again.Branch != second.Branch || !gitworkspace.SamePath(again.WorktreePath, second.WorktreePath) ||
		!strings.Contains(again.Prompt, "candidate interrupted") {
		t.Fatalf("retry lost candidate: %+v", again)
	}
	idle(t, s)
	must(t, s.StartedIn(again.JobID, "retry", second.WorktreePath, second.Branch))
	must(t, s.Finish(again.JobID, "完成修正", nil))
	review := claim(t, s, contracts.LegionReviewing)
	for _, d := range candidates {
		if !strings.Contains(review.Prompt, d.Branch) || !strings.Contains(review.Prompt, d.MemberID) {
			t.Fatalf("missing candidate %s in review", d.MemberID)
		}
	}
	must(t, s.Started(review.JobID, "review"))
	must(t, s.Finish(review.JobID, `{"approved":true,"review":"通过","winnerId":"unknown"}`, nil))
	if s.Snapshot().Operations[0].Stage != contracts.LegionFailed {
		t.Fatal("accepted an unknown winner")
	}
	must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionRetry, OperationID: plan.OperationID}))
	review = claim(t, s, contracts.LegionReviewing)
	must(t, s.Started(review.JobID, "review-2"))
	must(t, s.Finish(review.JobID, fmt.Sprintf(`{"approved":true,"review":"第二份结果符合验收标准","winnerId":%q}`, second.MemberID), nil))
	final := claim(t, s, contracts.LegionFinalizing)
	if !strings.Contains(final.Prompt, second.Branch) || final.Worktree {
		t.Fatalf("summary does not identify winner: %+v", final)
	}
	must(t, s.Started(final.JobID, "summary"))
	must(t, s.Finish(final.JobID, "选择第二份结果", nil))
	must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionAccept, OperationID: plan.OperationID}))
	restored, err := Open(base)
	must(t, err)
	snapshot := restored.Snapshot()
	if snapshot.Operations[0].WinnerID != second.MemberID ||
		memberByID(snapshot.Squads[0].Members, second.MemberID).Stats.Wins != 1 ||
		memberByID(snapshot.Squads[0].Members, candidates[0].MemberID).Stats.Wins != 0 {
		t.Fatalf("bad race standings: %+v", snapshot.Squads)
	}
}
