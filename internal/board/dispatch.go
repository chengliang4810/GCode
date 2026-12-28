package board

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
)

// Dispatch describes one reserved attempt. The host creates a fresh session for it.
type Dispatch struct {
	DispatchID     string
	BoardID        string
	CardID         string
	ProjectID      string
	Title          string
	Prompt         string
	Agent          string
	ModelID        string
	ReasoningLevel string
}

// TakeReady persists reservations before releasing the lock. An empty poll does no I/O.
func (s *Service) TakeReady(now time.Time) ([]Dispatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var next []contracts.Board
	var jobs []Dispatch
	for i, current := range s.boards {
		auto := current.AutoRun && !PausedAt(current.Pause, now)
		free := current.Parallel - running(current)
		var changed bool
		b := current
		for j, c := range current.Cards {
			if c.Column != contracts.BoardDoing || c.DispatchID != "" || c.SessionID != "" {
				continue
			}
			if !changed {
				b, changed = current.Clone(), true
			}
			jobs = append(jobs, reserve(&b, &b.Cards[j], now))
		}
		for auto && free > 0 {
			j := slices.IndexFunc(b.Cards, func(c contracts.BoardCard) bool {
				return c.Column == contracts.BoardTodo && c.Error == ""
			})
			if j < 0 {
				break
			}
			if !changed {
				b, changed = current.Clone(), true
			}
			c := b.Cards[j]
			queueCard(&b, &c, now)
			jobs = append(jobs, reserve(&b, &c, now))
			b.Cards = slices.Delete(b.Cards, j, j+1)
			insertCard(&b, c, nil)
			free--
		}
		if changed {
			if next == nil {
				next = slices.Clone(s.boards)
			}
			next[i] = b
		}
	}
	if next != nil {
		if err := s.save(next); err != nil {
			return nil, err
		}
	}
	return jobs, nil
}

func reserve(b *contracts.Board, c *contracts.BoardCard, now time.Time) Dispatch {
	c.DispatchID = contracts.NewID("dispatch")
	c.StartedAt, c.UpdatedAt, b.UpdatedAt = now, now, now
	c.AssignedAgent = c.Agent
	if c.AssignedAgent == "" {
		c.AssignedAgent = b.Agent
	}
	modelID := c.ModelID
	if modelID == "" {
		modelID = b.ModelID
	}
	task := c.Title
	if c.Body != "" {
		task += "\n\n" + c.Body
	}
	if c.Feedback != "" {
		task += "\n\n验收反馈\n" + c.Feedback
	}
	task += fmt.Sprintf("\n\n---\n看板 %q（%s），任务卡 %s。只处理这张卡，完成后汇报结果、验证情况和遗留问题，等待用户验收。", b.Name, b.ID, c.ID)
	return Dispatch{
		DispatchID: c.DispatchID, BoardID: b.ID, CardID: c.ID, ProjectID: b.ProjectID,
		Title: c.Title, Prompt: task, Agent: c.AssignedAgent, ModelID: modelID, ReasoningLevel: c.ReasoningLevel,
	}
}

func (s *Service) dispatchCard(id string) (int, int, error) {
	if id != "" {
		for i, b := range s.boards {
			for j, c := range b.Cards {
				if c.Column == contracts.BoardDoing && c.DispatchID == id {
					return i, j, nil
				}
			}
		}
	}
	return 0, 0, errors.New("board dispatch is no longer active")
}

// Bind rejects late callbacks and sharing a conversation across different attempts.
func (s *Service) Bind(dispatchID, sessionID string) error {
	if strings.TrimSpace(sessionID) == "" {
		return errors.New("board session ID is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i, j, err := s.dispatchCard(dispatchID)
	if err != nil {
		return err
	}
	if id := s.boards[i].Cards[j].SessionID; id != "" {
		if id == sessionID {
			return nil
		}
		return errors.New("board dispatch already has a session")
	}
	for _, b := range s.boards {
		for _, c := range b.Cards {
			if c.SessionID == sessionID || slices.ContainsFunc(c.History, func(e contracts.BoardCardEvent) bool {
				return e.SessionID == sessionID
			}) {
				return errors.New("session already used by a board card")
			}
		}
	}
	b := s.boards[i].Clone()
	c := &b.Cards[j]
	c.SessionID = sessionID
	record(&b, c, time.Now(), "关联会话")
	return s.saveBoard(i, b)
}

// Fail records a launch failure. It must be retried explicitly.
func (s *Service) Fail(dispatchID, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return errors.New("board launch failure reason is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i, j, err := s.dispatchCard(dispatchID)
	if err != nil {
		return err
	}
	b := s.boards[i].Clone()
	// A failed host transaction rolls back the new session. Keep its ID only in history.
	b.Cards[j].SessionID = ""
	finish(&b, j, contracts.BoardTodo, "", reason, time.Now())
	return s.saveBoard(i, b)
}

// Sync follows a bound conversation. Unknown sessions and repeated states are no-ops.
func (s *Service) Sync(sessionID string, status contracts.SessionStatus, result, failure string) (bool, error) {
	if sessionID == "" {
		return false, errors.New("board session ID is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, current := range s.boards {
		for j, c := range current.Cards {
			if c.SessionID != sessionID || c.Column != contracts.BoardDoing && c.Column != contracts.BoardReview {
				continue
			}
			now := time.Now()
			var b contracts.Board
			switch status {
			case contracts.Working, contracts.AwaitingInput:
				needsYou := status == contracts.AwaitingInput
				if c.Column == contracts.BoardDoing && c.NeedsYou == needsYou {
					return false, nil
				}
				b = current.Clone()
				card := &b.Cards[j]
				if card.Column == contracts.BoardReview {
					card.Column, card.StartedAt, card.FinishedAt = contracts.BoardDoing, now, time.Time{}
					card.Result, card.Error = "", ""
				}
				card.NeedsYou = needsYou
				note := "继续执行"
				if needsYou {
					note = "等待输入"
				}
				record(&b, card, now, note)
				if c.Column != card.Column {
					moveToEnd(&b, j)
				}
			case contracts.Idle, contracts.Errored:
				if c.Column != contracts.BoardDoing {
					return false, nil
				}
				if status == contracts.Errored && strings.TrimSpace(failure) == "" {
					failure = "会话执行失败"
				}
				b = current.Clone()
				finish(&b, j, contracts.BoardReview, result, failure, now)
			default:
				return false, errors.New("unknown board session status")
			}
			err := s.saveBoard(i, b)
			return err == nil, err
		}
	}
	return false, nil
}

func moveToEnd(b *contracts.Board, j int) {
	c := b.Cards[j]
	b.Cards = slices.Delete(b.Cards, j, j+1)
	insertCard(b, c, nil)
}

func finish(b *contracts.Board, j int, to contracts.BoardColumn, result, failure string, now time.Time) {
	c := &b.Cards[j]
	c.Column, c.DispatchID, c.NeedsYou, c.FinishedAt = to, "", false, now
	c.Result, c.Error = clip(strings.TrimSpace(result), 1500), clip(strings.TrimSpace(failure), 1500)
	note := c.Result
	if c.Error != "" {
		note = c.Error
	}
	record(b, c, now, note)
	moveToEnd(b, j)
}

func recoverInterrupted(boards []contracts.Board, now time.Time) bool {
	changed := false
	for i := range boards {
		b := &boards[i]
		for {
			j := slices.IndexFunc(b.Cards, func(c contracts.BoardCard) bool { return c.Column == contracts.BoardDoing })
			if j < 0 {
				break
			}
			if b.Cards[j].SessionID == "" {
				finish(b, j, contracts.BoardTodo, "", "宿主在派发时中断，请检查后手动启动", now)
			} else {
				finish(b, j, contracts.BoardReview, "", "宿主在执行时中断，请检查关联会话后继续", now)
			}
			changed = true
		}
	}
	return changed
}
