package legion

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"gcode/internal/contracts"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func claim(t *testing.T, s *Service, stage contracts.LegionStage) Dispatch {
	t.Helper()
	d, ok, err := s.Claim()
	must(t, err)
	if !ok || d.Stage != stage || d.ReadOnly != (stage != contracts.LegionImplementing) || d.Prompt == "" {
		t.Fatalf("expected %s, got %+v; state %+v", stage, d, s.Snapshot())
	}
	return d
}

func idle(t *testing.T, s *Service) {
	t.Helper()
	d, ok, err := s.Claim()
	must(t, err)
	if ok {
		t.Fatalf("unexpected dispatch %+v", d)
	}
}

func TestStandardOperationLifecycle(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	must(t, err)
	members := contracts.DefaultLegionMembers(contracts.LegionStandard)
	members[2].Area, members[2].ModelID, members[2].Reasoning = "internal", "lab/code/v2", "extra high"
	members[2].Instructions = "保留原有接口"
	members[2].Stats.Wins = 900
	cmd := contracts.EditLegion{
		Action: contracts.LegionCreateSquad, ProjectID: "storage", Members: members,
		Name: "存储小队", Orders: "保留数据目录", Objectives: "通过存储测试",
	}
	data, err := json.Marshal(cmd)
	must(t, err)
	var decoded contracts.EditLegion
	must(t, json.Unmarshal(data, &decoded))
	if !strings.Contains(string(data), `"action":"create_squad"`) || !reflect.DeepEqual(decoded, cmd) {
		t.Fatalf("command changed in transit: %s", data)
	}
	frozen := cmd.Freeze().(contracts.EditLegion)
	cmd.Members[0].Name = "changed"
	must(t, s.Edit(frozen))
	frozen.Members[0].Name = "changed"
	squad := s.Snapshot().Squads[0]
	if squad.Members[0].Name == "changed" || squad.Members[2].Stats.Wins != 0 {
		t.Fatalf("caller owns persisted squad: %+v", squad)
	}
	deployCmd := contracts.EditLegion{Action: contracts.LegionDeploy, SquadID: squad.ID, Task: "增加存储校验"}
	must(t, s.Edit(deployCmd))
	opID := s.Snapshot().Operations[0].ID
	if s.Edit(deployCmd) == nil || s.Edit(contracts.EditLegion{Action: contracts.LegionDeleteSquad, SquadID: squad.ID}) == nil {
		t.Fatal("changed active squad")
	}
	scout := claim(t, s, contracts.LegionScouting)
	if scout.Agent != "Explore" || scout.ProjectID != squad.ProjectID || scout.Worktree {
		t.Fatalf("bad scout: %+v", scout)
	}
	must(t, s.Started(scout.JobID, "scout"))
	must(t, s.Finish(scout.JobID, "找到 storage.go", nil))
	planner := claim(t, s, contracts.LegionPlanning)
	if !strings.Contains(planner.Prompt, "找到 storage.go") || planner.Agent != "Plan" {
		t.Fatalf("planning context: %s", planner.Prompt)
	}
	must(t, s.Started(planner.JobID, "plan"))
	alpha, bravo := squad.Members[2].ID, squad.Members[3].ID
	plan := fmt.Sprintf(`{"plan":"分别修改核心与文档","assignments":[
        {"memberId":%q,"task":"更新存储","paths":["internal/storage"]},
        {"memberId":%q,"task":"同步说明","paths":["docs/storage.md"]}]}`, alpha, bravo)
	must(t, s.Finish(planner.JobID, plan, nil))
	idle(t, s)
	snapshot := s.Snapshot()
	snapshot.Squads[0].Members[0].Name = "changed"
	snapshot.Operations[0].Members[0].Name = "changed"
	snapshot.Operations[0].Assignments[0].Paths[0] = "outside"
	snapshot.Operations[0].Jobs[0].Output = "changed"
	// The approval barrier survives a host restart.
	s, err = Open(root)
	must(t, err)
	op := s.Snapshot().Operations[0]
	if op.Stage != contracts.LegionAwaitingPlan || op.Members[0].Name == "changed" ||
		op.Assignments[0].Paths[0] != "internal/storage" || op.Jobs[0].Output != "找到 storage.go" {
		t.Fatalf("bad recovered plan: %+v", op)
	}
	accept := contracts.EditLegion{Action: contracts.LegionAccept, OperationID: opID}
	if s.Edit(accept) == nil {
		t.Fatal("accepted before implementation")
	}
	must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionConfirm, OperationID: opID}))
	a, b := claim(t, s, contracts.LegionImplementing), claim(t, s, contracts.LegionImplementing)
	if a.MemberID != alpha || b.MemberID != bravo || a.JobID == b.JobID || a.Worktree ||
		a.Agent != "general-purpose" || a.ModelID != "lab/code/v2" || a.Reasoning != "xhigh" ||
		!slices.Equal(a.Paths, []string{"internal/storage"}) || !slices.Equal(b.Paths, []string{"docs/storage.md"}) {
		t.Fatalf("dispatches: %+v, %+v", a, b)
	}
	for _, needle := range []string{"保留原有接口", "保留数据目录", "通过存储测试", "更新存储", "分别修改核心与文档"} {
		if !strings.Contains(a.Prompt, needle) {
			t.Errorf("missing %q in %s", needle, a.Prompt)
		}
	}
	a.Paths[0] = "changed"
	snapshot = s.Snapshot()
	snapshot.Operations[0].Jobs[2].Paths[0] = "changed"
	if s.Snapshot().Operations[0].Jobs[2].Paths[0] != "internal/storage" {
		t.Fatal("job path alias")
	}
	must(t, s.Started(a.JobID, "alpha"))
	if s.Started(b.JobID, "alpha") == nil {
		t.Fatal("two jobs bound to same session")
	}
	must(t, s.Started(b.JobID, "bravo"))
	must(t, s.Finish(b.JobID, "文档已更新", nil))
	idle(t, s)
	must(t, s.Finish(a.JobID, "功能已实现", nil))
	must(t, s.Finish(a.JobID, "duplicate", errors.New("late failure")))
	review := claim(t, s, contracts.LegionReviewing)
	if !strings.Contains(review.Prompt, "文档已更新") || !strings.Contains(review.Prompt, "功能已实现") {
		t.Fatalf("incomplete review context: %s", review.Prompt)
	}
	must(t, s.Started(review.JobID, "review"))
	must(t, s.Finish(review.JobID, `{"approved":false,"review":"缺少空文件测试"}`, nil))
	if s.Snapshot().Operations[0].Stage != contracts.LegionChangesRequested || s.Edit(accept) == nil {
		t.Fatal("negative review bypassed")
	}
	idle(t, s)
	rework := contracts.EditLegion{Action: contracts.LegionRework, OperationID: opID, MemberID: "nobody", Feedback: "补充两组测试"}
	if s.Edit(rework) == nil {
		t.Fatal("accepted invalid target")
	}
	rework.MemberID = alpha
	must(t, s.Edit(rework))
	fix := claim(t, s, contracts.LegionImplementing)
	idle(t, s)
	if fix.MemberID != alpha || !strings.Contains(fix.Prompt, "缺少空文件测试") || !strings.Contains(fix.Prompt, "补充两组测试") {
		t.Fatalf("rework context: %+v", fix)
	}
	must(t, s.Started(fix.JobID, "fix"))
	must(t, s.Finish(fix.JobID, "补测通过", nil))
	review = claim(t, s, contracts.LegionReviewing)
	if !strings.Contains(review.Prompt, "补测通过") || !strings.Contains(review.Prompt, "文档已更新") || strings.Contains(review.Prompt, "功能已实现") {
		t.Fatalf("stale review: %s", review.Prompt)
	}
	must(t, s.Started(review.JobID, "recheck"))
	must(t, s.Finish(review.JobID, `{"approved":true,"review":"证据完整"}`, nil))
	final := claim(t, s, contracts.LegionFinalizing)
	if !strings.Contains(final.Prompt, "证据完整") || s.Edit(accept) == nil {
		t.Fatal("finalization barrier missing")
	}
	must(t, s.Started(final.JobID, "summary"))
	must(t, s.Finish(final.JobID, "已补测并更新文档", nil))
	idle(t, s)
	must(t, s.Edit(accept))
	if s.Edit(accept) == nil {
		t.Fatal("duplicate signoff")
	}
	squad = s.Snapshot().Squads[0]
	if squad.Stats.Operations != 1 || squad.Stats.Wins != 1 || squad.Stats.Reworks != 1 ||
		squad.Members[2].Stats.Reworks != 1 || squad.Members[3].Stats.Reworks != 0 || squad.Members[0].Stats.Wins != 1 {
		t.Fatalf("incorrect stats: %+v", squad)
	}
	must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionDeleteSquad, SquadID: squad.ID}))
	restored, err := Open(root)
	must(t, err)
	if !reflect.DeepEqual(restored.Snapshot(), s.Snapshot()) {
		t.Fatal("persisted snapshot changed")
	}
	op = restored.Snapshot().Operations[0]
	if op.Active() || op.Stage != contracts.LegionAccepted || op.Round != 2 || op.Summary != "已补测并更新文档" ||
		len(op.Jobs) != 8 || op.FinishedAt.IsZero() || op.Members[2].Stats.Reworks != 1 {
		t.Fatalf("bad history: %+v", op)
	}
}

func TestConcurrentClaimAndStop(t *testing.T) {
	s, err := Open(t.TempDir())
	must(t, err)
	must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionCreateSquad, ProjectID: "p", Template: contracts.LegionLight}))
	squad := s.Snapshot().Squads[0]
	must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionDeploy, SquadID: squad.ID, Task: "任务"}))
	claimed := make(chan Dispatch, 24)
	var wg sync.WaitGroup
	for range cap(claimed) {
		wg.Go(func() {
			d, ok, err := s.Claim()
			if err != nil {
				t.Error(err)
			}
			if ok {
				claimed <- d
			}
			_ = s.Snapshot()
		})
	}
	wg.Wait()
	if len(claimed) != 1 {
		t.Fatalf("%d concurrent claims", len(claimed))
	}
	d := <-claimed
	must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionStop, OperationID: d.OperationID}))
	if s.Started(d.JobID, "stale") == nil {
		t.Fatal("started after stop")
	}
	must(t, s.Finish(d.JobID, "", errors.New("late report")))
	if s.Snapshot().Squads[0].Stats.Stopped != 1 {
		t.Fatal("stop not recorded")
	}
}
