package workbench

import (
	"gcode/internal/contracts"
	"testing"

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
	var sent []contracts.Command
	s.Dispatch = func(command contracts.Command, _ func(error) bool) { sent = append(sent, command) }
	s.SwitchSession("second")
	if len(sent) != 1 || sent[0].Kind != "file.save" || sent[0].Text != "edited before switching" {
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
	var sent []contracts.Command
	s.Dispatch = func(command contracts.Command, _ func(error) bool) { sent = append(sent, command) }
	s.FlushAutosaves()
	if len(sent) != 1 || sent[0].Kind != "file.save" || sent[0].ID != id || sent[0].Text != "edited before close" {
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
	var sent []contracts.Command
	s.Dispatch = func(command contracts.Command, _ func(error) bool) { sent = append(sent, command) }
	s.SwitchSession("left")
	s.OpenFile(id)
	s.documents[id].editor.Buffer.Set("edited in the left scope")
	s.SwitchSession("shown")
	sent = nil
	s.FlushAutosaves()
	if len(sent) != 1 || sent[0].Kind != "file.save" || sent[0].ID != id || sent[0].Text != "edited in the left scope" {
		t.Fatalf("flush skipped the scope the workspace left: %+v", sent)
	}
	if len(s.PendingAutosaves()) != 1 {
		t.Fatalf("shutdown lost the left scope's edit: %+v", s.PendingAutosaves())
	}
}
