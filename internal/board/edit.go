package board

import (
	"errors"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
)

func (s *Service) Edit(cmd contracts.EditBoard) error {
	if err := cmd.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	id := cmd.BoardID
	if cmd.Action == contracts.SaveBoard {
		id = cmd.Board.ID
		if _, err := parsePause(cmd.Board.Pause); err != nil {
			return err
		}
		if id == "" {
			b := contracts.Board{
				ID: contracts.NewID("board"), ProjectID: strings.TrimSpace(cmd.Board.ProjectID),
				Cards: []contracts.BoardCard{}, CreatedAt: now,
			}
			setOptions(&b, *cmd.Board, now)
			return s.save(append(slices.Clone(s.boards), b))
		}
	}
	index := slices.IndexFunc(s.boards, func(b contracts.Board) bool { return b.ID == id })
	if index < 0 {
		return errors.New("board not found")
	}
	b := s.boards[index].Clone()
	switch cmd.Action {
	case contracts.SaveBoard:
		if b.ProjectID != cmd.Board.ProjectID {
			return errors.New("cannot change the project of a board")
		}
		setOptions(&b, *cmd.Board, now)
	case contracts.SetBoardAutoRun:
		b.AutoRun, b.UpdatedAt = *cmd.AutoRun, now
	case contracts.DeleteBoard:
		if running(b) > 0 {
			return errors.New("cannot delete a board with running cards")
		}
		return s.save(slices.Delete(slices.Clone(s.boards), index, index+1))
	default:
		if err := editCard(&b, cmd, now); err != nil {
			return err
		}
	}
	return s.saveBoard(index, b)
}

func setOptions(b *contracts.Board, input contracts.Board, now time.Time) {
	b.Name = strings.TrimSpace(input.Name)
	b.Agent = strings.TrimSpace(input.Agent)
	b.ModelID = strings.TrimSpace(input.ModelID)
	b.AutoRun, b.Parallel = input.AutoRun, max(1, input.Parallel)
	b.Pause = strings.TrimSpace(input.Pause)
	b.UpdatedAt = now
}

func editCard(b *contracts.Board, cmd contracts.EditBoard, now time.Time) error {
	id := cmd.CardID
	if cmd.Action == contracts.SaveBoardCard {
		id = cmd.Card.ID
		if id == "" {
			c := contracts.BoardCard{ID: contracts.NewID("card"), Column: contracts.BoardTodo, CreatedAt: now}
			setTask(&c, *cmd.Card)
			record(b, &c, now, "创建")
			insertCard(b, c, nil)
			return nil
		}
	}
	i := slices.IndexFunc(b.Cards, func(c contracts.BoardCard) bool { return c.ID == id })
	if i < 0 {
		return errors.New("board card not found")
	}
	c := b.Cards[i]
	if c.Column == contracts.BoardDoing && !(cmd.Action == contracts.MoveBoardCard && cmd.Column == c.Column) {
		return errors.New("stop the running session before changing its card")
	}
	switch cmd.Action {
	case contracts.SaveBoardCard:
		setTask(&c, *cmd.Card)
		record(b, &c, now, "编辑")
		b.Cards[i] = c
		return nil
	case contracts.DeleteBoardCard:
		b.Cards = slices.Delete(b.Cards, i, i+1)
		b.UpdatedAt = now
		return nil
	case contracts.StartBoardCard:
		cmd.Column = contracts.BoardDoing
	case contracts.AcceptBoardCard, contracts.RejectBoardCard:
		if c.Column != contracts.BoardReview {
			return errors.New("only cards awaiting review can be accepted or rejected")
		}
		cmd.Column = contracts.BoardDone
		if cmd.Action == contracts.RejectBoardCard {
			cmd.Column = contracts.BoardTodo
		}
	}
	if c.Column == cmd.Column {
		if cmd.Index == nil {
			return nil
		}
		record(b, &c, now, "排序")
	} else if err := moveCard(b, &c, cmd.Column, cmd.Feedback, now); err != nil {
		return err
	}
	b.Cards = slices.Delete(b.Cards, i, i+1)
	insertCard(b, c, cmd.Index)
	return nil
}

func setTask(c *contracts.BoardCard, input contracts.BoardCard) {
	c.Title = strings.TrimSpace(input.Title)
	c.Body = strings.TrimSpace(input.Body)
	c.Agent = strings.TrimSpace(input.Agent)
	c.ModelID = strings.TrimSpace(input.ModelID)
	c.ReasoningLevel = strings.TrimSpace(input.ReasoningLevel)
}

func moveCard(b *contracts.Board, c *contracts.BoardCard, to contracts.BoardColumn, feedback string, now time.Time) error {
	note := ""
	switch to {
	case contracts.BoardDoing:
		if c.Column == contracts.BoardDone {
			return errors.New("reopen the completed card first")
		}
		if running(*b) >= b.Parallel {
			return errors.New("board parallel limit reached")
		}
		queueCard(b, c, now)
		return nil
	case contracts.BoardDone:
		if c.Column != contracts.BoardReview {
			return errors.New("only cards awaiting review can be accepted")
		}
		note = "验收通过"
	case contracts.BoardReview:
		if c.Column != contracts.BoardDone {
			return errors.New("only completed cards can be reopened for review")
		}
		note = "重新验收"
	case contracts.BoardTodo:
		c.Feedback, c.Error = strings.TrimSpace(feedback), ""
		note = "重新打开"
		if c.Column == contracts.BoardReview {
			note = strings.TrimSpace("打回 " + c.Feedback)
		}
	}
	c.Column = to
	record(b, c, now, note)
	return nil
}

func queueCard(b *contracts.Board, c *contracts.BoardCard, now time.Time) {
	c.Column = contracts.BoardDoing
	c.SessionID, c.DispatchID, c.Result, c.Error = "", "", "", ""
	c.NeedsYou = false
	c.StartedAt, c.FinishedAt = now, time.Time{}
	record(b, c, now, "启动")
}

func running(b contracts.Board) int {
	n := 0
	for _, c := range b.Cards {
		if c.Column == contracts.BoardDoing {
			n++
		}
	}
	return n
}

func columnRank(column contracts.BoardColumn) int {
	switch column {
	case contracts.BoardTodo:
		return 0
	case contracts.BoardDoing:
		return 1
	case contracts.BoardReview:
		return 2
	case contracts.BoardDone:
		return 3
	}
	return -1
}

// Cards are grouped by column. Their slice order is also the scheduling order.
func insertCard(b *contracts.Board, c contracts.BoardCard, index *int) {
	pos, seen := 0, 0
	for _, other := range b.Cards {
		if columnRank(other.Column) > columnRank(c.Column) {
			break
		}
		if other.Column == c.Column {
			if index != nil && seen == *index {
				break
			}
			seen++
		}
		pos++
	}
	b.Cards = slices.Insert(b.Cards, pos, c)
}
