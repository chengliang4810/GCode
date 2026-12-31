package remote

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/projection"
)

func TestAlertPendingLifecycle(t *testing.T) {
	now := time.Now()
	s := contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "session", Status: contracts.AwaitingInput, PendingQuestionID: "q1", UpdatedAt: now}},
		Boards:   []contracts.Board{{ID: "board", Cards: []contracts.BoardCard{{ID: "card", Column: contracts.BoardReview, FinishedAt: now}}}},
		Legion:   contracts.LegionState{Operations: []contracts.LegionOperation{{ID: "op", Stage: contracts.LegionAwaitingPlan, UpdatedAt: now}}},
	}
	var stream alertProjection
	read := func(e contracts.Event) []Alert {
		t.Helper()
		var v AlertView
		if err := json.Unmarshal(stream.update(e), &v); err != nil || v.Alerts == nil {
			t.Fatalf("提醒集合未发布: %v", err)
		}
		return v.Alerts
	}
	initial := contracts.Event{Snapshot: &s}
	first := read(initial)
	if len(first) != 3 || first[0].SessionID != "session" || first[1].BoardID != "board" || first[1].CardID != "card" || first[2].OperationID != "op" || first[2].Kind != "approval" {
		t.Fatalf("跳转目标错误: %+v", first)
	}
	for _, a := range first {
		if !a.Pending || a.ID == "" {
			t.Fatal("缺少待处理标记或标识")
		}
	}
	if stream.update(initial) != nil {
		t.Fatal("重复发送相同状态")
	}
	update := func() []Alert {
		return read(contracts.Event{Update: projection.SelectSections(s, []contracts.Domain{contracts.DomainSessions, contracts.DomainBoards, contracts.DomainLegion}, nil)})
	}
	s.Sessions[0].PendingQuestionID = "q2"
	s.Boards[0].Cards[0].Column = contracts.BoardDone
	s.Legion.Operations[0].Stage = contracts.LegionAwaitingAcceptance
	second := update()
	if len(second) != 2 || second[0].ID == first[0].ID || second[1].Kind != "acceptance" || second[1].ID == first[2].ID {
		t.Fatal("新问题、验收未替换旧待办")
	}
	s.Sessions[0].Status = contracts.Working
	s.Legion.Operations[0].Stage = contracts.LegionAccepted
	if len(update()) != 0 {
		t.Fatal("处理完毕未清空")
	}
}

func TestAlertsBoundedReplay(t *testing.T) {
	s := contracts.Snapshot{Sessions: []contracts.Session{{ID: "s"}}}
	for i := range 100 {
		at := time.Unix(int64(i), 0)
		s.Runs = append(s.Runs, contracts.Run{ID: strconv.Itoa(i), SessionID: "s", FinishedAt: &at, Status: contracts.RunStatusCompleted})
	}
	s.Runs[99].Status = contracts.RunStatusFailed
	s.Runs[98].Status = contracts.RunStatusInterrupted
	s.Runs[99], s.Runs[0] = s.Runs[0], s.Runs[99]
	got := Alerts(s)
	if len(got) != 64 || got[0].Kind != "failed" || got[1].Kind != "interrupted" || got[63].At != 36000 {
		t.Fatal("未按结束时间保留最近的终态")
	}
}
