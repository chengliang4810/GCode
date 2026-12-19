package gitworkspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"gcode/internal/processutil"
)

func run(ctx context.Context, directory, index string, input []byte, args ...string) (string, error) {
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
	if input != nil {
		command.Stdin = bytes.NewReader(input)
	}
	var diagnostic bytes.Buffer
	command.Stderr = &diagnostic
	output, err := command.Output()
	if err != nil && ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("git %s: %s: %w", args[0], strings.TrimSpace(diagnostic.String()), err)
	}
	return string(output), nil
}

func Output(ctx context.Context, directory string, args ...string) (string, error) {
	out, err := run(ctx, directory, "", nil, args...)
	return strings.TrimRight(out, "\r\n"), err
}
