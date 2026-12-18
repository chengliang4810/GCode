package workbench

import (
	"slices"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/mock"
)

// leafState is a second workbench on the same backend snapshot, the way a
// workspace leaf gets its own State.
func leafState(t *testing.T, backend *mock.Server, snapshot contracts.Snapshot, host string) *State {
	t.Helper()
	state := New(nil, backend)
	state.Host = host
	state.Update(snapshot)
	t.Cleanup(func() { _ = state.Close() })
	return state
}

func openableFile(snapshot contracts.Snapshot) contracts.File {
	for _, file := range snapshot.Files {
		if file.Kind == "file" && !file.ReadOnly {
			return file
		}
	}
	return contracts.File{}
}

// Two workspace leaves hold their own surfaces: opening a tab, choosing the
// active one and pulling a tab out of one leaf never reaches another.
func TestLeafWorkspacesKeepTheirOwnSurfaces(t *testing.T) {
	s, backend, snapshot := testWorkspace(t)
	other := leafState(t, backend, snapshot, "leaf-b")
	file := openableFile(snapshot)
	s.OpenFile(file.ID)
	s.OpenSurface("changes")
	other.OpenSurface("history")
	other.OpenSurface("files")

	tabs, active := s.Tabs()
	if len(tabs) != 2 || tabs[active].Kind != "changes" {
		t.Fatalf("first leaf tabs = %+v active %d, want its file and its changes tab", tabs, active)
	}
	otherTabs, otherActive := other.Tabs()
	if len(otherTabs) != 2 || otherTabs[otherActive].Kind != "files" {
		t.Fatalf("second leaf tabs = %+v active %d, want its own history and files tabs", otherTabs, otherActive)
	}
	// Pulling the file tab out of the first leaf leaves the second leaf alone.
	if !s.DetachTab("file", file.ID) {
		t.Fatal("the first leaf did not hold the file tab")
	}
	if again := s.DetachTab("file", file.ID); again {
		t.Fatal("a detached tab was still there")
	}
	if tabs, _ := other.Tabs(); len(tabs) != 2 || tabs[0].Kind != "history" {
		t.Fatalf("detaching from one leaf changed another leaf: %+v", tabs)
	}
	if left, _ := s.Tabs(); len(left) != 1 || left[0].Kind != "changes" {
		t.Fatalf("the first leaf kept its detached tab: %+v", left)
	}
}

// Pulling a terminal tab out of a workspace detaches the view and never the
// host process: ending a terminal is an explicit terminal.close, not a drag.
func TestDetachTerminalTabDoesNotCloseTheProcess(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	var sent []contracts.Command
	s.Dispatch = func(command contracts.Command, _ func(error) bool) { sent = append(sent, command) }
	terminal := snapshot.Terminals[0]
	s.openTerminal(terminal)
	if s.ActiveKind() != "terminal" {
		t.Fatalf("the terminal did not open: %s", s.ActiveKind())
	}
	if !s.DetachTab("terminal", terminal.ID) {
		t.Fatal("the terminal tab was not there to detach")
	}
	if s.TabCount() != 0 {
		t.Fatalf("the detached terminal left %d tabs", s.TabCount())
	}
	for _, command := range sent {
		if command.Kind == "terminal.close" {
			t.Fatal("dragging a terminal out of the workspace ended its process")
		}
	}
}

// A saved leaf reopens its tabs in order and skips surfaces whose backing data
// is gone, so a restored layout never draws a tab for a deleted terminal.
func TestReopenRestoresTabsAndSkipsGoneSurfaces(t *testing.T) {
	_, backend, snapshot := testWorkspace(t)
	file := openableFile(snapshot)
	terminal := snapshot.Terminals[0]
	restored := leafState(t, backend, snapshot, "leaf-restored")
	restored.Reopen([]TabRef{
		{Kind: "terminal", ID: "gone-terminal"},
		{Kind: "terminal", ID: terminal.ID},
		{Kind: "file", ID: file.ID},
		{Kind: "files", ID: "files"},
	}, 1)
	tabs, active := restored.Tabs()
	want := []TabRef{{Kind: "terminal", ID: terminal.ID}, {Kind: "file", ID: file.ID}, {Kind: "files", ID: "files"}}
	if !slices.Equal(tabs, want) {
		t.Fatalf("reopened tabs = %+v, want %+v", tabs, want)
	}
	if active != 1 {
		t.Fatalf("reopened active = %d, want the saved second tab", active)
	}
}

// SetConversation keeps the conversation requests are attributed to apart
// from the leaf's surfaces: switching the conversation never swaps them.
func TestSetConversationKeepsLeafSurfaces(t *testing.T) {
	s, _, _ := testWorkspace(t)
	s.OpenSurface("files")
	s.scopeID = "chat-0"
	before, _ := s.Tabs()
	s.SetConversation("chat-1")
	after, _ := s.Tabs()
	if s.scopeID != "chat-1" {
		t.Fatalf("scopeID = %q, want the conversation it was given", s.scopeID)
	}
	if !slices.Equal(before, after) {
		t.Fatalf("a conversation change switched the leaf's surfaces: %+v -> %+v", before, after)
	}
	if len(s.scopes) != 0 {
		t.Fatalf("a leaf kept per-conversation buckets: %+v", s.scopes)
	}
}
