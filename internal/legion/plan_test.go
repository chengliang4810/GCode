package legion

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func TestPlanAndReviewValidation(t *testing.T) {
	op := contracts.LegionOperation{
		Template: contracts.LegionStandard,
		Members: []contracts.LegionMember{
			{ID: "cmd", Role: contracts.LegionCommander},
			{ID: "a", Role: contracts.LegionEngineer},
			{ID: "b", Role: contracts.LegionEngineer},
			{ID: "scoped", Role: contracts.LegionEngineer, Area: "api/handler"},
		},
	}
	for _, path := range []string{"", "../", "src/../api", "src//api", "/api", `\\server\path`,
		`D:\code`, ".git", "api/.GIT/HEAD", "a./b", "api /b", "src/*", "src\nfile", "token:stream"} {
		if _, err := cleanArea(path); err == nil {
			t.Errorf("accepted invalid path %q", path)
		}
	}
	if path, err := cleanArea(`.\src\foo\`); err != nil || path != "src/foo" {
		t.Fatalf("normalize relative path %q: %v", path, err)
	}
	assignment := func(id, path string) string {
		return fmt.Sprintf(`{"memberId":%q,"task":"work","paths":[%q]}`, id, path)
	}
	plan := func(assignments ...string) string {
		return fmt.Sprintf(`{"plan":"plan","assignments":[%s]}`, strings.Join(assignments, ","))
	}
	for _, input := range []string{
		"prose", "{}", plan(), plan(assignment("cmd", "a")), plan(assignment("bad", "a")),
		plan(assignment("a", "x"), assignment("a", "y")),
		plan(assignment("a", "."), assignment("b", "foo")),
		plan(assignment("a", "a/B"), assignment("b", `A\B\c`)),
		plan(assignment("a", "a/b/c"), assignment("b", "a/b")),
		plan(assignment("a", "db"), assignment("b", "DB")),
		plan(assignment("scoped", "api/handlers")),
		plan(`{"memberId":"a","task":"test","paths":[]}`),
		plan(`{"memberId":"a","task":" ","paths":["a"]}`),
		plan(assignment("a", "a")) + "{}",
	} {
		if _, err := parsePlan(&op, input); err == nil {
			t.Errorf("accepted unsafe plan: %s", input)
		}
	}
	raw := plan(assignment("scoped", "api/handler/service.go"), assignment("b", "api/handlers"))
	parsed, err := parsePlan(&op, "```json\n"+raw+"\n```")
	must(t, err)
	if len(parsed.Assignments) != 2 {
		t.Fatalf("bad plan %+v", parsed)
	}
	for _, input := range []string{
		"approved", `{"review":"yes"}`, `{"approved":"true","review":"yes"}`,
		`{"approved":true,"review":""}`, `{"approved":false,"review":"no","winnerId":"a"}`,
		`{"approved":true,"review":"yes","winnerId":"a"}`, `{"approved":true,"review":"x","unexpected":1}`,
	} {
		if _, err := parseReview(&op, input); err == nil {
			t.Errorf("accepted invalid review: %s", input)
		}
	}
}

func TestLightOperationPlanRevisionAndDispatchFailures(t *testing.T) {
	s, err := Open(t.TempDir())
	must(t, err)
	must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionCreateSquad, ProjectID: "project", Template: contracts.LegionLight}))
	squad := s.Snapshot().Squads[0]
	if len(squad.Members) != 3 {
		t.Fatalf("bad light template: %+v", squad.Members)
	}
	squad.Members[1].Agent = "code-specialist"
	squad.Members[1].Area = "lib"
	squad.Members[1].ModelID = contracts.SubagentInheritModel
	must(t, s.Edit(contracts.EditLegion{
		Action: contracts.LegionUpdateSquad, SquadID: squad.ID, Name: "库开发", Members: squad.Members,
	}))
	must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionDeploy, SquadID: squad.ID, Task: "改造库"}))
	d := claim(t, s, contracts.LegionPlanning)
	if s.Finish(d.JobID, "no session", nil) == nil {
		t.Fatal("unbound session completed")
	}
	must(t, s.Finish(d.JobID, "", errors.New("no configured provider")))
	id := d.OperationID
	retry := contracts.EditLegion{Action: contracts.LegionRetry, OperationID: id}
	must(t, s.Edit(retry))
	d = claim(t, s, contracts.LegionPlanning)
	must(t, s.Started(d.JobID, "a"))
	must(t, s.Finish(d.JobID, "plain text", nil))
	idle(t, s)
	if op := s.Snapshot().Operations[0]; op.Stage != contracts.LegionFailed || len(op.Assignments) != 0 {
		t.Fatalf("started with malformed plan: %+v", op)
	}
	must(t, s.Edit(retry))
	d = claim(t, s, contracts.LegionPlanning)
	plan := fmt.Sprintf(`{"plan":"按模块改动","assignments":[{"memberId":%q,"task":"修改 Go 文件","paths":["lib"]}]}`, squad.Members[1].ID)
	must(t, s.Started(d.JobID, "b"))
	must(t, s.Finish(d.JobID, plan, nil))
	feedback := contracts.EditLegion{Action: contracts.LegionRework, OperationID: id, Feedback: "只修改一个目标文件"}
	must(t, s.Edit(feedback))
	d = claim(t, s, contracts.LegionPlanning)
	if !strings.Contains(d.Prompt, feedback.Feedback) || !strings.Contains(d.Prompt, "按模块改动") {
		t.Fatal(d.Prompt)
	}
	must(t, s.Started(d.JobID, "c"))
	must(t, s.Finish(d.JobID, strings.ReplaceAll(plan, `"lib"`, `"lib/a.go"`), nil))
	must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionConfirm, OperationID: id}))
	eng := claim(t, s, contracts.LegionImplementing)
	if len(eng.Paths) != 1 || eng.Paths[0] != "lib/a.go" || eng.Agent != "code-specialist" || eng.ModelID != "" {
		t.Fatalf("stale assignment: %+v", eng)
	}
	must(t, s.Started(eng.JobID, "d"))
	must(t, s.Finish(eng.JobID, " ", nil))
	if op := s.Snapshot().Operations[0]; op.Stage != contracts.LegionFailed || op.Error == "" {
		t.Fatalf("accepted empty response: %+v", op)
	}
}

func TestCommandAndProjectBoundaries(t *testing.T) {
	s, err := Open(t.TempDir())
	must(t, err)
	for _, cmd := range []contracts.EditLegion{
		{}, {Action: contracts.LegionCreateSquad}, {Action: contracts.LegionCreateSquad, ProjectID: "p", Template: "bad"},
		{Action: contracts.LegionDeleteSquad}, {Action: contracts.LegionDeploy, SquadID: "x", Task: " "},
		{Action: contracts.LegionUpdateSquad, SquadID: "x", Name: "team"}, {Action: contracts.LegionRetry},
		{Action: contracts.LegionRework, OperationID: "op"},
	} {
		if cmd.Validate() == nil || s.Edit(cmd) == nil {
			t.Errorf("accepted invalid command %+v", cmd)
		}
	}
	for _, mutate := range []func([]contracts.LegionMember){
		func(m []contracts.LegionMember) { m[0].Role = contracts.LegionReviewer },
		func(m []contracts.LegionMember) { m[0].ID, m[1].ID = "a", "a" },
		func(m []contracts.LegionMember) { m[1].Agent = "Plan" },
		func(m []contracts.LegionMember) { m[1].Area = "../" },
		func(m []contracts.LegionMember) { m[1].ModelID = "unqualified" },
		func(m []contracts.LegionMember) { m[1].Reasoning = "unknown" },
		func(m []contracts.LegionMember) { m[1].Name = "" },
		func(m []contracts.LegionMember) { m[2].Role = "invented" },
	} {
		members := contracts.DefaultLegionMembers(contracts.LegionLight)
		mutate(members)
		if s.Edit(contracts.EditLegion{Action: contracts.LegionCreateSquad, ProjectID: "p", Members: members}) == nil {
			t.Errorf("accepted invalid roster: %+v", members)
		}
	}
	for _, p := range []string{"same", "same", "other"} {
		must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionCreateSquad, ProjectID: p}))
	}
	squads := s.Snapshot().Squads
	if len(squads) != 3 {
		t.Fatalf("bad squad count %d", len(squads))
	}
	deploy := contracts.EditLegion{Action: contracts.LegionDeploy, SquadID: squads[0].ID, Task: "work"}
	must(t, s.Edit(deploy))
	deploy.SquadID = squads[1].ID
	if s.Edit(deploy) == nil {
		t.Fatal("another squad started writing the same project")
	}
	deploy.SquadID = squads[2].ID
	must(t, s.Edit(deploy))
	snapshot := s.Snapshot()
	if s.Edit(contracts.EditLegion{Action: contracts.LegionStop, OperationID: snapshot.Operations[0].ID, ProjectID: "other"}) == nil ||
		!reflect.DeepEqual(snapshot, s.Snapshot()) {
		t.Fatal("cross-project mutation")
	}
	a, b := claim(t, s, contracts.LegionScouting), claim(t, s, contracts.LegionScouting)
	if a.ProjectID == b.ProjectID {
		t.Fatal("independent projects not dispatched")
	}
}

func TestInvalidFailedJobStageIsRejectedWithoutChangingArchive(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	must(t, err)
	must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionCreateSquad, ProjectID: "p", Template: contracts.LegionLight}))
	must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionDeploy, SquadID: s.Snapshot().Squads[0].ID, Task: "Review work"}))
	job := claim(t, s, contracts.LegionPlanning)
	must(t, s.Finish(job.JobID, "", errors.New("interrupted")))
	s, err = Open(root)
	must(t, err)
	state := s.Snapshot()
	state.Operations[0].Jobs[0].Stage = "broken"
	must(t, s.save(state))
	before, err := os.ReadFile(s.path)
	must(t, err)
	if _, err = Open(root); err == nil || !strings.Contains(err.Error(), "job stage") {
		t.Fatalf("damaged archive: %v", err)
	}
	after, err := os.ReadFile(s.path)
	must(t, err)
	if string(before) != string(after) {
		t.Fatal("rewrote damaged archive")
	}
}
