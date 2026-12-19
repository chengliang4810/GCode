package terminalhost

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"gcode/internal/contracts"
)

type Processes map[string]*Session

func (p Processes) Prepare(command contracts.CreateTerminal, terminals []contracts.Terminal, rootID, projectID, directory string) (contracts.Terminal, error) {
	if len(p) >= 32 {
		return contracts.Terminal{}, errors.New("too many terminals; close unused terminal tabs")
	}
	id := command.ID
	if id == "" {
		id = contracts.NewID("terminal")
	} else if suffix, ok := strings.CutPrefix(id, "terminal_"); !ok || len(suffix) != 26 || strings.ContainsFunc(suffix, func(r rune) bool {
		return (r < 'A' || r > 'Z') && (r < '2' || r > '7')
	}) {
		return contracts.Terminal{}, errors.New("invalid terminal ID")
	}
	if p[id] != nil || slices.ContainsFunc(terminals, func(t contracts.Terminal) bool { return t.ID == id }) {
		return contracts.Terminal{}, errors.New("terminal ID already exists")
	}
	return contracts.Terminal{ID: id, StorageRootID: rootID, SessionID: command.SessionID, ProjectID: projectID, Title: "Terminal", CWD: directory, Columns: 80, Rows: 24, Status: "running"}, nil
}

func (p Processes) Detach(previous []contracts.Terminal, removed map[string]string) map[string][]*Session {
	out := make(map[string][]*Session)
	for _, row := range previous {
		if removed[row.SessionID] == "" {
			continue
		}
		if process := p[row.ID]; process != nil {
			delete(p, row.ID)
			out[row.SessionID] = append(out[row.SessionID], process)
		}
	}
	return out
}

func (p Processes) Release(id string, owner *Session) bool {
	if owner == nil || p[id] != owner {
		return false
	}
	delete(p, id)
	return true
}

func (s *Session) Exit() (string, int, string) {
	code, err := s.Result()
	history := strings.ToValidUTF8(string(s.History()), "\uFFFD")
	if err != nil {
		return "failed", code, history + "\r\n" + err.Error()
	}
	return "exited", code, history
}

func (s *Session) Execute(ctx context.Context, command contracts.UpdateTerminal, commit func() error) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.done:
		return io.ErrClosedPipe
	case s.commands <- struct{}{}:
	}
	defer func() { <-s.commands }()
	if err := ctx.Err(); err != nil {
		return err
	}
	switch command.Action {
	case contracts.TerminalWrite:
		if len(command.Text) > 64<<10 {
			return errors.New("terminal input exceeds 64 KiB")
		}
		_, err := s.Write([]byte(command.Text))
		if err != nil {
			return err
		}
	case contracts.TerminalResize:
		if command.TerminalSize == nil {
			return errors.New("terminal size is required")
		}
		size := command.TerminalSize
		if err := s.Resize(size.Columns, size.Rows); err != nil {
			return err
		}
	case contracts.TerminalClear:
		if err := s.Clear(); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown terminal operation %d", command.Action)
	}

	return commit()
}

type transcript struct{ *strings.Reader }

func History(output string) contracts.TerminalStream { return transcript{strings.NewReader(output)} }
func (transcript) Write([]byte) (int, error)         { return 0, io.ErrClosedPipe }
func (transcript) Resize(int, int) error             { return nil }
func (transcript) Close() error                      { return nil }
