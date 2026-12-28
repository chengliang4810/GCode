// Package legion owns project squads, operation state and durable dispatch.
package legion

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

type Service struct {
	mu    sync.Mutex
	path  string
	state contracts.LegionState
}

type fileState struct {
	Version int `json:"version"`
	contracts.LegionState
}

// Open is called once per host data root, before scheduling any work.
func Open(root string) (*Service, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("legion storage root is required")
	}
	s := &Service{path: filepath.Join(root, "legion", "legion.json")}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open legion: %w", err)
	}
	var stored fileState
	if err := json.Unmarshal(data, &stored); err != nil {
		return nil, fmt.Errorf("decode legion: %w", err)
	}
	if stored.Version != 1 {
		return nil, fmt.Errorf("unsupported legion version %d", stored.Version)
	}
	s.state = stored.LegionState
	if err := validateState(s.state); err != nil {
		return nil, fmt.Errorf("invalid legion state: %w", err)
	}
	if interrupt(&s.state, time.Now().UTC()) {
		if err := s.save(s.state); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Service) Snapshot() contracts.LegionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Clone()
}

func (s *Service) save(next contracts.LegionState) error {
	err := storage.WriteJSON(s.path, fileState{Version: 1, LegionState: next})
	if errors.Is(err, storage.ErrReplacementNotSynced) {
		// A reservation with no dispatcher must remain claimable on retry.
		err = errors.Join(err, storage.WriteJSON(s.path, fileState{Version: 1, LegionState: s.state}))
	}
	if err != nil {
		return fmt.Errorf("save legion: %w", err)
	}
	s.state = next
	return nil
}

func (s *Service) Edit(cmd contracts.EditLegion) error {
	if err := cmd.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state.Clone()
	now := time.Now().UTC()
	switch cmd.Action {
	case contracts.LegionCreateSquad, contracts.LegionUpdateSquad, contracts.LegionDeleteSquad, contracts.LegionDeploy:
		if err := editSquad(&next, cmd.Clone(), now); err != nil {
			return err
		}
	default:
		op := operationByID(&next, cmd.OperationID)
		if op == nil || !op.Active() {
			return errors.New("active legion operation not found")
		}
		if cmd.ProjectID != "" && cmd.ProjectID != op.ProjectID || cmd.SquadID != "" && cmd.SquadID != op.SquadID {
			return errors.New("legion operation scope mismatch")
		}
		if err := editOperation(&next, op, cmd, now); err != nil {
			return err
		}
		op.UpdatedAt = now
	}
	return s.save(next)
}

func operationByID(state *contracts.LegionState, id string) *contracts.LegionOperation {
	for i := range state.Operations {
		if state.Operations[i].ID == id {
			return &state.Operations[i]
		}
	}
	return nil
}

func squadByID(state *contracts.LegionState, id string) *contracts.LegionSquad {
	for i := range state.Squads {
		if state.Squads[i].ID == id {
			return &state.Squads[i]
		}
	}
	return nil
}

func memberByID(members []contracts.LegionMember, id string) *contracts.LegionMember {
	for i := range members {
		if members[i].ID == id {
			return &members[i]
		}
	}
	return nil
}
