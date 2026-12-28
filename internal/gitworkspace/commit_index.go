package gitworkspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gcode/internal/processutil"
)

type commitIndex struct {
	root, original, path string
	objects, alternate   string
}

func withCommitIndex(ctx context.Context, directory string, committing bool, use func(commitIndex) error) error {
	root, err := Output(ctx, directory, "rev-parse", "--show-toplevel")
	if err != nil {
		return err
	}
	original, err := Output(ctx, root, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return err
	}
	index := commitIndex{root: root, original: original}
	var parent string
	if committing {
		lock, err := os.OpenFile(original+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		defer os.Remove(lock.Name())
		if err := lock.Close(); err != nil {
			return err
		}
		parent = filepath.Dir(original)
	}
	dir, err := os.MkdirTemp(parent, "gcode-stage-")
	if err != nil {
		return err
	}
	index.path = filepath.Join(dir, "index")
	defer os.Remove(dir)
	defer os.Remove(index.path + ".lock")
	// Both preview and validation can encounter unapproved content. Keep
	// objects separate from the index, which may be needed for recovery.
	index.objects = filepath.Join(dir, "objects")
	if err := os.Mkdir(index.objects, 0700); err != nil {
		return err
	}
	defer os.RemoveAll(index.objects)
	index.alternate, err = Output(ctx, root, "rev-parse", "--path-format=absolute", "--git-path", "objects")
	if err != nil {
		return err
	}
	if info, err := os.Lstat(original); err == nil {
		if !info.Mode().IsRegular() {
			return errors.New("the Git index is not a regular file")
		}
		data, err := os.ReadFile(original)
		if err != nil {
			return err
		}
		if err = os.WriteFile(index.path, data, info.Mode().Perm()); err != nil {
			_ = os.Remove(index.path)
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	err = use(index)
	if !errors.Is(err, errInstallIndex) {
		_ = os.Remove(index.path)
	}
	return err
}

var errInstallIndex = errors.New("verify the Git commit before recovering the saved index")

// Let Git transfer only objects reachable from the approved tree. The
// quarantine may also contain other trees or blobs produced by filters.
func (index *commitIndex) publishObjects(ctx context.Context, frozen frozenCommit) error {
	if index.objects == "" || frozen.tree == "" {
		return errors.New("no frozen Git tree to publish")
	}
	revisions := frozen.tree + "\n"
	if frozen.head != "" {
		revisions += "^" + frozen.head + "^{tree}\n"
	}
	pack := index.command(ctx, "pack-objects", "--local", "--revs", "--stdout", "--quiet")
	pack.Stdin = strings.NewReader(revisions)
	var diagnostic bytes.Buffer
	pack.Stderr = &diagnostic
	pipe, err := pack.StdoutPipe()
	if err != nil {
		return err
	}
	if err := pack.Start(); err != nil {
		return err
	}
	real := *index
	real.objects, real.alternate = "", ""
	unpack := real.command(ctx, "unpack-objects", "-q")
	unpack.Stdin = pipe
	output, unpackErr := unpack.CombinedOutput()
	_ = pipe.Close()
	packErr := pack.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	if packErr != nil {
		return fmt.Errorf("git pack-objects: %s: %w", strings.TrimSpace(diagnostic.String()), packErr)
	}
	if unpackErr != nil {
		return fmt.Errorf("git unpack-objects: %s: %w", bytes.TrimSpace(output), unpackErr)
	}
	index.objects, index.alternate = "", ""
	return nil
}

func (index commitIndex) command(ctx context.Context, args ...string) *exec.Cmd {
	options := []string{
		"-C", index.root, "-c", "core.quotePath=false", "-c", "core.fsmonitor=false",
		"-c", "core.pager=cat", "-c", "maintenance.auto=false",
	}
	env := []string{"GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1", "GIT_OPTIONAL_LOCKS=0", "GIT_INDEX_FILE=" + index.path}
	switch args[0] {
	case "hook", "commit-tree", "update-ref":
	default:
		options = append(options, "-c", "core.hooksPath=", "-c", "hook.post-index-change.enabled=false")
	}
	if index.objects != "" {
		env = append(env, "GIT_OBJECT_DIRECTORY="+index.objects, "GIT_ALTERNATE_OBJECT_DIRECTORIES="+strconv.Quote(index.alternate))
	}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(strings.ToUpper(name), "GIT_") {
			env = append(env, entry)
		}
	}
	cmd := exec.CommandContext(ctx, "git", append(options, args...)...)
	processutil.HideConsole(cmd)
	cmd.Env = env
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

func (index commitIndex) git(ctx context.Context, input string, args ...string) (string, error) {
	cmd := index.command(ctx, args...)
	cmd.Stdin = strings.NewReader(input)
	var diagnostic bytes.Buffer
	cmd.Stderr = &diagnostic
	out, err := cmd.Output()
	if err != nil && ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("git %s: %s: %w", args[0], strings.TrimSpace(diagnostic.String()), err)
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}
