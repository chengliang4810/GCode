package gitworkspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"gcode/internal/processutil"
)

var ErrNotRepository = errors.New("not a git repository")

// rev-parse also exits 128 for an invalid -C path or broken Git metadata.
func missingRepository(diagnostic string) bool {
	return diagnostic == "fatal: not a git repository (or any of the parent directories): .git" ||
		strings.HasPrefix(diagnostic, "fatal: not a git repository (or any parent up to mount point ") &&
			strings.HasSuffix(diagnostic, "Stopping at filesystem boundary (GIT_DISCOVERY_ACROSS_FILESYSTEM not set).")
}

func run(ctx context.Context, directory, index string, input []byte, args ...string) (string, error) {
	return runBounded(ctx, directory, index, input, nil, args...)
}

func runBounded(ctx context.Context, directory, index string, input []byte, stdout io.Writer, args ...string) (string, error) {
	if directory == "" || len(args) == 0 {
		return "", errors.New("missing Git operation or checkout")
	}
	command := exec.CommandContext(ctx, "git", append([]string{
		"-c", "core.quotePath=false", "-c", "core.hooksPath=", "-c", "core.fsmonitor=false",
		"-c", "core.pager=cat", "-c", "maintenance.auto=false", "-C", directory,
	}, args...)...)
	processutil.HideConsole(command)
	command.WaitDelay = 2 * time.Second
	command.Env = []string{"GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1", "GIT_OPTIONAL_LOCKS=0"}
	if index != "" {
		command.Env = append(command.Env, "GIT_INDEX_FILE="+index)
	}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(strings.ToUpper(name), "GIT_") {
			command.Env = append(command.Env, entry)
		}
	}
	probeRoot := len(args) == 2 && args[0] == "rev-parse" && args[1] == "--show-toplevel"
	if probeRoot {
		command.Env = append(command.Env, "LC_ALL=C")
	}
	if input != nil {
		command.Stdin = bytes.NewReader(input)
	}
	var diagnostic bytes.Buffer
	command.Stderr = &diagnostic
	var output []byte
	var err error
	if stdout != nil {
		command.Stdout = stdout
		err = command.Run()
	} else {
		output, err = command.Output()
	}
	if err != nil && ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		message := strings.TrimSpace(diagnostic.String())
		if probeRoot && command.ProcessState != nil && command.ProcessState.ExitCode() == 128 && missingRepository(message) {
			return "", fmt.Errorf("git %s: %w: %w", args[0], ErrNotRepository, err)
		}
		return "", fmt.Errorf("git %s: %s: %w", args[0], message, err)
	}
	return string(output), nil
}

func Output(ctx context.Context, directory string, args ...string) (string, error) {
	out, err := run(ctx, directory, "", nil, args...)
	return strings.TrimRight(out, "\r\n"), err
}
