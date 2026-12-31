package hostkit

import (
	"encoding/json"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
)

func TestWorkFlags(t *testing.T) {
	var s contracts.Snapshot
	s.Boards = []contracts.Board{{}, {Cards: []contracts.BoardCard{{Column: contracts.BoardDone}, {Column: contracts.BoardReview}}}}
	check := func(scope hostauth.Scope, pending, manage bool) {
		t.Helper()
		for _, work := range []bool{false, true} {
			var frame map[string]json.RawMessage
			data, _ := project(s, "", scope, false, work)
			if err := json.Unmarshal([]byte(data), &frame); err != nil {
				t.Fatal(err)
			}
			for key, want := range map[string]bool{"WorkPending": pending, "CanManageMemory": manage} {
				var got bool
				if err := json.Unmarshal(frame[key], &got); err != nil || got != want {
					t.Fatalf("work=%t scope=%s %s=%s want %t", work, scope, key, frame[key], want)
				}
			}
			for _, key := range []string{"Boards", "Legion", "Memory"} {
				if _, ok := frame[key]; ok != work {
					t.Fatalf("work=%t %s present=%t", work, key, ok)
				}
			}
		}
	}
	check(hostauth.Admin, true, true)
	s.Boards[1].Cards[1].Column = contracts.BoardDoing
	check(hostauth.Control, false, false)
	s.Memory.Restricted = true
	check(hostauth.Admin, false, false)
	for stage, pending := range map[contracts.LegionStage]bool{
		contracts.LegionAwaitingPlan: true, contracts.LegionChangesRequested: true,
		contracts.LegionAwaitingAcceptance: true, contracts.LegionFailed: true,
		contracts.LegionReviewing: false, contracts.LegionAccepted: false, contracts.LegionStopped: false,
	} {
		s.Legion.Operations = []contracts.LegionOperation{{Stage: contracts.LegionPlanning}, {Stage: stage}}
		check(hostauth.Read, pending, false)
	}
}
