package host

import (
	"context"
	"errors"
	"slices"

	"gcode/internal/board"
	"gcode/internal/contracts"
	"gcode/internal/legion"
	"gcode/internal/memory"
	"gcode/internal/storage"
)

func (e *Host) openWorkServices() error {
	root := e.storage.ConfigDirectory()
	var err error
	if e.boards, err = board.Open(root); err != nil {
		return err
	}
	if e.legion, err = legion.Open(root); err != nil {
		return err
	}
	if e.memories, err = memory.Open(root); err != nil {
		return err
	}
	e.state.Boards = e.boards.Snapshot()
	e.state.Legion = e.legion.Snapshot()
	e.state.Memory = e.memories.Snapshot()
	e.workReady = make(chan struct{}, 1)
	return nil
}

func (e *Host) wakeProjectWork() {
	select {
	case e.workReady <- struct{}{}:
	default:
	}
}

func (e *Host) editWork(ctx context.Context, projectID string, kind contracts.EventKind, apply func() error) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return err
	}
	if projectID != "" && !slices.ContainsFunc(e.state.Projects, func(p contracts.Project) bool { return p.ID == projectID }) {
		return errors.New("project not found")
	}
	err := e.withStateUnlocked(true, apply)
	if err != nil && (kind == contracts.EventBoardsChanged || !errors.Is(err, storage.ErrReplacementNotSynced)) {
		return err
	}
	if kind == contracts.EventLegionChanged {
		for _, id := range e.legion.Stopping() {
			if run := e.runs[id]; run != nil {
				run.Stop()
			}
		}
	}
	e.publishWorkLocked(kind)
	if kind != contracts.EventMemoryChanged {
		e.wakeProjectWork()
	}
	return err
}

func (e *Host) publishWorkLocked(kind contracts.EventKind) {
	switch kind {
	case contracts.EventBoardsChanged:
		e.state.Boards = e.boards.Snapshot()
	case contracts.EventLegionChanged:
		e.state.Legion = e.legion.Snapshot()
	case contracts.EventMemoryChanged:
		e.state.Memory = e.memories.Snapshot()
	}
	e.publishLocked(contracts.Event{Kind: kind})
}

func (e *Host) EditBoard(ctx context.Context, command contracts.EditBoard) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	var projectID string
	if command.Action == contracts.SaveBoard {
		projectID = command.Board.ProjectID
	}
	return e.editWork(ctx, projectID, contracts.EventBoardsChanged, func() error { return e.boards.Edit(command) })
}

func (e *Host) EditLegion(ctx context.Context, command contracts.EditLegion) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.editWork(ctx, command.ProjectID, contracts.EventLegionChanged, func() error { return e.legion.Edit(command) })
}

func (e *Host) EditMemory(ctx context.Context, command contracts.EditMemory) error {
	if err := command.Validate(); err != nil {
		return err
	}
	projectID := ""
	if command.Action == contracts.SaveMemory {
		projectID = command.ProjectID
	}
	return e.editWork(ctx, projectID, contracts.EventMemoryChanged, func() error { return e.memories.Edit(command) })
}

func (e *Host) memoryChanged() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.closed {
		e.publishWorkLocked(contracts.EventMemoryChanged)
	}
}
