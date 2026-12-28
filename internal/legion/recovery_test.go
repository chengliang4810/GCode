package legion

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func TestInterruptedParallelWorkRetriesOnlyIncompleteJobs(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	must(t, err)
	members := contracts.DefaultLegionMembers(contracts.LegionStandard)
	members = append(members,
		contracts.LegionMember{Name: "B", Role: contracts.LegionScout},
		contracts.LegionMember{Name: "C", Role: contracts.LegionScout},
		contracts.LegionMember{Name: "D", Role: contracts.LegionScout},
	)
	must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionCreateSquad, ProjectID: "p", Members: members}))
	id := s.Snapshot().Squads[0].ID
	must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionDeploy, SquadID: id, Task: "调查"}))
	a := claim(t, s, contracts.LegionScouting)
	b := claim(t, s, contracts.LegionScouting)
	c := claim(t, s, contracts.LegionScouting)
	must(t, s.Started(a.JobID, "a"))
	must(t, s.Started(b.JobID, "b"))
	must(t, s.Finish(a.JobID, "保留第一份调查", nil))

	s, err = Open(root)
	must(t, err)
	idle(t, s)
	op := s.Snapshot().Operations[0]
	if op.Stage != contracts.LegionFailed || op.Jobs[0].Status != contracts.LegionJobDone || op.Error == "" {
		t.Fatalf("recovered %+v", op)
	}
	for _, job := range op.Jobs[1:] {
		if job.Status != contracts.LegionJobFailed || job.Error == "" || job.FinishedAt.IsZero() {
			t.Fatalf("incomplete job not marked interrupted: %+v", job)
		}
	}
	if s.Started(c.JobID, "late") == nil {
		t.Fatal("reused old claim")
	}
	retry := contracts.EditLegion{Action: contracts.LegionRetry, OperationID: op.ID}
	must(t, s.Edit(retry))
	first := claim(t, s, contracts.LegionScouting)
	second := claim(t, s, contracts.LegionScouting)
	third := claim(t, s, contracts.LegionScouting)
	idle(t, s)
	for _, d := range []Dispatch{first, second, third} {
		if d.MemberID == a.MemberID || d.JobID == b.JobID || d.JobID == c.JobID {
			t.Fatalf("replayed successful or stale job: %+v", d)
		}
	}
	must(t, s.Started(first.JobID, "first"))
	must(t, s.Finish(second.JobID, "", errors.New("invalid model")))
	if s.Edit(retry) == nil {
		t.Fatal("retried while other members were still busy")
	}
	must(t, s.Started(third.JobID, "third"))
	must(t, s.Finish(third.JobID, "第三份调查", nil))
	must(t, s.Finish(first.JobID, "另一份调查", nil))
	idle(t, s)
	must(t, s.Edit(retry))
	d := claim(t, s, contracts.LegionScouting)
	if d.MemberID != second.MemberID {
		t.Fatalf("wrong retry: %+v", d)
	}
	must(t, s.Started(d.JobID, "last"))
	must(t, s.Finish(d.JobID, "恢复后的调查", nil))
	planner := claim(t, s, contracts.LegionPlanning)
	for _, output := range []string{"保留第一份调查", "第三份调查", "另一份调查", "恢复后的调查"} {
		if !strings.Contains(planner.Prompt, output) {
			t.Fatalf("missing output %q in %s", output, planner.Prompt)
		}
	}
}

func TestStoppingWaitsForBoundSessions(t *testing.T) {
	for _, restart := range []bool{false, true} {
		t.Run(fmt.Sprintf("restart=%t", restart), func(t *testing.T) {
			root := t.TempDir()
			s, err := Open(root)
			must(t, err)
			members := append(contracts.DefaultLegionMembers(contracts.LegionStandard),
				contracts.LegionMember{Name: "B", Role: contracts.LegionScout})
			must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionCreateSquad, ProjectID: "p", Members: members}))
			deploy := contracts.EditLegion{Action: contracts.LegionDeploy, SquadID: s.Snapshot().Squads[0].ID, Task: "调查"}
			must(t, s.Edit(deploy))
			a, b := claim(t, s, contracts.LegionScouting), claim(t, s, contracts.LegionScouting)
			must(t, s.Started(a.JobID, "A"))
			must(t, s.Started(b.JobID, "B"))
			must(t, s.Edit(contracts.EditLegion{Action: contracts.LegionStop, OperationID: a.OperationID}))
			if !slices.Equal(s.Stopping(), []string{"A", "B"}) || s.Edit(deploy) == nil {
				t.Fatal("lost stop barrier")
			}
			must(t, s.Finish(b.JobID, "too late", nil))
			if !slices.Equal(s.Stopping(), []string{"A"}) || s.Snapshot().Operations[0].Stage != contracts.LegionStopping {
				t.Fatal("stopped too early")
			}
			if restart {
				s, err = Open(root)
				must(t, err)
			}
			must(t, s.Finish(a.JobID, "", errors.New("cancelled")))
			idle(t, s)
			state := s.Snapshot()
			if state.Operations[0].Stage != contracts.LegionStopped || state.Squads[0].Stats.Stopped != 1 ||
				len(s.Stopping()) != 0 || state.Squads[0].Stats.Wins != 0 {
				t.Fatalf("bad cancellation: %+v", state)
			}
			must(t, s.Edit(deploy))
		})
	}
}

func TestStorageErrorsDoNotReplaceState(t *testing.T) {
	if _, err := Open(""); err == nil {
		t.Fatal("accepted empty root")
	}
	root := t.TempDir()
	s, err := Open(root)
	must(t, err)
	must(t, os.MkdirAll(s.path, 0700))
	before := s.Snapshot()
	cmd := contracts.EditLegion{Action: contracts.LegionCreateSquad, ProjectID: "p"}
	if s.Edit(cmd) == nil || !reflect.DeepEqual(s.Snapshot(), before) {
		t.Fatal("published failed write")
	}
	must(t, os.Remove(s.path))
	must(t, s.Edit(cmd))
	for _, data := range []string{"{", "null", `{"version":2}`, `{"version":1,"operations":[{}]}`} {
		must(t, os.WriteFile(s.path, []byte(data), 0600))
		if _, err := Open(root); err == nil {
			t.Fatalf("opened corrupt state %s", data)
		}
		got, err := os.ReadFile(filepath.Join(root, "legion", "legion.json"))
		must(t, err)
		if string(got) != data {
			t.Fatal("overwrote unreadable file")
		}
	}
}
