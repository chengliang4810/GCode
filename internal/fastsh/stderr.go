package fastsh

import (
	"bytes"
	"io"
	"strings"
)

const diagnosticTail = 512

var hints = strings.NewReplacer(
	": command not found (PowerShell cmdlet — fastsh executes POSIX commands like ls, fd, rg, cat, jq; use POSIX built-ins or fall back to pwsh)", ": command not found. Use POSIX commands such as ls, rg or cat.",
	"Hint: fastsh uses a subset POSIX parser (no `if`/`for`/`while`/`until`/`case` or shell functions); fan out multi-target checks with `run_batch` (`cmds`) or fall back to the native shell.", "Hint: fastsh does not support loops, if, case or shell functions. Use separate commands or &&.",
	"(positional parameters and shell functions are not supported; use named variables, `run_batch`, or fall back to the native shell)", "(use named variables instead of positional parameters)",
)

type Stderr struct {
	Writer  io.Writer
	pending []byte
}

func (s *Stderr) Write(p []byte) (int, error) {
	n := len(p)
	if len(s.pending) > 0 {
		p = append(s.pending, p...)
	}
	// Keep only enough of a split line to recognize a fastsh diagnostic.
	end := max(bytes.LastIndexByte(p, '\n')+1, len(p)-diagnosticTail)
	if err := s.write(p[:end]); err != nil {
		return 0, err
	}
	s.pending = append(s.pending[:0], p[end:]...)
	return n, nil
}

func (s *Stderr) Flush() error {
	err := s.write(s.pending)
	s.pending = nil
	return err
}

func (s *Stderr) write(p []byte) error {
	if len(p) == 0 {
		return nil
	}
	if !bytes.Contains(p, []byte("fall back to")) {
		_, err := s.Writer.Write(p)
		return err
	}
	_, err := hints.WriteString(s.Writer, string(p))
	return err
}
