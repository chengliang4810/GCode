// Package board owns project boards and hands reserved cards to the host.
package board

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

type Service struct {
	mu     sync.RWMutex
	path   string
	boards []contracts.Board
}

// Open is called once per host, under the host's exclusive profile ownership.
func Open(root string) (*Service, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("board storage root is required")
	}
	s := &Service{path: filepath.Join(root, "boards.json"), boards: []contracts.Board{}}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read boards: %w", err)
	}
	if err := json.Unmarshal(data, &s.boards); err != nil {
		return nil, fmt.Errorf("decode boards: %w", err)
	}
	if err := validateBoards(s.boards); err != nil {
		return nil, fmt.Errorf("load boards: %w", err)
	}
	if recoverInterrupted(s.boards, time.Now()) {
		if err := s.save(s.boards); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func validateBoards(boards []contracts.Board) error {
	if boards == nil {
		return errors.New("expected an array of boards")
	}
	ids := make(map[string]bool)
	sessions := make(map[string]bool)
	for i := range boards {
		b := &boards[i]
		if b.ID == "" || ids[b.ID] || b.Parallel < 1 {
			return errors.New("invalid board ID or parallel limit")
		}
		ids[b.ID] = true
		if err := (contracts.EditBoard{Action: contracts.SaveBoard, Board: b}).Validate(); err != nil {
			return err
		}
		if _, err := parsePause(b.Pause); err != nil {
			return err
		}
		for _, c := range b.Cards {
			if c.ID == "" || ids[c.ID] || strings.TrimSpace(c.Title) == "" || columnRank(c.Column) < 0 {
				return fmt.Errorf("invalid card in board %q", b.ID)
			}
			ids[c.ID] = true
			if c.SessionID != "" {
				if sessions[c.SessionID] {
					return fmt.Errorf("duplicate board session %q", c.SessionID)
				}
				sessions[c.SessionID] = true
			}
		}
	}
	return nil
}

func (s *Service) Snapshot() []contracts.Board {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]contracts.Board, len(s.boards))
	for i, b := range s.boards {
		out[i] = b.Clone()
	}
	return out
}

// Callers clone only the boards they change. Readers always see a published generation.
func (s *Service) save(next []contracts.Board) error {
	err := storage.WriteJSON(s.path, next)
	if errors.Is(err, storage.ErrReplacementNotSynced) {
		// The rename succeeded. Restore the prior generation so a failed
		// reservation cannot strand a card without a dispatcher.
		err = errors.Join(err, storage.WriteJSON(s.path, s.boards))
	}
	if err != nil {
		return fmt.Errorf("save boards: %w", err)
	}
	s.boards = next
	return nil
}

func (s *Service) saveBoard(index int, b contracts.Board) error {
	next := slices.Clone(s.boards)
	next[index] = b
	return s.save(next)
}

const historyLimit = 40

func record(b *contracts.Board, c *contracts.BoardCard, now time.Time, note string) {
	b.UpdatedAt, c.UpdatedAt = now, now
	c.History = append(c.History, contracts.BoardCardEvent{
		At: now, Column: c.Column, SessionID: c.SessionID, Note: clip(note, 300),
	})
	if len(c.History) > historyLimit {
		c.History = c.History[len(c.History)-historyLimit:]
	}
}

func clip(text string, limit int) string {
	last := 0
	for offset := range text {
		if limit == 0 {
			return text[:last] + "…"
		}
		last = offset
		limit--
	}
	return text
}
