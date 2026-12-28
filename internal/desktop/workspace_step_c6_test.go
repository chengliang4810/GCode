package desktop

import (
	"testing"

	"gcode/internal/workbench"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
)

// Dragging the right workspace's terminal tab out to a conversation leaf's
// edge opens a terminal leaf; undo returns the terminal to the right workspace
// under its own ID with its view. The terminal leaf state the undo releases is
// still in a.leafWorkspaces while the tab travels back, so it must not keep the
// terminal claimed and leave the right workspace without it (sections 9 and
// 11). Dragging out and undoing again works the same way and leaves no leaf
// workbench behind.
func TestUndoTerminalTabDragReturnsTheTerminalToTheRightWorkspace(t *testing.T) {
	a, tt, terminalID := terminalWorkspaceApp(t)
	if !a.workspace.HoldsTab("terminal", terminalID) || !a.workspace.ShowsTerminal(terminalID) || a.workspace.TabCount() != 1 {
		t.Fatalf("fixture right workspace tabs = %+v, want terminal-1 alone", workspaceTabs(a.workspace))
	}
	// settleRight waits for the right column's width tween to finish: every
	// frame of it remakes the shell, so a tab chip pressed mid-tween is gone
	// before the drag moves.
	settleRight := func() {
		t.Helper()
		before, ok := tt.AccessByRole(ui.RoleTab, "Terminal")
		if !ok {
			t.Fatalf("the right workspace shows no terminal tab: %v", tt.Texts())
		}
		for i := 0; i < 60; i++ {
			tt.Frame()
			now, ok := tt.AccessByRole(ui.RoleTab, "Terminal")
			if !ok {
				t.Fatalf("the right workspace lost its terminal tab while settling: %v", tt.Texts())
			}
			if now.Bounds == before.Bounds {
				return
			}
			before = now
		}
		t.Fatal("the right workspace tab strip did not settle")
	}
	for round := 0; round < 3; round++ {
		settleRight()
		area := conversationAreaBox(t, tt)
		to := ui.Point{X: area.X + area.W/5, Y: area.Center().Y}
		tcTabDrag(t, tt, "Terminal", to)
		tt.Release(to)
		tt.Frame()
		leaves := worklayout.Leaves(a.paneRegion().tree)
		var terminalLeaf worklayout.PaneID
		for _, leaf := range leaves {
			if leaf.Kind == worklayout.PaneKindTerminal {
				terminalLeaf = leaf.ID
			}
		}
		if len(leaves) != 2 || terminalLeaf == "" {
			t.Fatalf("round %d: the drop left %+v, want a terminal leaf beside the conversation", round, leaves)
		}
		if got := a.paneRegion().terminals[terminalLeaf]; got != terminalID {
			t.Fatalf("round %d: the terminal leaf shows %q, want terminal-1", round, got)
		}
		terminalState := a.leafWorkspaces[terminalLeaf]
		if terminalState == nil || !terminalState.ShowsTerminal(terminalID) {
			t.Fatalf("round %d: the terminal leaf has no view of its own: %+v", round, terminalState)
		}
		if a.workspace.HoldsTab("terminal", terminalID) || a.workspace.TabCount() != 0 {
			t.Fatalf("round %d: the right workspace kept the dragged terminal: tabs=%+v", round, workspaceTabs(a.workspace))
		}
		if !a.undoPaneLayout(nil) {
			t.Fatalf("round %d: undo reported no step to take", round)
		}
		tt.Frame()
		if got := worklayout.Leaves(a.paneRegion().tree); len(got) != 1 || got[0].Kind != worklayout.PaneKindSession {
			t.Fatalf("round %d: undo restored %+v, want the single conversation leaf", round, got)
		}
		if len(a.leafWorkspaces) != 0 {
			t.Fatalf("round %d: undo kept a released leaf workbench: %+v", round, a.leafWorkspaces)
		}
		if !a.workspace.HoldsTab("terminal", terminalID) || !a.workspace.ShowsTerminal(terminalID) || a.workspace.TabCount() != 1 {
			t.Fatalf("round %d: undo did not return terminal-1 to the right workspace: tabs=%+v", round, workspaceTabs(a.workspace))
		}
		if a.workspace.ActiveKind() != "terminal" {
			t.Fatalf("round %d: undo did not select the returned terminal: active=%q", round, a.workspace.ActiveKind())
		}
		if !tt.HasText("Unable to open terminal") {
			t.Fatalf("round %d: the returned terminal view is not rendered: %v", round, tt.Texts())
		}
		// The released terminal leaf state no longer holds the terminal: it was
		// detached from the source once the right workspace took it.
		if terminalState.HoldsTab("terminal", terminalID) {
			t.Fatalf("round %d: the released terminal leaf still holds terminal-1", round)
		}
	}
}

// A pull-out the source cannot hand over leaves the layout as it was and says
// so once through the shared toast instead of doing nothing in silence.
func TestRefusedTabMoveTellsTheUser(t *testing.T) {
	a := testApp(t)
	a.sidebar, a.right, a.files = false, false, false
	a.selectSession(a.state.Sessions[0].ID)
	tt := ui.NewTester(a.View, 1600, 900)
	tt.Frame()
	beforeActive := a.paneRegion().active
	beforeUndo := len(a.paneUndo)
	if leaf, ok := a.openWorkspacePane(beforeActive, worklayout.SideRight, workbench.TabRef{Kind: "session", ID: "chat-side"}); ok || leaf != "" {
		t.Fatalf("the unsupported tab opened leaf %q", leaf)
	}
	if a.latestToast().kind != toastWarning || a.latestToast().message != "This tab cannot be moved here" {
		t.Fatalf("refused move toast = %q (kind %v), want the warning", a.latestToast().message, a.latestToast().kind)
	}
	if got := worklayout.Leaves(a.paneRegion().tree); len(got) != 1 || got[0].ID != "conversation-1" {
		t.Fatalf("the refused move left %+v, want the single conversation leaf", got)
	}
	if a.paneRegion().active != beforeActive {
		t.Fatalf("the refused move moved the focus to %q, want %q", a.paneRegion().active, beforeActive)
	}
	if len(a.paneUndo) != beforeUndo {
		t.Fatalf("the refused move left %d undo steps, want %d", len(a.paneUndo), beforeUndo)
	}
}

// The same return holds when the terminal tab was dragged out of a workspace
// leaf instead of the right workspace: undo gives the leaf its terminal tab and
// view back, replaces no state, and releases the terminal leaf (sections 9 and
// 11).
func TestUndoTerminalLeafDragReturnsTheTerminalToItsWorkspaceLeaf(t *testing.T) {
	a := testApp(t)
	terminalID := addDesktopTerminal(t, a)
	a.sidebar, a.right, a.files = false, false, false
	a.selectSession(a.state.Sessions[0].ID)
	tt := ui.NewTester(a.View, 2400, 900)
	tt.Frame()
	holder, ok := a.openWorkspacePane(a.paneRegion().active, worklayout.SideRight, workbench.TabRef{Kind: "terminal", ID: terminalID})
	if !ok {
		t.Fatal("the workspace leaf holding the terminal did not open")
	}
	tt.Frame()
	if state := a.leafWorkspaces[holder]; state == nil || !state.ShowsTerminal(terminalID) {
		t.Fatalf("fixture workspace leaf does not hold terminal-1: %+v", state)
	}
	terminalLeaf, ok := a.openTerminalPane(a.paneRegion().active, worklayout.SideRight, terminalID)
	if !ok {
		t.Fatal("dragging the terminal out did not open a terminal leaf")
	}
	tt.Frame()
	if state := a.leafWorkspaces[holder]; state.HoldsTab("terminal", terminalID) {
		t.Fatalf("the source workspace leaf kept the dragged terminal: tabs=%+v", workspaceTabs(state))
	}
	if state := a.leafWorkspaces[terminalLeaf]; state == nil || !state.ShowsTerminal(terminalID) {
		t.Fatalf("the terminal leaf has no view of its own: %+v", state)
	}
	if !a.undoPaneLayout(nil) {
		t.Fatal("undo reported no step to take")
	}
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 2 || leaves[0].ID != "conversation-1" || leaves[1].ID != holder || leaves[1].Kind != worklayout.PaneKindWorkspace {
		t.Fatalf("undo restored %+v, want the conversation and the workspace leaf %q", leaves, holder)
	}
	if a.leafWorkspaces[terminalLeaf] != nil {
		t.Fatal("undo kept the released terminal leaf workbench")
	}
	if len(a.leafWorkspaces) != 1 {
		t.Fatalf("undo left %d leaf workbenches, want only the workspace leaf", len(a.leafWorkspaces))
	}
	state := a.leafWorkspaces[holder]
	if state == nil || !state.HoldsTab("terminal", terminalID) || !state.ShowsTerminal(terminalID) || state.TabCount() != 1 {
		t.Fatalf("undo did not return terminal-1 to its workspace leaf: tabs=%+v", workspaceTabs(state))
	}
	if state.ActiveKind() != "terminal" {
		t.Fatalf("undo did not select the returned terminal: active=%q", state.ActiveKind())
	}
	if !tt.HasText("Unable to open terminal") {
		t.Fatalf("the returned terminal view is not rendered: %v", tt.Texts())
	}
}
