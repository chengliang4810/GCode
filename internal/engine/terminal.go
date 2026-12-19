package engine

import (
	"context"
	"errors"
	"fmt"
	"gcode/internal/workspace"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"gcode/internal/contracts"
	"gcode/internal/terminalhost"
)

var _ contracts.TerminalService = (*Engine)(nil)

func (e *Engine) createTerminalLocked(command contracts.CreateTerminal) error {
	if len(e.terminals) >= 32 {
		return errors.New("too many terminals; close unused terminal tabs")
	}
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
	if _, err := e.storage.Resolve(rootID); err != nil {
		return err
	}
	if command.Path != "" || command.ID != "" {
		if projectID == "" || command.SessionID != "" {
			return errors.New("a project folder is required")
		}
		var err error
		directory, err = terminalDirectory(directory, command.Path)
		if err != nil {
			return err
		}
	}
	terminalID := command.ID
	if terminalID == "" {
		terminalID = contracts.NewID("terminal")
	} else if suffix, ok := strings.CutPrefix(terminalID, "terminal_"); !ok || len(suffix) != 26 || strings.ContainsFunc(suffix, func(r rune) bool {
		return (r < 'A' || r > 'Z') && (r < '2' || r > '7')
	}) {
		return errors.New("invalid terminal ID")
	}
	if slices.ContainsFunc(e.state.Terminals, func(t contracts.Terminal) bool { return t.ID == terminalID }) {
		return errors.New("terminal ID already exists")
	}
	ownerID := command.SessionID
	if ownerID == "" {
		ownerID = terminalID
	}
	environment, err := e.processEnvironment(rootID, ownerID)
	if err != nil {
		return err
	}
	host, err := terminalhost.StartWithEnvironment(directory, environment)
	if err != nil {
		return err
	}
	meta := contracts.Terminal{ID: terminalID, StorageRootID: rootID, SessionID: command.SessionID, ProjectID: projectID, Title: "Terminal", CWD: directory, Columns: 80, Rows: 24, Status: "running"}
	e.terminals[meta.ID] = host
	e.state.Terminals = append(e.state.Terminals, meta)
	if err = e.persistLocked(command.SessionID); err != nil {
		delete(e.terminals, meta.ID)
		_ = host.Close()
		return err
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		code, waitErr := host.Result()
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.terminals[meta.ID] != host {
			return
		}
		for i := range e.state.Terminals {
			current := &e.state.Terminals[i]
			if current.ID != meta.ID {
				continue
			}
			current.Status = "exited"
			current.ExitCode = code
			current.Output = terminalHistoryText(host.History())
			if waitErr != nil {
				current.Status = "failed"
				current.Output += "\r\n" + waitErr.Error()
			}
		}
		if err := e.persistLocked(meta.SessionID); err != nil {
			for i := range e.state.Terminals {
				if e.state.Terminals[i].ID == meta.ID {
					e.state.Terminals[i].Status = "failed"
				}
			}
		}
		e.publishLocked(contracts.Event{Kind: contracts.EventTerminalExited})
	}()
	e.publishLocked(contracts.Event{Kind: contracts.EventTerminalCreated})
	return nil
}

func terminalDirectory(project, relative string) (string, error) {
	name, err := workspace.RelativePath(relative)
	if err != nil {
		return "", err
	}
	root, err := filepath.EvalSymlinks(project)
	if err != nil {
		return "", err
	}
	target, err := filepath.EvalSymlinks(filepath.Join(root, name))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || !filepath.IsLocal(rel) {
		return "", errors.New("terminal directory is outside the project")
	}
	info, err := os.Stat(target)
	if err != nil || !info.IsDir() {
		return "", errors.New("terminal directory is unavailable")
	}
	return target, nil
}

func (e *Engine) terminalCommand(ctx context.Context, command contracts.UpdateTerminal, persist bool) error {
	e.mu.Lock()
	if err := e.checkLocked(ctx); err != nil {
		e.mu.Unlock()
		return err
	}
	host := e.terminals[command.ID]
	if host == nil {
		e.mu.Unlock()
		return errors.New("terminal process is not running")
	}
	if e.terminalOps == nil {
		e.terminalOps = make(map[string]*sync.Mutex)
	}
	op := e.terminalOps[command.ID]
	if op == nil {
		op = &sync.Mutex{}
		e.terminalOps[command.ID] = op
	}
	e.mu.Unlock()
	// Serialize a terminal's commands and metadata commits, without preventing
	// unrelated sessions, snapshots or Close from acquiring the engine lock.
	op.Lock()
	defer op.Unlock()
	e.mu.Lock()
	err := e.checkLocked(ctx)
	if err == nil && e.terminals[command.ID] != host {
		err = errors.New("terminal is closed")
	}
	e.mu.Unlock()
	if err != nil {
		return err
	}
	switch command.Action {
	case contracts.TerminalWrite:
		if len(command.Text) > 64<<10 {
			return errors.New("terminal input exceeds 64 KiB")
		}
		_, err := host.Write([]byte(command.Text))
		if err != nil {
			return err
		}
	case contracts.TerminalResize:
		if command.TerminalSize == nil {
			return errors.New("terminal size is required")
		}
		size := command.TerminalSize
		if err := host.Resize(size.Columns, size.Rows); err != nil {
			return err
		}
	case contracts.TerminalClear:
		if err := host.Clear(); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown terminal operation %d", command.Action)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return err
	}
	if e.terminals[command.ID] != host {
		return errors.New("terminal is closed")
	}
	for i := range e.state.Terminals {
		meta := &e.state.Terminals[i]
		if meta.ID != command.ID {
			continue
		}
		before := *meta
		if command.Action == contracts.TerminalResize {
			meta.Columns, meta.Rows = command.TerminalSize.Columns, command.TerminalSize.Rows
		}
		if persist {
			if err := e.persistLocked(meta.SessionID); err != nil {
				*meta = before
				return err
			}
			// Input and clear only write to the PTY: the metadata is committed but
			// no snapshot section moved, so the frame names none (see
			// patchEmptyDomains). A resize rewrites the terminal row instead.
			if command.Action == contracts.TerminalResize {
				e.publishLocked(contracts.Event{Kind: contracts.EventTerminalResized})
			} else {
				e.publishLocked(contracts.Event{Kind: contracts.EventTerminalChanged})
			}
		} else if meta.Columns != before.Columns || meta.Rows != before.Rows {
			e.publishLocked(contracts.Event{Kind: contracts.EventTerminalResized})
		}
		break
	}
	return nil
}

func (e *Engine) closeTerminalLocked(id string) (func(), error) {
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
	delete(e.terminalOps, id)
	e.publishLocked(contracts.Event{Kind: contracts.EventTerminalClosed})
	if host != nil {
		return func() { _ = host.Close() }, nil
	}
	return nil, nil
}

func (e *Engine) OpenTerminal(ctx context.Context, id string) (contracts.TerminalStream, error) {
	e.mu.Lock()
	if err := e.checkLocked(ctx); err != nil {
		e.mu.Unlock()
		return nil, err
	}
	host := e.terminals[id]
	if host == nil {
		e.mu.Unlock()
		return nil, errors.New("terminal process is not running; create a new terminal")
	}
	stream, err := host.Attach(ctx)
	e.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return &engineTerminalStream{Stream: stream, engine: e, id: id}, nil
}

func (e *Engine) WriteTerminal(ctx context.Context, id string, data []byte) (int, error) {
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
	engine *Engine
	id     string
}

func (s *engineTerminalStream) Resize(columns, rows int) error {
	return s.engine.terminalCommand(context.Background(), contracts.UpdateTerminal{
		Action: contracts.TerminalResize, ID: s.id,
		TerminalSize: &contracts.TerminalSize{Columns: columns, Rows: rows},
	}, false)
}

func terminalHistoryText(history []byte) string {
	return strings.ToValidUTF8(string(history), "\uFFFD")
}
