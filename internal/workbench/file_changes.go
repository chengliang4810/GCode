package workbench

import (
	"path"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui/editor"
)

// OpenReplyDiff shows the versions captured in a reply. Its tab remains
// independent of subsequent edits and of the workspace's cumulative diff.
func (s *State) OpenReplyDiff(messageID string, change contracts.ReplyFileChange) {
	if s.closed.Load() || !change.HasDiff {
		return
	}
	id := "reply:" + messageID + ":" + change.Path
	if s.diffs[id] == nil {
		source := fileChange{Path: change.Path, OldContent: change.Before, NewContent: change.After}
		s.diffs[id] = source.diff()
	}
	s.choose("reply-diff", id, path.Base(change.Path))
}

type fileChange struct {
	ID, ProjectID, Path    string
	OldContent, NewContent string
	Additions, Deletions   int
	counted                bool
	synced                 *editor.DiffState
}

func (ch *fileChange) diff() *editor.DiffState {
	old, next := editor.NewBuffer(ch.OldContent), editor.NewBuffer(ch.NewContent)
	language := editor.LanguageFor(ch.Path)
	old.SetLanguage(language)
	next.SetLanguage(language)
	d := &editor.DiffState{Old: old, New: next, Layout: editor.DiffUnified}
	ch.synced = d
	return d
}

func (ch *fileChange) refreshDiff(d *editor.DiffState) {
	if ch.synced == d {
		return
	}
	if d.Old.String() != ch.OldContent {
		d.Old.Reset(ch.OldContent)
	}
	if d.New.String() != ch.NewContent {
		d.New.Reset(ch.NewContent)
	}
	ch.synced = d
}

func (ch *fileChange) stats() (int, int) {
	if !ch.counted {
		d := editor.DiffState{Old: editor.NewBuffer(ch.OldContent), New: editor.NewBuffer(ch.NewContent)}
		ch.Additions, ch.Deletions = d.Stats()
		ch.counted = true
	}
	return ch.Additions, ch.Deletions
}

func (s *State) groupedChanges() []fileChange {
	if s.fileChanges != nil {
		return s.fileChanges
	}
	s.fileChanges = groupFileChanges(s.snapshot.Changes)
	return s.fileChanges
}

// The UI shows the net change across runs. Reuse work only for the exact
// aggregated pair, never one run's counts or their sum.
func (s *State) reconcileFileChanges(next []contracts.Change) {
	if s.fileChanges == nil {
		return
	}
	if sameChangeContent(s.snapshot.Changes, next) {
		return
	}
	previous := make(map[fileKey]fileChange, len(s.fileChanges))
	for _, change := range s.fileChanges {
		previous[fileKey{change.ProjectID, change.Path}] = change
	}
	s.fileChanges = groupFileChanges(next)
	for i := range s.fileChanges {
		change := &s.fileChanges[i]
		old, ok := previous[fileKey{change.ProjectID, change.Path}]
		if ok && old.OldContent == change.OldContent && old.NewContent == change.NewContent {
			change.Additions, change.Deletions, change.counted, change.synced = old.Additions, old.Deletions, old.counted, old.synced
		}
	}
}

func sameChangeContent(a, b []contracts.Change) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].ProjectID != b[i].ProjectID || a[i].Path != b[i].Path || a[i].OldContent != b[i].OldContent || a[i].NewContent != b[i].NewContent {
			return false
		}
	}
	return true
}

type fileKey struct{ project, path string }

func groupFileChanges(changes []contracts.Change) []fileChange {
	index := make(map[fileKey]int)
	result := make([]fileChange, 0)
	for _, ch := range changes {
		key := fileKey{ch.ProjectID, ch.Path}
		if i, ok := index[key]; ok {
			result[i].NewContent = ch.NewContent
			continue
		}
		index[key] = len(result)
		result = append(result, fileChange{
			ID: ch.ID, ProjectID: ch.ProjectID, Path: ch.Path,
			OldContent: ch.OldContent, NewContent: ch.NewContent,
		})
	}
	return result
}

func (s *State) fileChange(id string) *fileChange {
	changes := s.groupedChanges()
	for i := range changes {
		if changes[i].ID == id {
			return &changes[i]
		}
	}
	return nil
}
