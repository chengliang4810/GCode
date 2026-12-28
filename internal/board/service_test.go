package board

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func mustOpen(t *testing.T, root string) *Service {
	t.Helper()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func mustEdit(t *testing.T, s *Service, cmd contracts.EditBoard) {
	t.Helper()
	if err := s.Edit(cmd); err != nil {
		t.Fatalf("%s: %v", cmd.Action, err)
	}
}

func take(t *testing.T, s *Service, now time.Time, want int) []Dispatch {
	t.Helper()
	jobs, err := s.TakeReady(now)
	if err != nil || len(jobs) != want {
		t.Fatalf("TakeReady(%v) = %+v, %v, want %d jobs", now, jobs, err, want)
	}
	return jobs
}

func TestBoardAndCardEditsAreProjectScopedAndDurable(t *testing.T) {
	root := t.TempDir()
	s := mustOpen(t, root)
	if len(s.Snapshot()) != 0 {
		t.Fatal("new profile has boards")
	}
	for _, project := range []string{"one", "one", "two"} {
		mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoard, Board: &contracts.Board{
			ProjectID: project, Name: "  迭代  ", Cards: []contracts.BoardCard{{Title: "客户端伪造"}},
		}})
	}
	boards := s.Snapshot()
	if len(boards) != 3 || boards[0].Name != "迭代" || boards[0].ID == boards[1].ID ||
		boards[0].AutoRun || boards[0].Parallel != 1 || len(boards[0].Cards) != 0 {
		t.Fatalf("new boards = %+v", boards)
	}
	b := boards[0]
	mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoardCard, BoardID: b.ID, Card: &contracts.BoardCard{
		Title: "  第一张  ", Body: " 描述 ", Column: contracts.BoardDone, SessionID: "injected",
		DispatchID: "injected", Error: "injected", Result: "injected", NeedsYou: true,
	}})
	c := s.Snapshot()[0].Cards[0]
	if c.Column != contracts.BoardTodo || c.Title != "第一张" || c.Body != "描述" || c.ID == "" ||
		c.SessionID != "" || c.DispatchID != "" || c.Result != "" || c.Error != "" || c.NeedsYou {
		t.Fatalf("new card = %+v", c)
	}
	b.Name = "新版"
	mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoard, Board: &b})
	b.ProjectID = "two"
	for _, cmd := range []contracts.EditBoard{
		{Action: contracts.SaveBoard, Board: &b},
		{Action: contracts.SaveBoardCard, BoardID: boards[1].ID, Card: &c},
		{Action: contracts.DeleteBoardCard, BoardID: boards[2].ID, CardID: c.ID},
		{Action: contracts.DeleteBoard, BoardID: "unknown"},
		{Action: contracts.AcceptBoardCard, BoardID: b.ID, CardID: c.ID},
		{Action: contracts.RejectBoardCard, BoardID: b.ID, CardID: c.ID},
		{Action: contracts.MoveBoardCard, BoardID: b.ID, CardID: c.ID, Column: contracts.BoardDone},
		{Action: contracts.MoveBoardCard, BoardID: b.ID, CardID: c.ID, Column: contracts.BoardReview},
	} {
		if err := s.Edit(cmd); err == nil {
			t.Fatalf("accepted invalid edit %+v", cmd)
		}
	}
	c.Title, c.ModelID, c.ReasoningLevel = "修订", "custom", "high"
	c.History[0].Note = "tampered"
	c.Column, c.SessionID = contracts.BoardDoing, "tampered"
	mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoardCard, BoardID: b.ID, Card: &c})
	take(t, s, time.Now(), 0)
	s = mustOpen(t, root)
	reloaded := s.Snapshot()[0]
	if reloaded.Name != "新版" || reloaded.ProjectID != "one" || len(reloaded.Cards) != 1 {
		t.Fatalf("reloaded board = %+v", reloaded)
	}
	got := reloaded.Cards[0]
	if got.Title != "修订" || got.ID != c.ID || got.Column != contracts.BoardTodo || got.SessionID != "" ||
		got.ModelID != "custom" || got.ReasoningLevel != "high" || len(got.History) != 2 || got.History[0].Note != "创建" {
		t.Fatalf("reloaded card = %+v", got)
	}
	mustEdit(t, s, contracts.EditBoard{Action: contracts.DeleteBoardCard, BoardID: b.ID, CardID: c.ID})
	mustEdit(t, s, contracts.EditBoard{Action: contracts.DeleteBoard, BoardID: boards[1].ID})
	boards = mustOpen(t, root).Snapshot()
	if len(boards) != 2 || len(boards[0].Cards) != 0 || boards[1].ProjectID != "two" {
		t.Fatalf("remaining boards = %+v", boards)
	}
}

func TestEditContractAndSnapshotAreIndependent(t *testing.T) {
	index := 2
	cmd := contracts.EditBoard{
		Action: contracts.MoveBoardCard, BoardID: "b", CardID: "c", Column: contracts.BoardTodo, Index: &index,
	}
	data, err := json.Marshal(cmd)
	if err != nil || !strings.Contains(string(data), `"action":"moveCard"`) {
		t.Fatalf("wire format = %s, %v", data, err)
	}
	var decoded contracts.EditBoard
	if err := json.Unmarshal(data, &decoded); err != nil || !reflect.DeepEqual(cmd, decoded) {
		t.Fatalf("wire round trip = %+v, %v", decoded, err)
	}
	frozen := cmd.Freeze().(contracts.EditBoard)
	index = -1
	if frozen.Validate() != nil || *frozen.Index != 2 || cmd.Validate() == nil {
		t.Fatal("index alias or invalid index accepted")
	}
	card := contracts.BoardCard{Title: "card", History: []contracts.BoardCardEvent{{Note: "old"}}}
	b := contracts.Board{ProjectID: "p", Name: "name", Cards: []contracts.BoardCard{card}}
	save := contracts.EditBoard{Action: contracts.SaveBoard, Board: &b}.Clone()
	add := contracts.EditBoard{Action: contracts.SaveBoardCard, BoardID: "b", Card: &card}.Clone()
	b.Cards[0].Title, b.Name, card.History[0].Note, card.Title = "new", "new", "new", "new"
	if save.Board.Name != "name" || save.Board.Cards[0].Title != "card" || save.Board.Cards[0].History[0].Note != "old" ||
		add.Card.Title != "card" || add.Card.History[0].Note != "old" {
		t.Fatal("board or card clone aliases nested data")
	}
	for _, invalid := range []contracts.EditBoard{
		{}, {Action: contracts.SaveBoard}, {Action: contracts.SaveBoard, Board: &contracts.Board{Name: "b"}},
		{Action: contracts.SaveBoard, BoardID: "other", Board: &b},
		{Action: contracts.SaveBoardCard, BoardID: "b", CardID: "other", Card: &card},
		{Action: contracts.SaveBoard, Board: &contracts.Board{ProjectID: "p", Name: "b", Parallel: 21}},
		{Action: contracts.SaveBoardCard, BoardID: "b", Card: &contracts.BoardCard{Title: "  "}},
		{Action: contracts.DeleteBoardCard, BoardID: "b"},
		{Action: contracts.StartBoardCard, CardID: "c"},
		{Action: contracts.MoveBoardCard, BoardID: "b", CardID: "c", Column: "other"},
		{Action: contracts.DeleteBoard, BoardID: "b", Board: &b},
		{Action: "unknown", BoardID: "b"},
	} {
		if invalid.Validate() == nil {
			t.Fatalf("invalid command accepted: %+v", invalid)
		}
	}
}

func TestBadStorageDoesNotPublishOrOverwrite(t *testing.T) {
	if _, err := Open(""); err == nil {
		t.Fatal("empty root accepted")
	}
	root := t.TempDir()
	path := filepath.Join(root, "boards.json")
	for _, raw := range []string{
		"null", "{", "[{}]",
		`[{"id":"a","name":"n","projectId":"p","parallel":1,"pause":"26-8"}]`,
		`[{"id":"a","name":"n","projectId":"p","parallel":1,"cards":[{"id":"c","title":"t","column":"other"}]}]`,
		`[{"id":"a","name":"n","projectId":"p","parallel":1},{"id":"a","name":"n","projectId":"p","parallel":1}]`,
	} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(root); err == nil {
			t.Fatalf("corrupt storage accepted: %s", raw)
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != raw {
			t.Fatalf("corrupt storage overwritten: %s, %v", got, err)
		}
	}
	root = t.TempDir()
	s := mustOpen(t, root)
	mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoard, Board: &contracts.Board{
		Name: "b", ProjectID: "p", AutoRun: true,
	}})
	id := s.Snapshot()[0].ID
	cmd := contracts.EditBoard{Action: contracts.SaveBoardCard, BoardID: id, Card: &contracts.BoardCard{Title: "c"}}
	mustEdit(t, s, cmd)
	before := s.Snapshot()
	path = filepath.Join(root, "boards.json")
	if err := os.Rename(path, path+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.Edit(cmd); err == nil {
		t.Fatal("edit published without durable storage")
	}
	if jobs, err := s.TakeReady(time.Now()); err == nil || len(jobs) > 0 {
		t.Fatalf("dispatched despite failed write: %+v, %v", jobs, err)
	}
	if !reflect.DeepEqual(before, s.Snapshot()) {
		t.Fatal("write failure changed in-memory cards")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".saved", path); err != nil {
		t.Fatal(err)
	}
	take(t, s, time.Now(), 1)
}

func TestAutoRunOnlyUpdatesSwitch(t *testing.T) {
	root := t.TempDir()
	s := mustOpen(t, root)
	mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoard, Board: &contracts.Board{Name: "old", ProjectID: "p", Parallel: 5}})
	b := s.Snapshot()[0]
	on := true
	switchOn := contracts.EditBoard{Action: contracts.SetBoardAutoRun, BoardID: b.ID, AutoRun: &on}.Clone()
	on = false
	b.Name, b.Parallel = "new", 17
	mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoard, Board: &b})
	mustEdit(t, s, contracts.EditBoard{Action: contracts.SaveBoardCard, BoardID: b.ID, Card: &contracts.BoardCard{Title: "task"}})
	mustEdit(t, s, switchOn)
	after := mustOpen(t, root).Snapshot()[0]
	if !after.AutoRun || after.Name != "new" || after.Parallel != 17 || len(after.Cards) != 1 {
		t.Fatalf("overwrote unrelated fields: %+v", after)
	}
}
