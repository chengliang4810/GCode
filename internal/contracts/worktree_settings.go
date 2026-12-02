package contracts

import (
	"errors"
	"regexp"
)

const DefaultWorktreeBranchPrefix = "feat"

var worktreeBranchPrefixPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_-]*(/[A-Za-z0-9_-]+)*$`)

func ValidateWorktreeBranchPrefix(prefix string) error {
	if prefix == "" || worktreeBranchPrefixPattern.MatchString(prefix) {
		return nil
	}
	return errors.New("invalid worktree branch prefix")
}

func (g GeneralSettings) WorktreeBranchName(shortID string) string {
	prefix := g.WorktreeBranchPrefix
	if prefix == "" {
		prefix = DefaultWorktreeBranchPrefix
	}
	return prefix + "/" + shortID
}
