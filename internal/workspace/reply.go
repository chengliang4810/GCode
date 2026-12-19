package workspace

import (
	"slices"
	"strings"

	"gcode/internal/contracts"
)

type replyFileChange struct {
	before, after   string
	existed, exists bool
	hasDiff         bool
}

type ReplyChanges map[string]replyFileChange

func (r *ReplyChanges) Record(changes []contracts.Change) {
	files := *r
	if len(changes) > 0 && files == nil {
		files = make(ReplyChanges)
		*r = files
	}
	for _, change := range changes {
		known := len(change.Hunks) > 0
		file, recorded := files[change.Path]
		if !recorded {
			file.before = change.OldContent
			file.existed = change.Status != "added"
			file.hasDiff = known
		} else {
			file.hasDiff = file.hasDiff && known
		}
		file.after = change.NewContent
		file.exists = change.Status != "deleted"
		files[change.Path] = file
	}
}

func (files ReplyChanges) Summary() []contracts.ReplyFileChange {
	if len(files) == 0 {
		return nil
	}
	summary := make([]contracts.ReplyFileChange, 0, len(files))
	for path, file := range files {
		if (!file.existed && !file.exists) ||
			(file.existed && file.exists && file.hasDiff && file.before == file.after) {
			continue
		}
		change := contracts.ReplyFileChange{Path: path, Status: "modified", HasDiff: file.hasDiff}
		switch {
		case !file.existed:
			change.Status = "added"
		case !file.exists:
			change.Status = "deleted"
		}
		if change.HasDiff {
			change.Before, change.After = file.before, file.after
			change.Additions, change.Deletions, _ = lineDiff(file.before, file.after)
		}
		summary = append(summary, change)
	}
	slices.SortFunc(summary, func(a, b contracts.ReplyFileChange) int {
		return strings.Compare(a.Path, b.Path)
	})
	return summary
}
