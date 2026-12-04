package engine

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

func (run *activeRun) recordReplyFiles(changes []contracts.Change) {
	if len(changes) > 0 && run.replyChanges == nil {
		run.replyChanges = make(map[string]replyFileChange)
	}
	for _, change := range changes {
		known := len(change.Hunks) > 0
		file, recorded := run.replyChanges[change.Path]
		if !recorded {
			file.before = change.OldContent
			file.existed = change.Status != "added"
			file.hasDiff = known
		} else {
			file.hasDiff = file.hasDiff && known
		}
		file.after = change.NewContent
		file.exists = change.Status != "deleted"
		run.replyChanges[change.Path] = file
	}
}

func summarizeReplyFiles(files map[string]replyFileChange) []contracts.ReplyFileChange {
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

// The correction's user row owns the pending summary until its run settles.
// User rows never display file cards.
func startReplyFileChanges(summary []contracts.ReplyFileChange) map[string]replyFileChange {
	if len(summary) == 0 {
		return nil
	}
	files := make(map[string]replyFileChange, len(summary))
	for _, file := range summary {
		files[file.Path] = replyFileChange{
			before: file.Before, after: file.After, hasDiff: file.HasDiff,
			existed: file.Status != "added", exists: file.Status != "deleted",
		}
	}
	return files
}

func (e *Engine) setReplyFileChangesLocked(sessionID, messageID string, files []contracts.ReplyFileChange) {
	for i := range e.state.Messages[sessionID] {
		message := &e.state.Messages[sessionID][i]
		if message.ID == messageID {
			message.FileChanges = files
			return
		}
	}
}
