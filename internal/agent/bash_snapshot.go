package agent

import (
	"context"
	_ "embed"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"gcode/internal/processutil"
)

//go:embed bash_snapshot.sh
var captureBash string

type bashSnapshot struct {
	mu   sync.Mutex
	file string
}

func (s *bashSnapshot) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file != "" {
		_ = os.Remove(s.file)
		s.file = ""
	}
}

func (s *bashSnapshot) prepare(ctx context.Context, sh ShellRuntime) (string, error) {
	if sh.Name != "bash" || runtime.GOOS != "windows" {
		return "", nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if s.file != "" {
		if info, err := os.Lstat(s.file); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			return s.file, nil
		}
		_ = os.Remove(s.file)
		s.file = ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", "gcode-bash-*.sh")
	if err != nil {
		return "", err
	}
	path := f.Name()
	if err = f.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	capture, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(capture, sh.path, "--noprofile", "--norc", "--login", "-c", captureBash)
	cmd.Dir = home
	cmd.Env = append(processutil.ToolEnvironment(os.Environ()), "GCODE_SNAPSHOT_FILE="+filepath.ToSlash(path))
	processutil.CancelProcessTree(cmd)
	err = cmd.Run()
	info, statErr := os.Stat(path)
	if err != nil || statErr != nil || info.Size() == 0 {
		_ = os.Remove(path)
		if capture.Err() != nil {
			return "", capture.Err()
		}
		return "", errors.Join(errors.New("could not capture Git Bash environment"), err, statErr)
	}
	s.file = path
	return path, nil
}
