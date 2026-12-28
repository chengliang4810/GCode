package workbench

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/storage"
)

// FileEdit freezes the editor and its outstanding write before the window
// stops dispatching results. The shutdown worker never reads a live buffer.
type FileEdit struct {
	project, path string
	branch        string
	text          string
	command       contracts.ChangeFile
	submitted     string
	inFlight      bool
	write         bool
}

func (s *State) FileEditsOnClose() []FileEdit {
	var drafts FileDrafts
	drafts = slices.AppendSeq(drafts, maps.Values(s.documents))
	for _, id := range slices.Sorted(maps.Keys(s.scopes)) {
		if id != s.scopeID {
			drafts = slices.AppendSeq(drafts, maps.Values(s.scopes[id].documents))
		}
	}
	return drafts.freezeEdits(s.snapshot.Settings.Files.Autosave)
}

// A detached pane already flushed with its own project's autosave setting.
// Only settle those requests. The current project cannot opt it into saves.
func (drafts FileDrafts) FileEditsOnClose() []FileEdit {
	return drafts.freezeEdits(false)
}

func (drafts FileDrafts) freezeEdits(autosave bool) []FileEdit {
	var edits []FileEdit
	for _, d := range drafts {
		if !d.modified() {
			continue
		}
		edit := FileEdit{project: d.file.ProjectID, path: d.file.Path, branch: d.file.DocumentBranch, text: d.fileText()}
		if d.saving == nil && !d.deleted && (edit.text == d.file.Content || d.conflict != nil && d.conflict.Content == edit.text) {
			continue
		}
		edit.command = d.saveCommand(edit.text)
		if save := d.saving; save != nil {
			edit.inFlight, edit.submitted = true, save.text
			if !autosave {
				edit.command.Text = save.text
				if save.next != nil {
					edit.command.Text = save.next.text
				}
			}
		}
		edit.write = (autosave || edit.inFlight) && !d.file.ReadOnly && !d.checkingFile &&
			d.conflict == nil && d.file.DocumentID != ""
		edits = append(edits, edit)
	}
	return edits
}

// SettleFileEdits runs after the command worker stops. Only a projection of
// this document's exact submitted bytes can advance the expected version.
func SettleFileEdits(ctx context.Context, service contracts.Service, edits []FileEdit, dataDirectory string, remote bool) error {
	var snapshot contracts.Snapshot
	var readErr error
	if slices.ContainsFunc(edits, func(e FileEdit) bool { return e.write && e.inFlight }) {
		snapshot, readErr = service.Snapshot(ctx)
	}
	var failures []error
	saved := make(map[string]string)
	for _, edit := range edits {
		if !edit.write {
			continue
		}
		if text, ok := saved[edit.command.DocumentID]; ok && text == edit.command.Text {
			continue
		}
		if err := edit.commit(ctx, service, snapshot, readErr); err != nil {
			failures = append(failures, fmt.Errorf("save %s: %w", edit.path, err))
		} else {
			saved[edit.command.DocumentID] = edit.command.Text
		}
	}
	for _, edit := range edits {
		if text, ok := saved[edit.command.DocumentID]; ok && text == edit.text {
			continue
		}
		if err := edit.recover(dataDirectory, remote); err != nil {
			failures = append(failures, fmt.Errorf("preserve draft %s: %w", edit.path, err))
		}
	}
	return errors.Join(failures...)
}

func (edit FileEdit) commit(ctx context.Context, service contracts.Service, snapshot contracts.Snapshot, readErr error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if edit.inFlight {
		if readErr != nil {
			return readErr
		}
		i := slices.IndexFunc(snapshot.Files, func(f contracts.File) bool {
			return f.ProjectID == edit.project && f.DocumentID == edit.command.DocumentID && f.Loaded
		})
		if i < 0 {
			return errors.New("open document no longer available")
		}
		f := snapshot.Files[i]
		if f.Content == edit.submitted && f.Version == contracts.FileVersion([]byte(edit.submitted)) {
			if edit.command.Text == edit.submitted {
				return nil
			}
			edit.command.Version = f.Version
		} else if f.Version != edit.command.Version {
			return errors.New("document changed during save")
		}
	}
	return edit.command.Apply(ctx, service)
}

func (edit FileEdit) recover(dataDirectory string, remote bool) error {
	if dataDirectory == "" {
		return errors.New("file recovery directory unavailable")
	}
	data, err := os.OpenRoot(dataDirectory)
	if err != nil {
		return err
	}
	defer data.Close()
	source := "local"
	if remote {
		source = "remote"
	}
	dir := filepath.Join("file-recovery", source)
	if err := data.MkdirAll(dir, 0700); err != nil {
		return err
	}
	root, err := data.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	draft := struct {
		ProjectID string `json:"projectId"`
		Branch    string `json:"branch"`
		Path      string `json:"path"`
		Version   uint64 `json:"version"`
		Text      string `json:"text"`
	}{edit.project, edit.branch, edit.path, edit.command.Version, edit.text}
	// Never use host-supplied path components on this machine. Identical
	// drafts share one entry, independent edits in other panes stay distinct.
	key := sha256.New()
	fmt.Fprintf(key, "%s\x00%s\x00%s\x00%s", edit.project, edit.branch, edit.path, edit.text)
	return storage.WriteJSONRoot(root, fmt.Sprintf("%x.json", key.Sum(nil)), draft)
}
