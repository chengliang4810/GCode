package gitworkspace

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"gcode/internal/contracts"
)

func Status(ctx context.Context, directory string) (contracts.GitStatus, error) {
	var result contracts.GitStatus
	root, err := Output(ctx, directory, "rev-parse", "--show-toplevel")
	if err != nil {
		return result, err
	}
	branch, err := Output(ctx, root, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return result, errors.New("select a branch before committing")
	}
	state, err := Output(ctx, root, "status", "--porcelain=v1", "--branch", "--no-renames", "-z", "--untracked-files=all", "--ignore-submodules=none")
	if err != nil {
		return result, err
	}
	index, err := Output(ctx, root, "diff", "--cached", "--raw", "--no-ext-diff", "--no-textconv", "--no-abbrev", "-z")
	if err != nil {
		return result, err
	}
	head, err := Output(ctx, root, "for-each-ref", "--format=%(objectname)", "refs/heads/"+branch)
	if err != nil {
		return result, err
	}
	digest := sha256.New()
	fmt.Fprintf(digest, "%s\x00%s\x00%s\x00%s\x00%s\x00", root, branch, head, state, index)
	result.Branch = branch
	for entry := range strings.SplitSeq(state, "\x00") {
		if entry == "" || strings.HasPrefix(entry, "## ") {
			continue
		}
		if len(entry) < 4 || entry[2] != ' ' || !utf8.ValidString(entry) || !filepath.IsLocal(entry[3:]) {
			return result, errors.New("invalid Git status entry")
		}
		path := entry[3:]
		if strings.Contains(entry[:2], "U") || entry[:2] == "AA" || entry[:2] == "DD" {
			return result, errors.New("resolve merge conflicts before committing")
		}
		if entry[0] != ' ' && entry[0] != '?' {
			result.Staged = append(result.Staged, path)
		}
		if entry[1] == ' ' {
			continue
		}
		result.Unstaged = append(result.Unstaged, path)
		if entry[1] != 'D' {
			info, statErr := os.Lstat(filepath.Join(root, filepath.FromSlash(path)))
			if statErr != nil {
				return result, statErr
			}
			fmt.Fprintf(digest, "%s\x00%d\x00%d\x00%d\x00", path, info.Mode(), info.Size(), info.ModTime().UnixNano())
		}
	}
	result.Revision = fmt.Sprintf("%x", digest.Sum(nil))
	return result, nil
}

func Commit(ctx context.Context, directory string, request contracts.GitCommitRequest) (contracts.GitCommitResult, error) {
	var result contracts.GitCommitResult
	message := strings.TrimSpace(request.Message)
	if message == "" || len(message) > 65536 || strings.ContainsRune(message, 0) {
		return result, errors.New("invalid commit message")
	}
	root, err := Output(ctx, directory, "rev-parse", "--show-toplevel")
	if err != nil {
		return result, err
	}
	commit := func(index string) error {
		return commitChanges(ctx, root, index, message, request)
	}
	if request.IncludeAll {
		err = withCommitIndex(ctx, root, commit)
	} else {
		err = commit("")
	}
	if err != nil {
		return result, err
	}
	result.SHA, err = Output(ctx, root, "rev-parse", "--verify", "HEAD")
	return result, err
}

func commitChanges(ctx context.Context, root, index, message string, request contracts.GitCommitRequest) error {
	status, err := Status(ctx, root)
	if err != nil {
		return err
	}
	if status.Revision != request.Revision {
		return errors.New("the checkout changed, refresh before committing")
	}
	if len(status.Staged) == 0 && (!request.IncludeAll || len(status.Unstaged) == 0) {
		return errors.New("no changes selected for commit")
	}
	if request.IncludeAll && len(status.Unstaged) != 0 {
		paths := []byte(strings.Join(status.Unstaged, "\x00") + "\x00")
		if _, err = run(ctx, root, index, paths, "--literal-pathspecs", "add", "-A", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
			return err
		}
	}
	_, err = run(ctx, root, index, []byte(message), "commit", "--file=-")
	return err
}

// Leave the user's staging area intact if adding files or creating a commit fails.
func withCommitIndex(ctx context.Context, root string, commit func(string) error) error {
	index, err := Output(ctx, root, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return err
	}
	lock, err := os.OpenFile(index+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer os.Remove(lock.Name())
	if err := lock.Close(); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(filepath.Dir(index), "gcode-stage-")
	if err != nil {
		return err
	}
	defer os.Remove(dir)
	next := filepath.Join(dir, "index")
	defer os.Remove(next + ".lock")
	if info, err := os.Lstat(index); err == nil {
		if !info.Mode().IsRegular() {
			return errors.New("the Git index is not a regular file")
		}
		data, err := os.ReadFile(index)
		if err != nil {
			return err
		}
		if err = os.WriteFile(next, data, info.Mode().Perm()); err != nil {
			_ = os.Remove(next)
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := commit(next); err != nil {
		_ = os.Remove(next)
		return err
	}
	if err := os.Rename(next, index); err != nil {
		return fmt.Errorf("commit created, but the updated Git index remains at %q: %w", next, err)
	}
	return nil
}
