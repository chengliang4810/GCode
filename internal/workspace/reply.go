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
		change.Additions, change.Deletions, _ = fileDiff(file)
		summary = append(summary, change)
	}
	slices.SortFunc(summary, func(a, b contracts.ReplyFileChange) int {
		return strings.Compare(a.Path, b.Path)
	})
	return summary
}
