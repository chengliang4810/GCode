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
		source := fileChange{Path: change.Path, FileDelta: contracts.FileDelta{OldContent: change.Before, NewContent: change.After}}
		s.diffs[id] = source.diff()
	}
	s.choose("reply-diff", id, path.Base(change.Path))
}

type fileChange struct {
	contracts.FileDelta
	ProjectID, Path      string
	Additions, Deletions int
	counted              bool
	synced               *editor.DiffState
}

func (s *State) changeDiff(ch *fileChange) *editor.DiffState {
	if ch == nil || ch.ContentUnavailable {
		return nil
	}
	if d := s.diffs[ch.ID]; d != nil {
		ch.refreshDiff(d)
		return d
	}
	d := ch.diff()
	ch.synced = d
	s.diffs[ch.ID] = d
	return d
}

func (ch *fileChange) diff() *editor.DiffState {
	old, next := editor.NewBuffer(ch.OldContent), editor.NewBuffer(ch.NewContent)
	language := editor.LanguageFor(ch.Path)
	old.SetLanguage(language)
	next.SetLanguage(language)
	return &editor.DiffState{Old: old, New: next, Layout: editor.DiffUnified}
}

func (ch *fileChange) refreshDiff(d *editor.DiffState) {
	if ch.synced == d {
		return
	}
	d.SetSelectedLines(editor.DiffLineRange{}, false)
	if d.Old.String() != ch.OldContent {
		d.Old.Reset(ch.OldContent)
	}
	if d.New.String() != ch.NewContent {
		d.New.Reset(ch.NewContent)
	}
	ch.synced = d
}

func (ch *fileChange) stats() (int, int) {
	if ch.ContentUnavailable {
		return 0, 0
	}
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
		key := fileKey{change.ProjectID, change.Path}
		old, ok := previous[key]
		if ok && old.FileDelta == change.FileDelta {
			change.Additions, change.Deletions, change.counted, change.synced = old.Additions, old.Deletions, old.counted, old.synced
		}
		if ok && old.ID == change.ID && !change.ContentUnavailable {
			delete(previous, key)
		}
	}
	for _, stale := range previous {
		delete(s.diffs, stale.ID)
	}
	s.changesRevision.Update(func(n uint64) uint64 { return n + 1 })
}

func sameChangeContent(a, b []contracts.Change) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].ProjectID != b[i].ProjectID || a[i].Path != b[i].Path ||
			a[i].Status != b[i].Status || a[i].ContentUnavailable != b[i].ContentUnavailable ||
			a[i].OldContent != b[i].OldContent || a[i].NewContent != b[i].NewContent {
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
		i, ok := index[key]
		if !ok {
			i = len(result)
			index[key] = i
			result = append(result, fileChange{ProjectID: ch.ProjectID, Path: ch.Path})
		}
		result[i].Record(ch)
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
