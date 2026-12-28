package gitworkspace

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (index commitIndex) hook(ctx context.Context, name string, args ...string) error {
	command := []string{"hook", "run", "--ignore-missing", name}
	if len(args) != 0 {
		command = append(append(command, "--"), args...)
	}
	_, err := index.git(ctx, "", command...)
	return err
}

// This operation creates ordinary single-parent commits. An in-progress Git
// operation must be completed by Git with its own parent and sequencer state.
func (index commitIndex) checkOperation() error {
	for _, marker := range []string{"MERGE_HEAD", "CHERRY_PICK_HEAD", "REVERT_HEAD", "rebase-merge", "rebase-apply", "sequencer"} {
		_, err := os.Lstat(filepath.Join(filepath.Dir(index.original), marker))
		if err == nil {
			return fmt.Errorf("finish the current Git operation before committing (%s)", marker)
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (index commitIndex) createCommit(ctx context.Context, frozen frozenCommit, message string) (string, error) {
	if err := index.hook(ctx, "pre-commit"); err != nil {
		return "", err
	}
	path := index.path + ".message"
	if err := os.WriteFile(path, []byte(message+"\n"), 0600); err != nil {
		return "", err
	}
	defer os.Remove(path)
	if err := index.hook(ctx, "prepare-commit-msg", path, "message"); err != nil {
		return "", err
	}
	if err := index.hook(ctx, "commit-msg", path); err != nil {
		return "", err
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	clean, err := index.git(ctx, string(body), "stripspace")
	if err != nil {
		return "", err
	}
	if clean == "" || strings.ContainsRune(clean, 0) {
		return "", errors.New("invalid commit message after hooks")
	}
	tree, err := index.git(ctx, "", "write-tree")
	if err != nil {
		return "", err
	}
	if tree != frozen.tree {
		return "", errors.New("a Git hook changed the selection, refresh before committing")
	}
	args := []string{"commit-tree", frozen.tree}
	if frozen.head != "" {
		args = append(args, "-p", frozen.head)
	}
	sign, err := index.git(ctx, "", "config", "--type=bool", "--default=false", "--get", "commit.gpgSign")
	if err != nil {
		return "", err
	}
	if sign == "true" {
		args = append(args, "-S")
	}
	return index.git(ctx, clean+"\n", args...)
}

// Preparing an update to HEAD locks both the symbolic ref and its target.
// Comparing just the old object ID would allow a switch to another branch
// pointing at the same commit. EOF before "commit" aborts the transaction.
func (index commitIndex) publishCommit(ctx context.Context, frozen frozenCommit, branch, sha, message string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	publish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	subject, _, _ := strings.Cut(message, "\n")
	// Keep a long subject out of the OS argument limit. The complete
	// message has already reached commit-tree on standard input.
	subject = fmt.Sprintf("commit: %.256s", subject)
	cmd := index.command(publish, "update-ref", "-m", subject, "--stdin")
	var diagnostic bytes.Buffer
	cmd.Stderr = &diagnostic
	pipe, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	replies, err := cmd.StdoutPipe()
	if err != nil {
		_ = pipe.Close()
		return err
	}
	if err = cmd.Start(); err != nil {
		_ = pipe.Close()
		_ = replies.Close()
		return err
	}
	reader := bufio.NewReader(replies)
	old := frozen.head
	if old == "" {
		old = strings.Repeat("0", len(sha))
	}
	_, err = fmt.Fprintf(pipe, "start\nupdate HEAD %s %s\nprepare\n", sha, old)
	for _, want := range []string{"start: ok", "prepare: ok"} {
		if err != nil {
			break
		}
		var line string
		line, err = reader.ReadString('\n')
		if err == nil && strings.TrimSpace(line) != want {
			err = fmt.Errorf("unexpected git update-ref response %q", line)
		}
	}
	if err == nil {
		var current string
		current, err = index.git(ctx, "", "symbolic-ref", "--no-recurse", "HEAD")
		if err == nil && current != "refs/heads/"+branch {
			err = errors.New("the branch changed, refresh before committing")
		}
	}
	if err == nil {
		err = frozen.binding.Check()
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		_, err = io.WriteString(pipe, "commit\n")
	}
	_ = pipe.Close()
	reply, readErr := io.ReadAll(reader)
	waitErr := cmd.Wait()
	if err == nil && readErr == nil && waitErr == nil && strings.TrimSpace(string(reply)) == "commit: ok" {
		return nil
	}
	// Git may have published the ref before its final acknowledgement
	// was interrupted (for example in a committed reference hook).
	if err == nil {
		check, stop := context.WithTimeout(context.WithoutCancel(ctx), SourceTimeout)
		defer stop()
		current, lookupErr := index.git(check, "", "rev-parse", "--verify", "refs/heads/"+branch)
		if lookupErr == nil && current == sha {
			return nil
		}
		if lookupErr != nil {
			return fmt.Errorf("%w at %q; verify commit %s on %s: %w", errInstallIndex, index.path, sha, branch, lookupErr)
		}
	}
	if waitErr != nil {
		return fmt.Errorf("git update-ref: %s: %w", strings.TrimSpace(diagnostic.String()), waitErr)
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("git update-ref did not confirm commit %s: %s", sha, reply)
}
