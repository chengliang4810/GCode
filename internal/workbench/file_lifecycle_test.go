package workbench

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/remote"
	"gcode/internal/storage"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestFileRenameRejectsExternallyRemovedOpenDestination(t *testing.T) {
	for _, directory := range []bool{false, true} {
		t.Run(fmt.Sprint("directory=", directory), func(t *testing.T) {
			s, core, snap := testWorkspace(t)
			p := snap.Projects[0]
			from, to, source, name := "internal/layout.go", "internal/theme.go", "internal/layout.go", "theme.go"
			if directory {
				to, source, name = "cmd/app/main.go", "internal", "cmd"
			}
			a, b := p.ID+":"+from, p.ID+":"+to
			s.OpenFile(a)
			s.OpenFile(b)
			left, right := s.documents[a], s.documents[b]
			left.editor.Buffer.Set("source")
			right.editor.Buffer.Set("target")
			if err := os.Remove(filepath.Join(p.Path, to)); err != nil {
				t.Fatal(err)
			}
			if directory {
				for _, dir := range []string{"cmd/app", "cmd"} {
					if err := os.Remove(filepath.Join(p.Path, dir)); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := (contracts.RefreshProjectFiles{ID: p.ID}).Apply(t.Context(), core); err != nil {
				t.Fatal(err)
			}
			s.Update(projectSnapshot(t, core))
			move := contracts.ChangeFile{Action: contracts.FileRename, ID: p.ID + ":" + source, Name: name}
			if err := move.Apply(t.Context(), core); err == nil {
				t.Error("host accepted a destination still owned by an open editor")
			}
			s.Update(projectSnapshot(t, core))
			if _, err := os.Stat(filepath.Join(p.Path, from)); err != nil {
				t.Errorf("original moved before destination validation: %v", err)
			}
			if s.documents[a] != left || s.documents[b] != right || left.fileText() != "source" || right.fileText() != "target" ||
				left.editor.ReadOnly || right.editor.ReadOnly || len(s.ModifiedFiles()) != 2 {
				t.Fatal("rename lost an editable draft")
			}
		})
	}
}

func TestFileSaveRebindsAfterHostRestartOnlyAtOriginalVersion(t *testing.T) {
	s, first, snap := testWorkspace(t)
	p := snap.Projects[0]
	a, b := p.ID+":internal/layout.go", p.ID+":internal/theme.go"
	s.OpenFile(a)
	s.OpenFile(b)
	left, right := s.documents[a], s.documents[b]
	old := left.file.DocumentID
	left.editor.Buffer.Set("preserved local draft")
	right.editor.Buffer.Set("conflicting draft")
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.Path, "internal/theme.go"), []byte("external D"), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(storage.Options{Directory: snap.Runtime.DataDirectory})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	second, err := host.Open(host.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	projectSnapshot(t, second)
	devices, err := remote.OpenDevices(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	code, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := devices.Pair(code, "editor")
	if err != nil {
		t.Fatal(err)
	}
	handler, err := (remote.Server{Core: second, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	client, err := remote.NewClient(server.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	s.backend = client
	reconnected, err := client.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if reconnected.FileEpoch == "" || reconnected.FileEpoch == snap.FileEpoch || !reconnected.Runtime.Remote {
		t.Fatal("remote projection did not identify the restarted host")
	}
	s.Update(reconnected)
	if left.file.DocumentID == old || left.file.DocumentID == "" || left.fileText() != "preserved local draft" || left.editor.ReadOnly {
		t.Fatalf("restart did not reopen and rebind unmodified file: %+v", left.file)
	}
	if right.conflict == nil || right.conflict.Content != "external D" || right.fileText() != "conflicting draft" {
		t.Fatal("host restart did not protect the draft against an external change")
	}
	s.save(a)
	s.save(b)
	for file, want := range map[string]string{"layout.go": "preserved local draft", "theme.go": "external D"} {
		if got, err := os.ReadFile(filepath.Join(p.Path, "internal", file)); err != nil || string(got) != want {
			t.Fatalf("%s = %q, %v", file, got, err)
		}
	}
}

func TestReopenFileTabsBeforeInitialIndex(t *testing.T) {
	_, core, snapshot := testWorkspace(t)
	start := snapshot
	start.Projects = slices.Clone(snapshot.Projects)
	start.Projects[0].FilesState = contracts.LoadLoading
	start.Files = nil
	s := leafState(t, core, start, "pane")
	prefix := start.Projects[0].ID + ":internal/"
	tabs := []TabRef{{"file", prefix + "theme.go"}, {"file", prefix + "missing.go"}, {"file", prefix + "layout.go"}}
	s.Reopen(tabs, 2)
	if got, active := s.Tabs(); !slices.Equal(got, tabs) || active != 2 {
		t.Fatalf("unindexed tabs lost before scan: %v, active=%d", got, active)
	}
	s.Update(snapshot)
	if got, active := s.Tabs(); !slices.Equal(got, []TabRef{tabs[0], tabs[2]}) || active != 1 || s.documents[tabs[2].ID].loading {
		t.Fatalf("scan completion lost selection or loaded tab: %v, active=%d", got, active)
	}
}

func TestReopenFileTabsKeepsOrderAndSelectionDuringReads(t *testing.T) {
	_, core, snapshot := testWorkspace(t)
	prefix := snapshot.Projects[0].ID + ":internal/"
	a, b := prefix+"layout.go", prefix+"theme.go"
	tabs := []TabRef{{"file", a}, {"file", b}, {"changes", "changes"}}
	for _, loaded := range []string{"", a, b, "both"} {
		for _, reverse := range []bool{true, false} {
			for _, change := range []bool{false, true} {
				t.Run(fmt.Sprintf("loaded=%s/reverse=%t/select=%t", loaded, reverse, change), func(t *testing.T) {
					start := snapshot
					start.Files = slices.Clone(snapshot.Files)
					for i, f := range start.Files {
						if (f.ID == a || f.ID == b) && loaded != "both" && loaded != f.ID {
							start.Files[i] = contracts.File{ID: f.ID, ProjectID: f.ProjectID, Name: f.Name, Path: f.Path, Kind: f.Kind}
						}
					}
					s := leafState(t, core, start, "restored")
					var reads []string
					s.Dispatch = func(op contracts.Operation, _ func(error) bool) {
						cmd := op.(contracts.ChangeFile)
						if cmd.Action != contracts.FileOpen {
							t.Fatalf("unexpected operation %+v", cmd)
						}
						reads = append(reads, cmd.ID)
					}
					s.Reopen(tabs, 0)
					assertLayout := func(want int) {
						t.Helper()
						got, active := s.Tabs()
						if !slices.Equal(got, tabs) || active != want {
							t.Fatalf("layout = %v, active = %d, want %v, %d", got, active, tabs, want)
						}
					}
					assertLayout(0)
					stolen, writes := 0, 0
					s.OnOpenSurface = func() { stolen++ }
					s.OnTabsChanged = func() { writes++ }
					want := 0
					if change {
						want = 2
						s.selectTab(want)
					}
					if reverse {
						slices.Reverse(reads)
					}
					for _, id := range reads {
						next := start
						next.Files = slices.Clone(start.Files)
						for i, f := range snapshot.Files {
							if f.ID == id {
								next.Files[i] = f
							}
						}
						s.Update(next)
						assertLayout(want)
						start = next
					}
					for _, id := range []string{a, b} {
						if d := s.documents[id]; d == nil || !d.file.Loaded || d.editor.Buffer.String() == "" || d.modified() {
							t.Fatalf("missing loaded document %s", id)
						}
					}
					if stolen != 0 || change && writes != 1 || !change && writes != 0 {
						t.Fatalf("readback activated pane %d times, wrote layout %d times", stolen, writes)
					}
					saved, active := s.Tabs()
					again := leafState(t, core, snapshot, "recreated")
					again.Reopen(saved, active)
					if got, picked := again.Tabs(); !slices.Equal(got, tabs) || picked != want {
						t.Fatalf("persisted layout = %v, active = %d", got, picked)
					}
				})
			}
		}
	}
}

func TestReopenFileReadDoesNotRecreateClosedTabOrReplaceDraft(t *testing.T) {
	s, core, snapshot := testWorkspace(t)
	id := openableFile(snapshot).ID
	s.OpenFile(id)
	s.documents[id].editor.Buffer.Set("manual draft")
	drafts := s.TakeFileDrafts()
	cold := snapshot
	cold.Files = slices.Clone(snapshot.Files)
	for i := range cold.Files {
		cold.Files[i].Loaded, cold.Files[i].Content, cold.Files[i].Version = false, "", 0
	}
	restored := leafState(t, core, cold, "draft")
	closed := leafState(t, core, cold, "closed")
	for _, state := range []*State{restored, closed} {
		state.Dispatch = func(contracts.Operation, func(error) bool) {}
		state.Reopen([]TabRef{{"file", id}}, 0)
	}
	closed.CloseActive()
	restored.RestoreFileDrafts(drafts)
	closed.Update(snapshot)
	restored.Update(snapshot)
	if closed.TabCount() != 0 || len(closed.documents) != 0 {
		t.Fatal("a late read recreated a closed file")
	}
	d := restored.documents[id]
	if d != drafts[0] || d.conflict != nil || !d.modified() || d.fileText() != "manual draft" {
		t.Fatal("restoring a pending tab replaced the draft or its accepted baseline")
	}
}

func TestReopenFileFailedReadOnlyDropsItsOriginalTab(t *testing.T) {
	_, core, snap := testWorkspace(t)
	id := openableFile(snap).ID
	cold := snap
	cold.Files = []contracts.File{{ID: id, Name: "main.go", Kind: "file"}}
	s := leafState(t, core, cold, "waiting")
	var finish func(error) bool
	s.Dispatch = func(_ contracts.Operation, done func(error) bool) { finish = done }
	s.Reopen([]TabRef{{"file", id}, {"changes", "changes"}}, 0)
	s.SwitchSession("shown")
	s.Update(snap)
	s.OpenFile(id)
	if finish == nil {
		t.Fatal("missing read completion")
	}
	finish(errors.New("late failure"))
	if got, _ := s.ScopeTabs(""); len(got) != 2 || s.activeFile() != id {
		t.Fatalf("an obsolete failure removed a loaded editor: %v", got)
	}

	failed := leafState(t, core, cold, "failed")
	failed.Dispatch = s.Dispatch
	failed.Reopen([]TabRef{{"file", id}, {"changes", "changes"}}, 1)
	failed.SwitchSession("another")
	failed.OpenSurface("files")
	finish(errors.New("read failed"))
	if got, active := failed.ScopeTabs(""); !slices.Equal(got, []TabRef{{"changes", "changes"}}) || active != 0 || failed.ActiveKind() != "files" {
		t.Fatalf("failed background read left a blank tab or changed the shown scope: %v, %d", got, active)
	}
}

func TestFileRenameFollowsDocumentAcrossLeavesAndScopes(t *testing.T) {
	tree, core, snapshot := testWorkspace(t)
	project := snapshot.Projects[0]
	prefix := project.ID + ":"
	old := prefix + "internal/layout.go"
	tree.ProjectID = project.ID
	leaf := leafState(t, core, snapshot, "leaf")
	tree.SwitchSession("editing")
	tree.OpenFile(old)
	leaf.OpenFile(old)
	draft, other := tree.documents[old], leaf.documents[old]
	draft.editor.Buffer.Set("first draft")
	other.editor.Buffer.Set("second draft")
	tree.SwitchSession("tree")
	rename := func(id, name string) {
		t.Helper()
		tree.requestFileAction("rename", id, "files")
		tree.fileActionName.Set(name)
		tree.performFileAction()
		if err := tree.fileActionError.Peek(); err != "" {
			t.Fatal(err)
		}
		snap := projectSnapshot(t, core)
		tree.Update(snap)
		leaf.Update(snap)
	}
	rename(old, "renamed.go")
	first := prefix + "internal/renamed.go"
	if leaf.documents[first] != other || leaf.documents[old] != nil || other.deleted || other.editor.ReadOnly {
		t.Fatal("file rename detached the other pane's editable draft")
	}
	rename(prefix+"internal", "moved")
	id := prefix + "moved/renamed.go"
	if tabs, _ := tree.ScopeTabs("editing"); !slices.Equal(tabs, []TabRef{{"file", id}}) {
		t.Fatalf("background layout still points to the previous path: %v", tabs)
	}
	tree.SwitchSession("editing")
	for state, d := range map[*State]*document{tree: draft, leaf: other} {
		if state.documents[id] != d || state.activeFile() != id || d.editor.Label != "renamed.go" || d.file.ParentID != prefix+"moved" ||
			d.file.Path != "moved/renamed.go" || d.deleted || d.editor.ReadOnly || !d.modified() || d.conflict != nil {
			t.Fatalf("wrong document after directory rename: %+v, active %s", d.file, state.activeFile())
		}
	}
	if draft.fileText() != "first draft" || other.fileText() != "second draft" {
		t.Fatal("rename merged independent drafts")
	}
	draft.editor.Buffer.Set("continued at new path")
	tree.save(id)
	if draft.modified() || draft.saveError != "" {
		t.Fatalf("save after rename failed: %s", draft.saveError)
	}
	tree.CloseActive()
	tree.OpenFile(id)
	data, err := os.ReadFile(filepath.Join(project.Path, "moved", "renamed.go"))
	if err != nil || string(data) != "continued at new path" || tree.documents[id].fileText() != string(data) {
		t.Fatalf("reopen at renamed path: %q %v", data, err)
	}
	leaf.Update(projectSnapshot(t, core))
	if other.conflict == nil || other.fileText() != "second draft" {
		t.Fatal("another pane's save was mistaken for this pane's save")
	}
}

func TestFileRenameCancelAndFailureKeepEditableDraft(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	id := snapshot.Projects[0].ID + ":internal/layout.go"
	s.ProjectID = snapshot.Projects[0].ID
	s.OpenFile(id)
	d := s.documents[id]
	d.editor.Buffer.Set("keep draft")
	s.requestFileAction("rename", id, "files")
	s.fileActionName.Set("unused.go")
	s.fileActionOpen.Set(false)
	s.requestFileAction("rename", id, "files")
	s.fileActionName.Set("theme.go")
	s.performFileAction()
	if s.fileActionError.Peek() == "" || !s.fileActionOpen.Peek() || s.documents[id] != d || d.fileText() != "keep draft" || !d.modified() || d.deleted || d.editor.ReadOnly {
		t.Fatal("cancel or failed rename changed the draft")
	}
	s.save(id)
	if d.modified() || d.saveError != "" {
		t.Fatal("failed rename prevented saving under the old name")
	}
}

func TestFileRenameQueuedSaveFollowsLinkedDocumentWhenOldPathIsReused(t *testing.T) {
	s, core, snapshot := testWorkspace(t)
	f := openableFile(snapshot)
	session := snapshot.Sessions[0]
	s.SwitchSession(session.ID)
	if err := s.OpenLink(session.ID, f.Path); err != nil {
		t.Fatal(err)
	}
	d := s.documents[f.ID]
	original := d.file.DocumentID
	d.editor.Buffer.Set("queued draft")
	var save contracts.Operation
	var finish func(error) bool
	s.Dispatch = func(op contracts.Operation, done func(error) bool) { save, finish = op, done }
	s.save(f.ID)
	for _, op := range []contracts.ChangeFile{
		{Action: contracts.FileRename, ID: f.ID, Name: "renamed.go"},
		{Action: contracts.FileCreate, ProjectID: f.ProjectID, Path: f.Path, Text: f.Content},
	} {
		if err := core.ChangeFile(t.Context(), op); err != nil {
			t.Fatal(err)
		}
		projectSnapshot(t, core)
	}
	if err := save.Apply(t.Context(), core); err != nil {
		t.Fatal(err)
	}
	finish(nil)
	s.Update(projectSnapshot(t, core))
	oldPath := filepath.Join(snapshot.Projects[0].Path, f.Path)
	newPath := filepath.Join(filepath.Dir(oldPath), "renamed.go")
	for path, want := range map[string]string{oldPath: f.Content, newPath: "queued draft"} {
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Fatalf("read %s = %q, %v, want %q", path, got, err, want)
		}
	}
	if d.modified() || s.documents[s.activeFile()] != d || d.file.Name != "renamed.go" || !sameHostPath(filepath.ToSlash(newPath), d.absolutePath) ||
		d.deleted || d.editor.ReadOnly || d.file.ReadOnly || d.file.DocumentID != original || d.checkingFile {
		t.Fatalf("linked draft did not follow the host move: %+v, absolute=%s", d.file, d.absolutePath)
	}
}

func TestFileRenameDoesNotOverwriteAnOpenDeletedDraft(t *testing.T) {
	s, core, snap := testWorkspace(t)
	s.ProjectID = snap.Projects[0].ID
	from, to := s.ProjectID+":internal/layout.go", s.ProjectID+":internal/theme.go"
	s.OpenFile(from)
	s.OpenFile(to)
	source, deleted := s.documents[from], s.documents[to]
	source.editor.Buffer.Set("moved")
	deleted.editor.Buffer.Set("archived")
	s.requestFileAction("delete", to, "files")
	s.performFileAction()
	s.Update(projectSnapshot(t, core))
	s.requestFileAction("rename", from, "files")
	s.fileActionName.Set("theme.go")
	s.performFileAction()
	s.Update(projectSnapshot(t, core))
	if s.documents[to] != source || s.documents[s.activeFile()] != deleted || !deleted.deleted || !deleted.editor.ReadOnly ||
		deleted.fileText() != "archived" || len(s.ModifiedFiles()) != 2 || source.fileText() != "moved" || source.editor.ReadOnly {
		t.Fatal("renaming into a deleted path reused or dropped one of the two drafts")
	}
}

func TestFileSaveUnconfirmedAndFailedBackgroundEditsStayPending(t *testing.T) {
	s, _, snap := testWorkspace(t)
	id := openableFile(snap).ID
	s.snapshot.Settings.Files.Autosave = true
	s.OpenFile(id)
	d := s.documents[id]
	d.editor.Buffer.Set("draft")
	var finish func(error) bool
	s.Dispatch = func(_ contracts.Operation, done func(error) bool) { finish = done }
	s.SwitchSession("other")
	if finish == nil {
		t.Fatal("missing autosave result callback")
	}
	finish(errors.New("disk full"))
	if got := s.PendingAutosaves(); len(got) != 1 || got[0].Text != "draft" || !d.modified() || d.saveError != "disk full" || s.Error != "" {
		t.Fatalf("failed background save did not retain the local edit and its error: %+v", got)
	}
}

func TestFileSaveAfterSuccessDoesNotWaitForSkippedSessionProjection(t *testing.T) {
	s, core, snap := testWorkspace(t)
	id := openableFile(snap).ID
	s.OpenFile(id)
	d := s.documents[id]
	d.editor.Buffer.Set("B")
	s.Dispatch = func(op contracts.Operation, done func(error) bool) {
		if err := op.Apply(t.Context(), core); err != nil {
			t.Fatal(err)
		}
		done(nil)
	}
	s.save(id)
	s.SwitchSession("other")
	s.SwitchSession("")
	d.editor.Buffer.Set("C")
	s.Dispatch = nil
	s.save(id)
	data, err := os.ReadFile(filepath.Join(snap.Projects[0].Path, d.file.Path))
	if err != nil || string(data) != "C" || d.modified() || d.conflict != nil {
		t.Fatalf("a successful save without a matching session projection blocked the next edit: disk=%q err=%v", data, err)
	}
}

func TestFileSaveQueuedEditsFollowBufferToAnotherPane(t *testing.T) {
	for _, first := range []string{"projection", "command"} {
		t.Run(first, func(t *testing.T) {
			testQueuedSaveAfterTransfer(t, first)
		})
	}
}

func testQueuedSaveAfterTransfer(t *testing.T, first string) {
	t.Helper()
	s, core, snapshot := testWorkspace(t)
	other := leafState(t, core, snapshot, "destination")
	f := openableFile(snapshot)
	s.OpenFile(f.ID)
	d := s.documents[f.ID]
	d.editor.Buffer.Set("B")
	var submitted []contracts.ChangeFile
	var finish []func(error) bool
	dispatch := func(op contracts.Operation, done func(error) bool) {
		submitted = append(submitted, op.(contracts.ChangeFile))
		finish = append(finish, done)
	}
	s.Dispatch, other.Dispatch = dispatch, dispatch
	s.save(f.ID)
	if _, ok := s.TransferTab(other, "file", f.ID); !ok {
		t.Fatal("move failed")
	}
	d.editor.Buffer.Set("C")
	other.save(f.ID)
	d.editor.Buffer.Set("D")
	if len(submitted) != 1 {
		t.Fatal("submitted C against the stale version of A")
	}
	if err := submitted[0].Apply(t.Context(), core); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if first == "command" {
		finish[0](nil)
	}
	other.Update(projectSnapshot(t, core))
	if len(submitted) != 2 || submitted[1].Text != "C" || submitted[1].Version != contracts.FileVersion([]byte("B")) {
		t.Fatalf("queued save did not retain C or use B as its baseline: %+v", submitted)
	}
	if first == "projection" {
		finish[0](nil)
	}
	if err := submitted[1].Apply(t.Context(), core); err != nil {
		t.Fatal(err)
	}
	finish[1](nil)
	other.Update(projectSnapshot(t, core))
	if d.fileText() != "D" || d.file.Content != "C" || d.conflict != nil || !d.modified() || s.TabCount() != 0 {
		t.Fatal("queued save acknowledged subsequent input or reactivated the previous owner")
	}
}

func TestFileSaveReadbackBindsSubmittedBuffer(t *testing.T) {
	for _, before := range []bool{false, true} {
		t.Run(fmt.Sprintf("snapshot-first=%t", before), func(t *testing.T) {
			s, core, snapshot := testWorkspace(t)
			file := openableFile(snapshot)
			if err := core.ChangeFile(t.Context(), contracts.ChangeFile{Action: contracts.FileSave, ID: file.ID, Version: file.Version, Text: "A\r\nx\ny\rz"}); err != nil {
				t.Fatal(err)
			}
			s.Update(projectSnapshot(t, core))
			s.OpenFile(file.ID)
			d := s.documents[file.ID]
			d.editor.Buffer.Edit(editor.Edit{Start: 0, End: 1, Text: "B"})
			var done func(error) bool
			s.Dispatch = func(op contracts.Operation, finish func(error) bool) {
				if err := op.Apply(t.Context(), core); err != nil {
					t.Fatal(err)
				}
				done = finish
			}
			d.closeAfterSave = true
			d.afterClose = func() { t.Fatal("readback closed a newer draft") }
			s.save(file.ID)
			s.Dispatch = nil
			d.editor.Buffer.Edit(editor.Edit{Start: 0, End: 1, Text: "C"})
			if !before {
				done(nil)
			}
			s.Update(projectSnapshot(t, core))
			if before {
				done(nil)
			}
			if s.documents[file.ID] != d || d.closeAfterSave || d.afterClose != nil || d.conflict != nil || !d.modified() || d.fileText() != "C\r\nx\ny\rz" ||
				d.file.Content != "B\r\nx\ny\rz" || d.file.Version != contracts.FileVersion([]byte(d.file.Content)) {
				t.Fatalf("readback failed to advance only the saved baseline: file=%+v, conflict=%v", d.file, d.conflict)
			}
			if !d.editor.Buffer.Undo() || d.modified() || !d.editor.Buffer.Redo() || !d.modified() {
				t.Fatal("undo/redo did not recognize the submitted mixed-ending snapshot")
			}
			s.save(file.ID)
			data, err := os.ReadFile(filepath.Join(snapshot.Projects[0].Path, file.Path))
			if err != nil || string(data) != "C\r\nx\ny\rz" || d.modified() || d.saveError != "" {
				t.Fatalf("second save: %q, %v, %s", data, err, d.saveError)
			}
			d.editor.Buffer.Set("unsaved")
			if err := core.ChangeFile(t.Context(), contracts.ChangeFile{Action: contracts.FileSave, ID: file.ID, Version: d.file.Version, Text: "external D"}); err != nil {
				t.Fatal(err)
			}
			s.Update(projectSnapshot(t, core))
			if d.conflict == nil || d.conflict.Content != "external D" || d.fileText() != "unsaved" {
				t.Fatal("external write was accepted as a save")
			}
		})
	}
}

func TestFileSaveOffscreenConfirmationAndShutdown(t *testing.T) {
	s, core, snapshot := testWorkspace(t)
	id := openableFile(snapshot).ID
	s.snapshot.Settings.Files.Autosave = true
	s.SwitchSession("left")
	s.OpenFile(id)
	d := s.documents[id]
	d.editor.Buffer.Set("B")
	var submitted contracts.Operation
	var done func(error) bool
	s.Dispatch = func(op contracts.Operation, finish func(error) bool) {
		submitted, done = op, finish
	}
	s.SwitchSession("right")
	if pending := s.PendingAutosaves(); len(pending) != 1 || pending[0].Text != "B" {
		t.Fatalf("shutdown dropped an unconfirmed edit: %+v", pending)
	}
	if err := submitted.Apply(t.Context(), core); err != nil {
		t.Fatal(err)
	}
	if done == nil {
		t.Fatal("switch did not bind completion to the hidden document")
	}
	done(nil)
	if pending := s.PendingAutosaves(); len(pending) != 0 {
		t.Fatalf("shutdown replayed a successful background save before refresh: %+v", pending)
	}
	updated := projectSnapshot(t, core)
	updated.Settings.Files.Autosave = true
	s.Update(updated)
	if d.modified() || d.file.Content != "B" || len(s.PendingAutosaves()) != 0 || s.TabCount() != 0 {
		t.Fatal("background acknowledgement failed or changed the visible workspace")
	}
}

func TestReopenFileReadMountsEditorWithoutReactivatingPane(t *testing.T) {
	_, core, snapshot := testWorkspace(t)
	f := openableFile(snapshot)
	cold := snapshot
	cold.Files = []contracts.File{{ID: f.ID, Path: f.Path, Name: f.Name, Kind: "file", ProjectID: f.ProjectID}}
	s := leafState(t, core, cold, "cold")
	s.Dispatch = func(contracts.Operation, func(error) bool) {}
	s.Reopen([]TabRef{{"file", f.ID}}, 0)
	tt := ui.NewTester(s.View, 500, 400)
	s.OnOpenSurface = func() { t.Fatal("readback activated a pane") }
	s.Update(snapshot)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleTextField, f.Name); !ok {
		t.Fatalf("the restored editor did not mount: %v", tt.Texts())
	}
}
