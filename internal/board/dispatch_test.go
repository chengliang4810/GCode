package board

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"gcode/internal/contracts"
)

func checkSync(t *testing.T, s *Service, id string, status contracts.SessionStatus, result, failure string, want bool) {
	t.Helper()
	if changed, err := s.Sync(id, status, result, failure); err != nil || changed != want {
		t.Fatalf("Sync(%s, %s) = %t, %v, want changed %t", id, status, changed, err, want)
	}
}

func TestManualDispatchReviewReworkAndAccept(t *testing.T) {
	root := t.TempDir()
	s := mustOpen(t, root)
	mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoard, Board: &contracts.Board{
		Name: "版本", ProjectID: "project", ModelID: "board-model", Pause: "22:00-06:00",
	}})
	id := s.Snapshot()[0].ID
	mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoardCard, BoardID: id, Card: &contracts.BoardCard{
		Title: "登录", Body: "检查超时", ModelID: "override", ReasoningLevel: "high",
	}})
	card := s.Snapshot()[0].Cards[0]
	cmd := contracts.EditBoard{Action: contracts.StartBoardCard, BoardID: id, CardID: card.ID}
	mustEdit(t, s, cmd)
	night := time.Date(2026, 12, 1, 23, 0, 0, 0, time.Local)
	job := take(t, s, night, 1)[0]
	if job.DispatchID == "" || job.ProjectID != "project" || job.BoardID != id || job.CardID != card.ID ||
		job.ModelID != "override" || job.ReasoningLevel != "high" || job.Title != card.Title ||
		!strings.Contains(job.Prompt, card.Body) || !strings.Contains(job.Prompt, card.ID) {
		t.Fatalf("dispatch = %+v", job)
	}
	take(t, s, night, 0)
	for _, invalid := range []contracts.EditBoard{
		cmd, {Action: contracts.DeleteBoard, BoardID: id},
		{Action: contracts.DeleteBoardCard, BoardID: id, CardID: card.ID},
		{Action: contracts.SaveBoardCard, BoardID: id, Card: &card},
		{Action: contracts.MoveBoardCard, BoardID: id, CardID: card.ID, Column: contracts.BoardTodo},
	} {
		if s.Edit(invalid) == nil {
			t.Fatalf("active card changed by %+v", invalid)
		}
	}
	if err := s.Bind(job.DispatchID, "session-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.Bind(job.DispatchID, "session-1"); err != nil {
		t.Fatalf("repeated bind failed: %v", err)
	}
	if s.Bind(job.DispatchID, "session-2") == nil {
		t.Fatal("rebound active attempt")
	}
	checkSync(t, s, "unrelated", contracts.Idle, "wrong", "", false)
	checkSync(t, s, "session-1", contracts.Working, "", "", false)
	checkSync(t, s, "session-1", contracts.AwaitingInput, "", "", true)
	checkSync(t, s, "session-1", contracts.AwaitingInput, "", "", false)
	if waiting := s.Snapshot()[0].Cards[0]; !waiting.NeedsYou || waiting.Column != contracts.BoardDoing {
		t.Fatalf("waiting card = %+v", waiting)
	}
	checkSync(t, s, "session-1", contracts.Working, "", "", true)
	checkSync(t, s, "session-1", contracts.Idle, "已修复", "", true)
	checkSync(t, s, "session-1", contracts.Idle, "重复", "", false)
	got := s.Snapshot()[0].Cards[0]
	if got.Column != contracts.BoardReview || got.Result != "已修复" || got.NeedsYou || got.FinishedAt.IsZero() ||
		got.SessionID != "session-1" || got.DispatchID != "" {
		t.Fatalf("review = %+v", got)
	}
	if s.Fail(job.DispatchID, "过期错误") == nil {
		t.Fatal("late launch failure replaced review result")
	}
	cmd.Action, cmd.Feedback = contracts.RejectBoardCard, "补充测试"
	mustEdit(t, s, cmd)
	checkSync(t, s, "session-1", contracts.Working, "", "", false)
	s = mustOpen(t, root)
	if rejected := s.Snapshot()[0].Cards[0]; rejected.Column != contracts.BoardTodo || rejected.Feedback != cmd.Feedback {
		t.Fatalf("rejected = %+v", rejected)
	}
	take(t, s, night, 0)
	cmd.Action, cmd.Column, cmd.Feedback = contracts.MoveBoardCard, contracts.BoardDoing, ""
	mustEdit(t, s, cmd)
	second := take(t, s, night, 1)[0]
	if !strings.Contains(second.Prompt, "补充测试") || job.DispatchID == second.DispatchID {
		t.Fatalf("second dispatch = %+v", second)
	}
	if s.Bind(second.DispatchID, "session-1") == nil {
		t.Fatal("reused previous session")
	}
	if err := s.Bind(second.DispatchID, "session-2"); err != nil {
		t.Fatal(err)
	}
	checkSync(t, s, "session-1", contracts.Idle, "过期回复", "", false)
	checkSync(t, s, "session-2", contracts.Errored, "部分完成", "超时", true)
	if failed := s.Snapshot()[0].Cards[0]; failed.Column != contracts.BoardReview || failed.Error != "超时" || failed.Result != "部分完成" {
		t.Fatalf("failed session = %+v", failed)
	}
	checkSync(t, s, "session-2", contracts.Working, "", "", true)
	take(t, s, night, 0)
	checkSync(t, s, "session-2", contracts.Idle, strings.Repeat("验", 1800), "", true)
	cmd.Action, cmd.Column = contracts.AcceptBoardCard, ""
	mustEdit(t, s, cmd)
	checkSync(t, s, "session-2", contracts.Working, "", "", false)
	got = mustOpen(t, root).Snapshot()[0].Cards[0]
	if got.Column != contracts.BoardDone || got.Error != "" || !utf8.ValidString(got.Result) ||
		utf8.RuneCountInString(got.Result) != 1500 || !strings.HasSuffix(got.Result, "…") {
		t.Fatalf("accepted result = %+v", got)
	}
}

func TestOrderedAutomaticDispatchLimitsAndFailures(t *testing.T) {
	s := mustOpen(t, t.TempDir())
	mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoard, Board: &contracts.Board{
		Name: "board", ProjectID: "p", Parallel: 2, Pause: "12:00-13:00,22:00-07:00", ModelID: "default",
	}})
	b := s.Snapshot()[0]
	for _, title := range []string{"A", "B", "C", "D"} {
		mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoardCard, BoardID: b.ID, Card: &contracts.BoardCard{Title: title}})
	}
	start := time.Date(2026, 12, 1, 7, 0, 0, 0, time.FixedZone("host", 8*3600))
	take(t, s, start, 0)
	cards := s.Snapshot()[0].Cards
	index := 0
	mustEdit(t, s, contracts.EditBoard{Action: contracts.MoveBoardCard, BoardID: b.ID, CardID: cards[2].ID,
		Column: contracts.BoardTodo, Index: &index})
	b.AutoRun = true
	mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoard, Board: &b})
	take(t, s, start.Add(-time.Minute), 0)
	jobs := take(t, s, start, 2)
	if jobs[0].Title != "C" || jobs[1].Title != "A" || jobs[0].DispatchID == jobs[1].DispatchID ||
		jobs[0].ModelID != "default" {
		t.Fatalf("ordered jobs = %+v", jobs)
	}
	take(t, s, start, 0)
	if s.Edit(contracts.EditBoard{Action: contracts.StartBoardCard, BoardID: b.ID, CardID: cards[1].ID}) == nil {
		t.Fatal("manual start exceeded parallel limit")
	}
	if err := s.Bind(jobs[0].DispatchID, "s1"); err != nil {
		t.Fatal(err)
	}
	if s.Bind(jobs[1].DispatchID, "s1") == nil {
		t.Fatal("two cards shared a session")
	}
	checkSync(t, s, "s1", contracts.AwaitingInput, "", "", true)
	take(t, s, start, 0)
	if err := s.Fail(jobs[1].DispatchID, "启动失败"); err != nil {
		t.Fatal(err)
	}
	take(t, s, start.Add(5*time.Hour), 0)
	if next := take(t, s, start.Add(6*time.Hour), 1)[0]; next.Title != "B" {
		t.Fatalf("expected B, got %+v", next)
	}
	checkSync(t, s, "s1", contracts.Idle, "ok", "", true)
	if last := take(t, s, start, 1)[0]; last.Title != "D" {
		t.Fatalf("expected D, got %+v", last)
	}
	b.Parallel = 1
	mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoard, Board: &b})
	take(t, s, start, 0)
	if running(s.Snapshot()[0]) != 2 {
		t.Fatal("lowering parallel limit interrupted existing cards")
	}
}

func TestManualReorderingAcrossColumnsAndDisablingAutoRun(t *testing.T) {
	root := t.TempDir()
	s := mustOpen(t, root)
	mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoard, Board: &contracts.Board{
		Name: "b", ProjectID: "p", AutoRun: true,
	}})
	b := s.Snapshot()[0]
	for _, title := range []string{"A", "B", "C"} {
		mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoardCard, BoardID: b.ID, Card: &contracts.BoardCard{Title: title}})
	}
	job := take(t, s, time.Now(), 1)[0]
	if err := s.Bind(job.DispatchID, "session"); err != nil {
		t.Fatal(err)
	}
	b.AutoRun = false
	mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoard, Board: &b})
	checkSync(t, s, "session", contracts.Idle, "done", "", true)
	take(t, s, time.Now(), 0)
	move := contracts.EditBoard{Action: contracts.MoveBoardCard, BoardID: b.ID, CardID: job.CardID, Column: contracts.BoardDone}
	mustEdit(t, s, move)
	if err := s.Edit(contracts.EditBoard{Action: contracts.StartBoardCard, BoardID: b.ID, CardID: job.CardID}); err == nil {
		t.Fatal("started an accepted card without reopening")
	}
	move.Column = contracts.BoardReview
	mustEdit(t, s, move)
	index := 1
	move.Action, move.Column, move.Index = contracts.RejectBoardCard, contracts.BoardTodo, &index
	mustEdit(t, s, move)
	if cards := s.Snapshot()[0].Cards; cards[0].Title != "B" || cards[1].Title != "A" || cards[2].Title != "C" {
		t.Fatalf("cross-column index was ignored: %+v", cards)
	}
	move.Action, index = contracts.MoveBoardCard, 2
	mustEdit(t, s, move)
	move.Index = nil
	mustEdit(t, s, move)
	restored := mustOpen(t, root).Snapshot()[0]
	if restored.AutoRun || restored.Cards[0].Title != "B" || restored.Cards[1].Title != "C" || restored.Cards[2].Title != "A" {
		t.Fatalf("persisted settings or order wrong: %+v", restored)
	}
}

func TestConcurrentClaimsAreUniqueAndPerBoard(t *testing.T) {
	s := mustOpen(t, t.TempDir())
	for i := range 2 {
		mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoard, Board: &contracts.Board{
			ProjectID: "p", Name: fmt.Sprint(i), Parallel: 3, AutoRun: true,
		}})
		id := s.Snapshot()[i].ID
		for j := range 5 {
			mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoardCard, BoardID: id,
				Card: &contracts.BoardCard{Title: fmt.Sprintf("task-%d-%d", i, j)}})
		}
	}
	var wg sync.WaitGroup
	claims := make(chan []Dispatch, 16)
	for range 16 {
		wg.Go(func() {
			jobs, err := s.TakeReady(time.Now())
			if err != nil {
				t.Error(err)
			}
			claims <- jobs
			view := s.Snapshot()
			view[0].Cards[0].History[0].Note = "changed in client"
		})
	}
	wg.Wait()
	close(claims)
	seen := make(map[string]bool)
	for jobs := range claims {
		for _, job := range jobs {
			if seen[job.CardID] {
				t.Fatalf("duplicate claim %+v", job)
			}
			seen[job.CardID] = true
			wg.Go(func() {
				if err := s.Bind(job.DispatchID, "session-"+job.CardID); err != nil {
					t.Error(err)
				}
			})
		}
	}
	wg.Wait()
	if len(seen) != 6 {
		t.Fatalf("got %d unique claims", len(seen))
	}
	for _, b := range s.Snapshot() {
		if running(b) != 3 || b.Cards[0].History[0].Note != "创建" {
			t.Fatalf("parallel count or clone failed: %+v", b)
		}
	}
}

func TestRestartRecoversReservedBoundAndQueuedWithoutReplay(t *testing.T) {
	root := t.TempDir()
	s := mustOpen(t, root)
	mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoard, Board: &contracts.Board{
		ProjectID: "p", Name: "restore", Parallel: 3, AutoRun: true,
	}})
	id := s.Snapshot()[0].ID
	for _, title := range []string{"bound", "reserved"} {
		mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoardCard, BoardID: id,
			Card: &contracts.BoardCard{Title: title}})
	}
	jobs := take(t, s, time.Now(), 2)
	if err := s.Bind(jobs[0].DispatchID, "bound-session"); err != nil {
		t.Fatal(err)
	}
	checkSync(t, s, "bound-session", contracts.AwaitingInput, "", "", true)
	mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoardCard, BoardID: id, Card: &contracts.BoardCard{Title: "queued"}})
	queued := s.Snapshot()[0].Cards[0].ID
	mustEdit(t, s, contracts.EditBoard{Action: contracts.StartBoardCard, BoardID: id, CardID: queued})
	s = mustOpen(t, root)
	take(t, s, time.Now(), 0)
	if s.Bind(jobs[1].DispatchID, "late") == nil || s.Fail(jobs[0].DispatchID, "late") == nil {
		t.Fatal("accepted stale dispatch after restart")
	}
	restored := s.Snapshot()[0]
	for _, c := range restored.Cards {
		if c.Error == "" || c.DispatchID != "" || c.FinishedAt.IsZero() || c.NeedsYou {
			t.Fatalf("interrupted card = %+v", c)
		}
		if c.Title == "bound" {
			if c.SessionID != "bound-session" || c.Column != contracts.BoardReview {
				t.Fatalf("lost session link = %+v", c)
			}
		} else if c.Column != contracts.BoardTodo || c.SessionID != "" {
			t.Fatalf("unbound card = %+v", c)
		}
	}
	s = mustOpen(t, root)
	take(t, s, time.Now(), 0)
	for i, c := range s.Snapshot()[0].Cards {
		if len(c.History) != len(restored.Cards[i].History) {
			t.Fatalf("repeated restart added duplicate history: %+v", c)
		}
	}
	checkSync(t, s, "bound-session", contracts.Working, "", "", true)
	checkSync(t, s, "bound-session", contracts.Idle, "继续后完成", "", true)
	mustEdit(t, s, contracts.EditBoard{Action: contracts.StartBoardCard, BoardID: id, CardID: queued})
	job := take(t, s, time.Now(), 1)[0]
	if job.CardID != queued || job.DispatchID == jobs[1].DispatchID {
		t.Fatalf("wrong retry: %+v", job)
	}
	if err := s.Bind(job.DispatchID, "new-session"); err != nil {
		t.Fatal(err)
	}
	if err := s.Fail(job.DispatchID, "发送失败"); err != nil {
		t.Fatal(err)
	}
	for _, c := range s.Snapshot()[0].Cards {
		if c.ID == job.CardID && (c.SessionID != "" || c.Error != "发送失败" || c.History[len(c.History)-2].SessionID != "new-session") {
			t.Fatalf("rolled back session still attached or missing history: %+v", c)
		}
	}
	checkSync(t, s, "new-session", contracts.Idle, "", "", false)
	take(t, mustOpen(t, root), time.Now(), 0)
}

func TestPauseWindowsUseLocalMinutesAndRejectInvalidSettings(t *testing.T) {
	pause := "22：15 至 7，12:00-13:30 18-19"
	for _, tt := range []struct {
		hour, minute int
		want         bool
	}{
		{22, 14, false}, {22, 15, true}, {0, 0, true}, {6, 59, true}, {7, 0, false},
		{12, 0, true}, {13, 29, true}, {13, 30, false}, {18, 0, true}, {19, 0, false},
	} {
		now := time.Date(2026, 12, 1, tt.hour, tt.minute, 59, 0, time.FixedZone("host", 8*3600))
		if got := PausedAt(pause, now); got != tt.want {
			t.Errorf("PausedAt(%q, %v) = %t", pause, now, got)
		}
	}
	s := mustOpen(t, t.TempDir())
	for _, invalid := range []string{
		"22-22", "24:01-7", "25-6", "12:70-18:00", "12:05", "11-12,broken", ",", strings.Repeat("1-2,", 25),
	} {
		err := s.Edit(contracts.EditBoard{Action: contracts.SaveBoard,
			Board: &contracts.Board{ProjectID: "p", Name: "b", Pause: invalid}})
		if err == nil || !PausedAt(invalid, time.Now()) || len(s.Snapshot()) != 0 {
			t.Fatalf("accepted invalid pause %q", invalid)
		}
	}
}
