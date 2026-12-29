package workspace

import (
	"slices"
	"strings"

	"gcode/internal/contracts"
)

type ReplyChanges map[string]contracts.FileDelta

func (r *ReplyChanges) Record(changes []contracts.Change) {
	files := *r
	if len(changes) > 0 && files == nil {
		files = make(ReplyChanges)
		*r = files
	}
	for _, change := range changes {
		file := files[change.Path]
		file.Record(change)
		files[change.Path] = file
	}
}

func (files ReplyChanges) Summary() []contracts.ReplyFileChange {
	if len(files) == 0 {
		return nil
	}
	summary := make([]contracts.ReplyFileChange, 0, len(files))
	for path, file := range files {
		status := file.Status()
		if status == "" {
			continue
		}
		change := contracts.ReplyFileChange{Path: path, Status: status, HasDiff: !file.ContentUnavailable, Before: file.OldContent, After: file.NewContent}
		if change.HasDiff {
			change.Additions, change.Deletions = replyLineCounts(change.Before, change.After)
		}
		summary = append(summary, change)
	}
	slices.SortFunc(summary, func(a, b contracts.ReplyFileChange) int {
		return strings.Compare(a.Path, b.Path)
	})
	return summary
}

// Match splitDiffLines without allocating the line slices or building a hunk.
func replyLineCounts(before, after string) (additions, deletions int) {
	if before != "" {
		before = strings.TrimSuffix(before, "\n")
		deletions = strings.Count(before, "\n") + 1
	}
	if after != "" {
		after = strings.TrimSuffix(after, "\n")
		additions = strings.Count(after, "\n") + 1
	}
	if additions == 0 || deletions == 0 {
		return additions, deletions
	}

	short, long := before, after
	if len(short) > len(long) {
		short, long = long, short
	}
	// Compare long unchanged runs in blocks. Only complete lines count at either end.
	const block = 256
	prefix := 0
	for len(short)-prefix >= block && short[prefix:prefix+block] == long[prefix:prefix+block] {
		prefix += block
	}
	for prefix < len(short) && short[prefix] == long[prefix] {
		prefix++
	}
	common := strings.Count(short[:prefix], "\n")
	if prefix == len(short) && (prefix == len(long) || long[prefix] == '\n') {
		common++
		return additions - common, deletions - common
	}

	i, j := len(short), len(long)
	for i >= block && short[i-block:i] == long[j-block:j] {
		i, j = i-block, j-block
	}
	for i > 0 && short[i-1] == long[j-1] {
		i, j = i-1, j-1
	}
	common += strings.Count(short[i:], "\n")
	if i == 0 && (j == 0 || long[j-1] == '\n') {
		common++
	}
	// Repeated lines may occur in both matching ends.
	common = min(common, additions, deletions)
	return additions - common, deletions - common
}
