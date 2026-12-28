package workbench

import (
	"maps"
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/filepreview"
	"gcode/internal/linktarget"
	"github.com/egoist/mygo/ui/editor"
)

// Only open paths need lookup entries, even for very large project trees.
type openFileIndex struct {
	paths, documents map[string]*contracts.File
}

func (s *State) reconcileDocuments() {
	files := openFileIndex{paths: make(map[string]*contracts.File), documents: make(map[string]*contracts.File)}
	for id := range s.documents {
		files.paths[id] = nil
	}
	for owner, scope := range s.scopes {
		if owner != s.scopeID {
			for id := range scope.documents {
				files.paths[id] = nil
			}
		}
	}
	if len(files.paths) == 0 {
		return
	}
	for i := range s.snapshot.Files {
		f := &s.snapshot.Files[i]
		if _, open := files.paths[f.ID]; open {
			files.paths[f.ID] = f
		}
		if f.DocumentID != "" {
			files.documents[f.DocumentID] = f
		}
	}

	current := workspaceScope{documents: s.documents, tabs: s.tabs, recentFiles: s.recentFiles}
	after := s.reconcileFileScope(current, files, true)
	for owner, scope := range s.scopes {
		if owner != s.scopeID {
			after = append(after, s.reconcileFileScope(scope, files, false)...)
		}
	}
	// Closing a pane or dispatching another save can synchronously update the
	// workspace. Finish the current projection before running either operation.
	for _, finish := range after {
		finish()
	}
}

func (s *State) reconcileFileScope(scope workspaceScope, files openFileIndex, visible bool) []func() {
	var changed, loaded bool
	var after []func()
	var original map[string]*document
	for i, tab := range scope.tabs {
		if tab.kind != "file" {
			continue
		}
		d := scope.documents[tab.id]
		if original != nil {
			d = original[tab.id]
		}
		if d == nil {
			continue
		}
		f := files.paths[tab.id]
		restarting := d.fileEpoch != s.snapshot.FileEpoch && !d.deleted
		newBranch := f != nil && f.Loaded && !d.deleted && d.file.DocumentBranch != f.DocumentBranch
		if current := files.documents[d.file.DocumentID]; current != nil && current.ProjectID == d.file.ProjectID {
			f = current
		} else if !restarting && !newBranch && f != nil && d.file.DocumentID != "" && (d.deleted || f.DocumentID != "" && d.file.DocumentID != f.DocumentID) {
			// A deleted draft needs its own tab when another file takes its path.
			s.rekeyDocument(scope, d, d.file.DocumentID, visible)
			d.file.ID, d.linked = d.file.DocumentID, false
			scope.tabs[i].id = d.file.ID
			f, changed = nil, true
		}
		reindex := f != nil && !d.deleted && d.file.DocumentID != "" && !f.Loaded && f.DocumentID == ""
		if d.waitingIndex || restarting || reindex {
			if f == nil && s.indexLoading(d.file.ProjectID) {
				d.file.ReadOnly = true
				d.refreshStatus()
				continue
			}
			d.waitingIndex = false
			if f == nil || f.ProjectID != d.file.ProjectID || f.Path != d.file.Path || f.Kind == "directory" ||
				filepreview.Builtin(f.Name) || filepreview.External(f.Name, nil) || f.Kind == contracts.FilePreview || f.Kind == contracts.FileExternal {
				if d.loading {
					after = append(after, func() { s.dropUnreadFile(d) })
					continue
				}
				f = nil
			} else if !f.Loaded {
				d.file.ReadOnly = true
				d.refreshStatus()
				if d.readEpoch == "" || d.readEpoch != s.snapshot.FileEpoch {
					d.readEpoch = s.snapshot.FileEpoch
					after = append(after, func() { s.requestFileRead(d) })
				}
				continue
			} else {
				// Never suppress the new host's first disk version as an old
				// projection from the previous connection.
				d.fileEpoch, d.observedVersion = s.snapshot.FileEpoch, d.file.Version
				d.checkingFile = false
			}
		}
		if f == nil {
			if !d.linked {
				d.deleted, d.file.ReadOnly, d.editor.ReadOnly = true, true, true
				d.refreshStatus()
			}
			continue
		}
		if f.ID != tab.id {
			// Several moves can arrive together. Always use the original owners.
			if original == nil {
				original = maps.Clone(scope.documents)
			}
			s.rekeyDocument(scope, d, f.ID, visible)
			s.moveDocument(d, *f)
		}
		if f.ID != tab.id || f.Name != tab.title {
			scope.tabs[i] = surface{"file", f.ID, f.Name}
			changed = true
		}
		d.deleted, d.linked = false, false
		if f.Loaded {
			d.readEpoch = ""
		}
		if d.loading && f.Loaded {
			if f.Kind == contracts.FileExternal || f.Kind == contracts.FilePreview {
				after = append(after, func() {
					open := d.focus && s.activeFile() == f.ID
					if s.dropUnreadFile(d) && open {
						s.OpenFile(f.ID)
					}
				})
				continue
			}
			s.finishFileRead(d, *f)
			loaded = true
		}
		if f.Kind == "image" {
			if visible {
				s.updateDocumentImage(d, *f)
			}
		} else if next := d.reconcileText(*f); next != nil {
			after = append(after, next)
		} else if visible && d.closeAfterSave && d.saving == nil && f.Loaded && f.Version == d.file.Version {
			if d.modified() {
				d.closeAfterSave, d.afterClose = false, nil
			} else {
				after = append(after, func() {
					if s.documents[f.ID] == d {
						s.removeFile(f.ID)
					}
				})
			}
		}
		d.refreshStatus()
	}
	if visible && changed {
		s.refreshTabs()
	} else if visible && loaded {
		s.quietTabs(s.refreshTabs)
	}
	return after
}

func (s *State) indexLoading(projectID string) bool {
	for _, project := range s.snapshot.Projects {
		if project.ID == projectID {
			return project.FilesState == contracts.LoadLoading
		}
	}
	return false
}

func (s *State) requestFileRead(d *document) {
	if !d.loading {
		s.checkFileVersion(d)
		return
	}
	epoch := s.snapshot.FileEpoch
	s.commandWithResult(contracts.ChangeFile{Action: contracts.FileOpen, ID: d.file.ID}, func(err error) bool {
		return err == nil || epoch != s.snapshot.FileEpoch || !d.loading || !s.dropUnreadFile(d)
	})
}

func (s *State) finishFileRead(d *document, f contracts.File) {
	d.loading = false
	d.fileEpoch = s.snapshot.FileEpoch
	d.editor.Buffer.Reset(f.Content)
	d.file, d.observedVersion = f, f.Version
	s.applyNavigation(d)
	d.focus = d.focus && s.documents[f.ID] == d && s.activeFile() == f.ID
}

// dropUnreadFile reports whether the pending read still owns a visible tab.
func (s *State) dropUnreadFile(d *document) bool {
	id := d.file.ID
	if s.documents[id] == d {
		s.removeFile(id)
		return true
	}
	for owner, scope := range s.scopes {
		if owner == s.scopeID || scope.documents[id] != d {
			continue
		}
		delete(scope.documents, id)
		for i, tab := range scope.tabs {
			if tab.kind == "file" && tab.id == id {
				scope.tabs = slices.Delete(scope.tabs, i, i+1)
				if i < scope.active || scope.active == len(scope.tabs) {
					scope.active = max(0, scope.active-1)
				}
				break
			}
		}
		s.scopes[owner] = scope
		break
	}
	return false
}

func (s *State) updateDocumentImage(d *document, f contracts.File) {
	changed := imageResourceChanged(d.file, f) || d.image == nil && d.imageGeneration == 0
	d.file, d.conflict = f, nil
	if changed {
		d.image, d.imageError = nil, ""
		s.loadDocumentImage(d)
	}
}

func (s *State) rekeyDocument(scope workspaceScope, d *document, newID string, visible bool) {
	old := d.file.ID
	if scope.documents[old] == d {
		delete(scope.documents, old)
	}
	scope.documents[newID] = d
	for i, id := range scope.recentFiles {
		if id == old {
			scope.recentFiles[i] = newID
		}
	}
	if visible {
		if s.pendingClose.Peek() == old {
			s.pendingClose.Set(newID)
		}
		if s.imageID == old {
			s.imageID = newID
		}
		if d.autosave != nil {
			d.autosave.Stop()
			d.autosave = nil
			s.scheduleAutosave(newID)
		}
	}
}

func (s *State) moveDocument(d *document, file contracts.File) {
	if root, err := s.projectRoot(contracts.Session{ProjectID: file.ProjectID}); err == nil {
		d.absolutePath, _, _, _ = linktarget.ResolveFile(file.Path, root)
	}
	d.editor.Buffer.SetLanguage(editor.LanguageFor(file.Path))
	if !isMarkdown(file.Path) {
		d.setPreview(false)
	}
	if d.conflict != nil {
		conflict := file
		conflict.Content, conflict.Version = d.conflict.Content, d.conflict.Version
		d.conflict = &conflict
	}
}
