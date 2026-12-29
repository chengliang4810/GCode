package host

import (
	"context"
	"errors"
	"gcode/internal/workspace"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/terminalhost"
)

var _ contracts.TerminalService = (*Host)(nil)

// TerminalAccessChanged refreshes the projected terminal list without
// restarting subscriptions or modifying any running terminal.
func (e *Host) TerminalAccessChanged() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.closed {
		e.publishLocked(contracts.Event{Kind: contracts.EventTerminalAccessChanged})
	}
}

func (e *Host) createTerminalLocked(command contracts.CreateTerminal) error {
	directory := e.projectPath(command.ProjectID)
	projectID := command.ProjectID
	rootID := e.storage.ActiveRootID()
	if projectID != "" && !slices.ContainsFunc(e.state.Projects, func(p contracts.Project) bool { return p.ID == projectID }) {
		return errors.New("project not found")
	}
	if command.SessionID != "" {
		index := e.state.SessionIndex(command.SessionID)
		if index < 0 {
			return errors.New("session not found")
		}
		if err := e.journal.EnsureLoaded(command.SessionID); err != nil {
			return err
		}
		session := e.state.Sessions[index]
		if command.ProjectID != "" && command.ProjectID != session.ProjectID {
			return errors.New("terminal project does not match the session")
		}
		directory = session.CWD
		projectID = session.ProjectID
		rootID = session.StorageRootID
	}
	meta, err := e.terminals.Prepare(command, e.state.Terminals, rootID, projectID, directory)
	if err != nil {
		return err
	}
	ownerID := command.SessionID
	if ownerID == "" {
		ownerID = meta.ID
	}
	var host *terminalhost.Session
	err = e.withStateUnlocked(true, func() error {
		if command.Path != "" || command.ID != "" {
			if projectID == "" || command.SessionID != "" {
				return errors.New("a project folder is required")
			}
			folder, err := workspace.Directory(directory, command.Path)
			if err != nil {
				return err
			}
			meta.CWD = folder
		}
		env, err := e.storage.ProcessEnvironment(rootID, ownerID)
		if err != nil {
			return err
		}
		host, err = terminalhost.StartWithEnvironment(meta.CWD, env)
		return err
	})
	if err != nil {
		return err
	}
	e.terminals[meta.ID] = host
	e.state.Terminals = append(e.state.Terminals, meta)
	if err = e.persistLocked(command.SessionID); err != nil {
		delete(e.terminals, meta.ID)
		_ = host.Close()
		return err
	}
	e.wg.Go(func() {
		status, code, output := host.Exit()
		e.mu.Lock()
		defer e.mu.Unlock()
		if !e.terminals.Release(meta.ID, host) {
			return
		}
		index := slices.IndexFunc(e.state.Terminals, func(t contracts.Terminal) bool { return t.ID == meta.ID })
		if index < 0 {
			return
		}
		current := &e.state.Terminals[index]
		current.Status, current.ExitCode, current.Output = status, code, output
		if err := e.persistLocked(meta.SessionID); err != nil {
			e.state.Terminals[index].Status = "failed"
			e.state.Terminals[index].StorageError = err.Error()
		}
		e.publishLocked(contracts.Event{Kind: contracts.EventTerminalExited})
	})
	e.publishLocked(contracts.Event{Kind: contracts.EventTerminalCreated})
	return nil
}

func (e *Host) terminalCommand(ctx context.Context, command contracts.UpdateTerminal, owner *terminalhost.Session) error {
	e.mu.Lock()
	if err := e.checkLocked(ctx); err != nil {
		e.mu.Unlock()
		return err
	}
	host := e.terminals[command.ID]
	if host == nil || owner != nil && host != owner {
		e.mu.Unlock()
		return errors.New("terminal process is not running")
	}
	e.mu.Unlock()
	return host.Execute(ctx, command, func() error {
		e.mu.Lock()
		defer e.mu.Unlock()
		if err := e.checkLocked(ctx); err != nil {
			return err
		}
		if e.terminals[command.ID] != host {
			return errors.New("terminal is closed")
		}
		if command.Action != contracts.TerminalResize {
			e.publishLocked(contracts.Event{Kind: contracts.EventTerminalChanged})
			return nil
		}
		index := slices.IndexFunc(e.state.Terminals, func(t contracts.Terminal) bool { return t.ID == command.ID })
		if index < 0 {
			return errors.New("terminal not found")
		}
		before := e.state.Terminals[index]
		size := command.TerminalSize
		if before.Columns == size.Columns && before.Rows == size.Rows {
			return nil
		}
		e.state.Terminals[index].Columns, e.state.Terminals[index].Rows = size.Columns, size.Rows
		if owner == nil {
			if err := e.persistLocked(before.SessionID); err != nil {
				e.state.Terminals[index] = before
				return err
			}
		}
		e.publishLocked(contracts.Event{Kind: contracts.EventTerminalResized})
		return nil
	})
}

func (e *Host) closeTerminalLocked(id string) (func(), error) {
	index := slices.IndexFunc(e.state.Terminals, func(t contracts.Terminal) bool { return t.ID == id })
	if index < 0 {
		return nil, errors.New("terminal not found")
	}
	removed := e.state.Terminals[index]
	sessionID := removed.SessionID
	e.state.Terminals = slices.Delete(e.state.Terminals, index, index+1)
	if err := e.persistLocked(sessionID); err != nil {
		return nil, err
	}
	if removed.SessionID == "" && removed.OutputRef != "" && !e.journal.TerminalRefInUse(removed.StorageRootID, removed.OutputRef) {
		e.journal.RemoveTerminalOutput(removed.StorageRootID, removed.OutputRef)
	}
	host := e.terminals[id]
	delete(e.terminals, id)
	e.publishLocked(contracts.Event{Kind: contracts.EventTerminalClosed})
	if host != nil {
		return func() { _ = host.Close() }, nil
	}
	return nil, nil
}

func (e *Host) OpenTerminal(ctx context.Context, id string) (contracts.TerminalStream, error) {
	e.mu.Lock()
	if err := e.checkLocked(ctx); err != nil {
		e.mu.Unlock()
		return nil, err
	}
	host := e.terminals[id]
	if host == nil {
		index := slices.IndexFunc(e.state.Terminals, func(t contracts.Terminal) bool { return t.ID == id })
		if index < 0 {
			e.mu.Unlock()
			return nil, errors.New("terminal not found")
		}
		meta := e.state.Terminals[index]
		e.mu.Unlock()
		if meta.StorageError != "" && meta.Output == "" {
			return nil, errors.New(meta.StorageError)
		}
		if meta.Status == "running" {
			return nil, errors.New("terminal process is not running")
		}
		return terminalhost.History(meta.Output), nil
	}
	e.mu.Unlock()
	stream, err := host.Attach(ctx)
	if err != nil {
		return nil, err
	}
	return &engineTerminalStream{Stream: stream, host: e, id: id, owner: host}, nil
}

func (e *Host) WriteTerminal(ctx context.Context, id string, data []byte) (int, error) {
	e.mu.Lock()
	if err := e.checkLocked(ctx); err != nil {
		e.mu.Unlock()
		return 0, err
	}
	host := e.terminals[id]
	e.mu.Unlock()
	if host == nil {
		return 0, errors.New("terminal process is not running")
	}
	return host.Write(data)
}

type engineTerminalStream struct {
	*terminalhost.Stream
	host  *Host
	id    string
	owner *terminalhost.Session
}

func (s *engineTerminalStream) Resize(columns, rows int) error {
	return s.host.terminalCommand(context.Background(), contracts.UpdateTerminal{
		Action: contracts.TerminalResize, ID: s.id,
		TerminalSize: &contracts.TerminalSize{Columns: columns, Rows: rows},
	}, s.owner)
}
