package workbench

import (
	"errors"
	"slices"
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestSessionWorkspaceRestoresTabsAndUnsavedEditorIndependently(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	fileID := ""
	for _, file := range snapshot.Files {
		if file.Kind == "file" && !file.ReadOnly {
			fileID = file.ID
			break
		}
	}
	s.SwitchSession("first")
	s.OpenFile(fileID)
	firstDocument := s.documents[fileID]
	firstDocument.editor.Buffer.Set("first unsaved text")
	s.fileSearch = "first search"
	s.SwitchSession("second")
	if s.TabCount() != 0 || s.fileSearch != "" {
		t.Fatal("previous conversation's workspace leaked")
	}
	s.OpenFile(fileID)
	if s.documents[fileID] == firstDocument || s.documents[fileID].editor.Buffer.String() == "first unsaved text" {
		t.Fatal("new conversation shares unsaved editor state")
	}
	s.documents[fileID].editor.Buffer.Set("second unsaved text")
	s.OpenSurface("history")
	s.SwitchSession("first")
	if s.TabCount() != 1 || s.documents[fileID] != firstDocument || s.documents[fileID].editor.Buffer.String() != "first unsaved text" || s.fileSearch != "first search" {
		t.Fatal("first conversation's workspace did not restore")
	}
	s.SwitchSession("second")
	if s.TabCount() != 2 || s.ActiveKind() != "history" || s.documents[fileID].editor.Buffer.String() != "second unsaved text" {
		t.Fatal("second conversation's workspace did not restore")
	}
}

func TestSideSessionRendererAndCentralFallback(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	id := snapshot.Sessions[0].ID
	central := ""
	s.OnOpenSession = func(id string) { central = id }
	s.OpenSession(id)
	if central != id || s.TabCount() != 0 {
		t.Fatal("missing side renderer did not use central navigation")
	}
	rendered := ""
	s.RenderSession = func(id string) { rendered = id; ui.Text("Side transcript " + id) }
	s.OpenSession(id)
	tt := ui.NewTester(s.View, 520, 600)
	if rendered != id || s.ActiveKind() != "session" || !tt.HasText("Side transcript "+id) {
		t.Fatal("native side transcript was not rendered")
	}
	if central != id {
		t.Fatal("side renderer changed central navigation")
	}
}

func TestSessionPruneRetainsUnsavedDraftButDropsCleanBuffers(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	id := ""
	for _, file := range snapshot.Files {
		if file.Kind == "file" && !file.ReadOnly {
			id = file.ID
			break
		}
	}
	s.SwitchSession("gone")
	s.OpenFile(id)
	clean := s.documents[id]
	s.SwitchSession("kept")
	s.PruneSessions(map[string]bool{"kept": true, "": true})
	if _, ok := s.scopes["gone"]; ok {
		t.Fatal("deleted clean scope retained buffers")
	}
	s.SwitchSession("draft")
	s.OpenFile(id)
	s.documents[id].editor.Buffer.Set("unsaved private draft")
	dirty := s.documents[id]
	s.SwitchSession("kept")
	s.PruneSessions(map[string]bool{"kept": true, "": true})
	if s.scopes["draft"].documents[id] != dirty || dirty == clean {
		t.Fatal("unsaved draft was discarded")
	}
}

func TestSwitchFlushesEnabledAutosaveAndShutdownCapturesPendingEdits(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	s.snapshot.Settings.Files.Autosave = true
	id := ""
	for _, file := range snapshot.Files {
		if file.Kind == "file" && !file.ReadOnly {
			id = file.ID
			break
		}
	}
	s.SwitchSession("first")
	s.OpenFile(id)
	s.documents[id].editor.Buffer.Set("edited before switching")
	var sent []contracts.ChangeFile
	s.Dispatch = func(command contracts.Operation, _ func(error) bool) {
		sent = append(sent, command.(contracts.ChangeFile))
	}
	s.SwitchSession("second")
	if len(sent) != 1 || sent[0].Action != contracts.FileSave || sent[0].Text != "edited before switching" {
		t.Fatalf("switch lost pending autosave: %+v", sent)
	}
	commands := s.PendingAutosaves()
	if len(commands) != 1 || commands[0].Text != "edited before switching" {
		t.Fatalf("shutdown omitted retained autosave: %+v", commands)
	}
	s.snapshot.Settings.Files.Autosave = false
	if len(s.PendingAutosaves()) != 0 {
		t.Fatal("disabled autosave wrote an explicit unsaved draft")
	}
}

// A leaf state about to close hands the host the edit its autosave timer has
// not written yet, the way switching conversation does, and a state that is
// already closed flushes nothing (section 9).
func TestFlushAutosavesSendsPendingEditsBeforeClose(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	s.snapshot.Settings.Files.Autosave = true
	id := openableFile(snapshot).ID
	s.OpenFile(id)
	s.documents[id].editor.Buffer.Set("edited before close")
	var sent []contracts.ChangeFile
	s.Dispatch = func(command contracts.Operation, _ func(error) bool) {
		sent = append(sent, command.(contracts.ChangeFile))
	}
	s.FlushAutosaves()
	if len(sent) != 1 || sent[0].Action != contracts.FileSave || sent[0].ID != id || sent[0].Text != "edited before close" {
		t.Fatalf("flush lost the pending edit: %+v", sent)
	}
	_ = s.Close()
	s.FlushAutosaves()
	if len(sent) != 1 {
		t.Fatalf("a closed state flushed again: %+v", sent)
	}
}

// A state about to close flushes the edits of every conversation scope it
// holds, not only the one it shows: switching conversation leaves the scopes
// it left behind with unsaved buffers (section 9).
func TestFlushAutosavesIncludesLeftConversationScopes(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	s.snapshot.Settings.Files.Autosave = true
	id := openableFile(snapshot).ID
	var sent []contracts.ChangeFile
	var finish func(error) bool
	s.Dispatch = func(command contracts.Operation, done func(error) bool) {
		finish = done
		sent = append(sent, command.(contracts.ChangeFile))
	}
	s.SwitchSession("left")
	s.OpenFile(id)
	s.documents[id].editor.Buffer.Set("edited in the left scope")
	s.SwitchSession("shown")
	s.FlushAutosaves()
	if len(sent) != 1 || finish == nil {
		t.Fatalf("flush must not replay an in-flight save: %+v", sent)
	}
	finish(errors.New("first write failed"))
	sent = nil
	s.FlushAutosaves()
	if len(sent) != 1 || sent[0].Action != contracts.FileSave || sent[0].ID != id || sent[0].Text != "edited in the left scope" {
		t.Fatalf("flush skipped the scope the workspace left: %+v", sent)
	}
	if len(s.PendingAutosaves()) != 1 {
		t.Fatalf("shutdown lost the left scope's edit: %+v", s.PendingAutosaves())
	}
}

// ScopeTabs reports the tabs and active index of the scope the workspace shows
// and of a scope it left behind; a scope it never held reports nothing
// (section 9).
func TestScopeTabsReportsShownLeftAndUnknownScopes(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	file := openableFile(snapshot)
	s.SwitchSession("first")
	s.OpenFile(file.ID)
	s.OpenSurface("changes")
	shown, shownActive := s.Tabs()
	got, active := s.ScopeTabs("first")
	if !slices.Equal(got, shown) || active != shownActive {
		t.Fatalf("shown scope tabs = %+v active %d, want %+v active %d", got, active, shown, shownActive)
	}
	s.SwitchSession("second")
	s.OpenSurface("files")
	left, leftActive := s.ScopeTabs("first")
	want := []TabRef{{Kind: "file", ID: file.ID}, {Kind: "changes", ID: "changes"}}
	if !slices.Equal(left, want) || leftActive != 1 {
		t.Fatalf("left scope tabs = %+v active %d, want %+v active 1", left, leftActive, want)
	}
	if unknown, active := s.ScopeTabs("missing"); unknown != nil || active != 0 {
		t.Fatalf("unknown scope tabs = %+v active %d, want nothing", unknown, active)
	}
}

// WithScope works on a scope the workspace left behind with its tabs and
// documents, keeps what the work did there, and puts the shown scope back as
// it was (sections 9 and 11).
func TestWithScopeWorksOnALeftScopeAndRestoresTheShownOne(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	file := openableFile(snapshot)
	s.SwitchSession("first")
	s.OpenFile(file.ID)
	firstDocument := s.documents[file.ID]
	s.SwitchSession("second")
	s.OpenSurface("changes")
	before, beforeActive := s.Tabs()
	ran := false
	s.WithScope("first", func() {
		ran = true
		if s.scopeID != "first" {
			t.Fatalf("scope inside the work = %q, want first", s.scopeID)
		}
		if !s.HoldsTab("file", file.ID) || s.documents[file.ID] != firstDocument {
			t.Fatalf("left scope tabs = %+v, want its file and document", s.tabs)
		}
		s.OpenSurface("files")
	})
	if !ran {
		t.Fatal("WithScope skipped the work")
	}
	if s.scopeID != "second" {
		t.Fatalf("scope after the work = %q, want second", s.scopeID)
	}
	if after, active := s.Tabs(); !slices.Equal(after, before) || active != beforeActive {
		t.Fatalf("shown scope changed: tabs=%+v active %d, want %+v active %d", after, active, before, beforeActive)
	}
	left, active := s.ScopeTabs("first")
	want := []TabRef{{Kind: "file", ID: file.ID}, {Kind: "files", ID: "files"}}
	if !slices.Equal(left, want) || active != 1 {
		t.Fatalf("left scope tabs = %+v active %d, want %+v active 1", left, active, want)
	}
}

// WithScope on an unknown scope works on an empty workspace and never touches
// the shown scope; one named like the shown scope just runs its work
// (sections 9 and 11).
func TestWithScopeHandlesUnknownAndShownScopes(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	file := openableFile(snapshot)
	s.SwitchSession("shown")
	s.OpenFile(file.ID)
	before, beforeActive := s.Tabs()
	s.WithScope("ghost", func() {
		if s.TabCount() != 0 {
			t.Fatalf("unknown scope tabs = %+v, want an empty workspace", s.tabs)
		}
		s.OpenSurface("changes")
	})
	if after, active := s.Tabs(); !slices.Equal(after, before) || active != beforeActive {
		t.Fatalf("an unknown scope changed the shown scope: tabs=%+v active %d", after, active)
	}
	if ghost, active := s.ScopeTabs("ghost"); !slices.Equal(ghost, []TabRef{{Kind: "changes", ID: "changes"}}) || active != 0 {
		t.Fatalf("ghost scope tabs = %+v active %d, want the changes tab", ghost, active)
	}
	ran := false
	s.WithScope("shown", func() {
		ran = true
		if s.scopeID != "shown" || !s.HoldsTab("file", file.ID) {
			t.Fatalf("shown scope inside the work = %q tabs=%+v, want its file", s.scopeID, s.tabs)
		}
	})
	if !ran {
		t.Fatal("WithScope on the shown scope skipped the work")
	}
	if after, active := s.Tabs(); !slices.Equal(after, before) || active != beforeActive {
		t.Fatalf("shown scope changed: tabs=%+v active %d, want %+v active %d", after, active, before, beforeActive)
	}
}

// WithScope puts the shown scope back even when the work panics, keeping what
// the work did in the other scope (sections 9 and 11).
func TestWithScopeRestoresTheShownScopeWhenTheWorkPanics(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	file := openableFile(snapshot)
	s.SwitchSession("first")
	s.OpenFile(file.ID)
	s.SwitchSession("second")
	s.OpenSurface("changes")
	before, beforeActive := s.Tabs()
	func() {
		defer func() {
			if recovered := recover(); recovered != "boom" {
				t.Fatalf("recovered %v, want the panic to reach the caller", recovered)
			}
		}()
		s.WithScope("first", func() {
			s.OpenSurface("files")
			panic("boom")
		})
	}()
	if s.scopeID != "second" {
		t.Fatalf("scope after the panic = %q, want second", s.scopeID)
	}
	if after, active := s.Tabs(); !slices.Equal(after, before) || active != beforeActive {
		t.Fatalf("shown scope changed after the panic: tabs=%+v active %d, want %+v active %d", after, active, before, beforeActive)
	}
	left, active := s.ScopeTabs("first")
	want := []TabRef{{Kind: "file", ID: file.ID}, {Kind: "files", ID: "files"}}
	if !slices.Equal(left, want) || active != 1 {
		t.Fatalf("left scope tabs = %+v active %d, want %+v active 1", left, active, want)
	}
}

// A closed workspace runs WithScope's work without switching scopes and
// reports no scope tabs of a scope it never held (section 9).
func TestWithScopeOnAClosedWorkspaceRunsWithoutSwitching(t *testing.T) {
	s, _, _ := testWorkspace(t)
	s.SwitchSession("first")
	s.OpenSurface("changes")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	ran := false
	s.WithScope("other", func() {
		ran = true
		if s.scopeID != "first" {
			t.Fatalf("a closed workspace switched scope to %q", s.scopeID)
		}
	})
	if !ran {
		t.Fatal("a closed workspace skipped the work")
	}
	if unknown, active := s.ScopeTabs("other"); unknown != nil || active != 0 {
		t.Fatalf("a closed workspace reported scope tabs %+v active %d for a scope it never held", unknown, active)
	}
}
