package gitworkspace

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gcode/internal/contracts"
)

type WorktreeBinding struct {
	Root, ID string
}

func SessionBinding(session contracts.Session) WorktreeBinding {
	if session.WorktreeID != "" {
		return WorktreeBinding{Root: session.CWD, ID: session.WorktreeID}
	}
	if source := session.SourceContext; source != nil {
		return WorktreeBinding{Root: source.RepoRoot, ID: source.CheckoutID}
	}
	return WorktreeBinding{}
}

func ProjectBinding(project contracts.Project) WorktreeBinding {
	var binding WorktreeBinding
	for _, tree := range project.Worktrees {
		if Contains(tree, project.Path) && len(tree.Path) > len(binding.Root) {
			binding = WorktreeBinding{Root: tree.Path, ID: tree.ID}
		}
	}
	return binding
}

func (binding WorktreeBinding) Check() error {
	if binding.ID != "" && (binding.Root == "" || WorktreeID(binding.Root) != binding.ID) {
		return ErrWorktreeChanged
	}
	return nil
}

func ResolveWorktree(ctx context.Context, directory string) (WorktreeBinding, error) {
	root, err := Output(ctx, directory, "rev-parse", "--show-toplevel")
	if err != nil {
		return WorktreeBinding{}, err
	}
	id := WorktreeID(root)
	if id == "" {
		return WorktreeBinding{}, ErrWorktreeChanged
	}
	return WorktreeBinding{Root: filepath.Clean(root), ID: id}, nil
}

func (binding WorktreeBinding) Verify(ctx context.Context, directory string) error {
	if binding.ID == "" {
		return nil
	}
	if SameRecordedPath(binding.Root, directory) {
		return binding.Check()
	}
	probe, cancel := context.WithTimeout(ctx, SourceTimeout)
	defer cancel()
	current, err := ResolveWorktree(probe, directory)
	if err != nil {
		return err
	}
	if current.ID != binding.ID {
		return ErrWorktreeChanged
	}
	return nil
}

// Git rewrites HEAD and the index routinely. The .git entry and its
// administrative directory identify the registration across those changes.
func WorktreeID(root string) string {
	entry := filepath.Join(root, ".git")
	info, err := os.Lstat(entry)
	if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
		return ""
	}
	id, err := fileIdentity(entry)
	if err != nil {
		return ""
	}
	if info.Mode().IsRegular() {
		if info.Size() > 1<<20 {
			return ""
		}
		data, err := os.ReadFile(entry)
		if err != nil {
			return ""
		}
		admin, ok := strings.CutPrefix(strings.TrimRight(string(data), "\r\n"), "gitdir: ")
		if !ok || admin == "" {
			return ""
		}
		if !filepath.IsAbs(admin) {
			admin = filepath.Join(root, admin)
		}
		registration, err := fileIdentity(admin)
		if err != nil {
			return ""
		}
		id += "\x00" + registration
	}
	return fmt.Sprintf("worktree-%x", sha256.Sum256([]byte(CanonicalPath(root)+"\x00"+id)))[:29]
}
