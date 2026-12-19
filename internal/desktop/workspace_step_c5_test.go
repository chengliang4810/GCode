package desktop

import (
	"path/filepath"
	"reflect"
	"testing"

	"gcode/internal/workbench"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
)

// Dragging the second browser tab of the right workspace out to a conversation
// leaf's edge opens a workspace leaf that holds the browser tab: the destination
// keeps the tab's own browser-N ID after the first browser was closed, the
// source no longer holds it, and nothing is lost on the way (sections 7 and
// 15.1). Undo puts the tab back under the same ID.
func TestDraggingASecondBrowserTabOutOpensTheWorkspaceLeaf(t *testing.T) {
	for _, tc := range []struct {
		name string
		open func(t *testing.T, a *App)
		tab  string
	}{
		{
			name: "address browser",
			open: func(t *testing.T, a *App) {
				a.workspace.OpenBrowser("https://example.com/first")
				a.workspace.OpenBrowser("https://example.com/second")
			},
			tab: "Browser",
		},
		{
			name: "file preview",
			open: func(t *testing.T, a *App) {
				dir := t.TempDir()
				if err := a.workspace.OpenFilePreview(filepath.Join(dir, "report.html"), "report.html"); err != nil {
					t.Fatal(err)
				}
				if err := a.workspace.OpenFilePreview(filepath.Join(dir, "notes.html"), "notes.html"); err != nil {
					t.Fatal(err)
				}
			},
			tab: "notes.html",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			a.sidebar, a.right, a.files = false, true, false
			a.panelOpened = [3]uint64{1, 2, 3}
			a.selectSession(a.state.Sessions[0].ID)
			tc.open(t, a)
			if !a.workspace.HoldsTab("browser", "browser-1") || !a.workspace.HoldsTab("browser", "browser-2") {
				t.Fatalf("fixture right tabs = %+v, want browser-1 and browser-2", workspaceTabs(a.workspace))
			}
			// Close browser-1, leaving browser-2 as the only browser tab.
			if !a.workspace.DetachTab("browser", "browser-1") {
				t.Fatal("fixture did not close browser-1")
			}
			tt := ui.NewTester(a.View, 1600, 880)
			tt.Frame()
			area := conversationAreaBox(t, tt)
			to := ui.Point{X: area.X + area.W/5, Y: area.Center().Y}
			from := tabCenter(t, tt, tc.tab)
			tt.Press(from, 0)
			tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
			tt.MoveTo(to)
			tt.Release(to)
			tt.Frame()
			leaves := worklayout.Leaves(a.paneRegion().tree)
			var leaf worklayout.PaneID
			for _, candidate := range leaves {
				if candidate.Kind == worklayout.PaneKindWorkspace {
					leaf = candidate.ID
				}
			}
			if len(leaves) != 2 || leaf == "" {
				t.Fatalf("the drop left %+v, want a workspace leaf beside the conversation", leaves)
			}
			state := a.leafWorkspaces[leaf]
			if state == nil || !state.HoldsTab("browser", "browser-2") || state.TabCount() != 1 {
				t.Fatalf("new leaf tabs = %+v, want browser-2 alone", workspaceTabs(state))
			}
			if state.ActiveKind() != "browser" {
				t.Fatalf("new leaf active kind = %q, want the browser tab", state.ActiveKind())
			}
			if a.workspace.HoldsTab("browser", "browser-2") || a.workspace.TabCount() != 0 {
				t.Fatalf("source kept the dragged browser tab: tabs=%+v", workspaceTabs(a.workspace))
			}
			// Undo returns the browser tab to the right workspace under its own
			// ID: the snapshot named browser-2 before the move.
			if !a.undoPaneLayout(nil) {
				t.Fatal("undo reported no step to take")
			}
			tt.Frame()
			if got := worklayout.Leaves(a.paneRegion().tree); len(got) != 1 || got[0].ID != "conversation-1" {
				t.Fatalf("undo restored %+v, want the single conversation leaf", got)
			}
			if a.leafWorkspaces[leaf] != nil {
				t.Fatal("undo kept the released workspace leaf state")
			}
			if !a.workspace.HoldsTab("browser", "browser-2") || a.workspace.ActiveKind() != "browser" {
				t.Fatalf("undo lost the browser tab or its focus: tabs=%+v active=%q", workspaceTabs(a.workspace), a.workspace.ActiveKind())
			}
		})
	}
}

// A workspace drop that resolves to a terminal another leaf already shows is
// refused and rolled back completely: the new leaf is dropped, the focus stays
// on the leaf the user had, the panels stay as they were, the terminal tab the
// source could not hand over stays with its source, and no undo step or layout
// write is left behind (sections 7, 9, 11 and 15.1).
func TestRefusedTerminalWorkspaceDropRestoresFocusAndPanels(t *testing.T) {
	t.Run("focusing the holding terminal leaf", func(t *testing.T) {
		a := testApp(t)
		terminalID := addDesktopTerminal(t, a)
		a.sidebar, a.right, a.files = false, false, false
		a.panelOpened = [3]uint64{1, 2, 3}
		a.selectSession(a.state.Sessions[0].ID)
		tt := ui.NewTester(a.View, 1600, 900)
		tt.Frame()
		terminalLeaf, ok := a.openTerminalPane(a.paneRegion().active, worklayout.SideRight, terminalID)
		if !ok {
			t.Fatal("terminal leaf did not open")
		}
		tt.Frame()
		a.activatePane("conversation-1")
		tt.Frame()
		// The terminal leaf keeps naming its terminal, but no workspace holds
		// the tab any more, so the drop takes the snapshot-reopen path and is
		// refused by the terminal's uniqueness rule.
		if !a.leafWorkspaces[terminalLeaf].DetachTab("terminal", terminalID) {
			t.Fatal("fixture did not detach the terminal leaf's tab")
		}
		tt.Frame()
		beforeActive := a.paneRegion().active
		if beforeActive != "conversation-1" {
			t.Fatalf("fixture active leaf = %q, want conversation-1", beforeActive)
		}
		beforePanels := a.capturePaneShellPanels()
		beforeUndo := len(a.paneUndo)
		beforeSaved, beforeHadSaved := a.savedPaneLayout(a.projectID)
		if leaf, ok := a.openWorkspacePane(beforeActive, worklayout.SideRight, workbench.TabRef{Kind: "terminal", ID: terminalID}); ok || leaf != "" {
			t.Fatalf("the refused terminal drop opened leaf %q", leaf)
		}
		if a.paneRegion().active != beforeActive {
			t.Fatalf("the refused drop moved the focus to %q, want %q", a.paneRegion().active, beforeActive)
		}
		if got := a.capturePaneShellPanels(); got != beforePanels {
			t.Fatalf("the refused drop changed the panels: %+v, want %+v", got, beforePanels)
		}
		if leaves := worklayout.Leaves(a.paneRegion().tree); len(leaves) != 2 {
			t.Fatalf("the refused drop left %+v, want the conversation and terminal leaves", leaves)
		}
		if len(a.leafWorkspaces) != 1 || a.leafWorkspaces[terminalLeaf] == nil {
			t.Fatalf("the refused drop kept leaf workbenches: %+v", a.leafWorkspaces)
		}
		if len(a.paneUndo) != beforeUndo {
			t.Fatalf("the refused drop left %d undo steps, want %d", len(a.paneUndo), beforeUndo)
		}
		saved, hadSaved := a.savedPaneLayout(a.projectID)
		if hadSaved != beforeHadSaved || !reflect.DeepEqual(saved, beforeSaved) {
			t.Fatalf("the refused drop changed the saved layout: %+v (saved=%v), want %+v (saved=%v)", saved, hadSaved, beforeSaved, beforeHadSaved)
		}
	})

	t.Run("opening the right panel for the holding workspace", func(t *testing.T) {
		a := testApp(t)
		terminalID := addDesktopTerminal(t, a)
		a.sidebar, a.right, a.files = false, false, false
		a.panelOpened = [3]uint64{1, 2, 3}
		a.selectSession(a.state.Sessions[0].ID)
		tt := ui.NewTester(a.View, 1600, 900)
		tt.Frame()
		a.workspace.OpenSurface("terminal")
		tt.Frame()
		if !a.workspace.ShowsTerminal(terminalID) {
			t.Fatal("fixture right workspace did not open the terminal")
		}
		// Opening a surface shows the right panel; close it again so the drop
		// has to be refused without leaving the panel open.
		a.setPanel(1, false)
		tt.Frame()
		beforeActive := a.paneRegion().active
		beforePanels := a.capturePaneShellPanels()
		if beforePanels.right {
			t.Fatal("fixture right panel was already open")
		}
		beforeUndo := len(a.paneUndo)
		beforeSaved, beforeHadSaved := a.savedPaneLayout(a.projectID)
		if leaf, ok := a.openWorkspacePane(beforeActive, worklayout.SideRight, workbench.TabRef{Kind: "terminal", ID: terminalID}); ok || leaf != "" {
			t.Fatalf("the refused terminal drop opened leaf %q", leaf)
		}
		if a.paneRegion().active != beforeActive {
			t.Fatalf("the refused drop moved the focus to %q, want %q", a.paneRegion().active, beforeActive)
		}
		if got := a.capturePaneShellPanels(); got != beforePanels {
			t.Fatalf("the refused drop changed the panels: %+v, want %+v", got, beforePanels)
		}
		if a.right {
			t.Fatal("the refused drop left the right panel open")
		}
		if leaves := worklayout.Leaves(a.paneRegion().tree); len(leaves) != 1 {
			t.Fatalf("the refused drop left %+v, want the single conversation leaf", leaves)
		}
		if len(a.leafWorkspaces) != 0 {
			t.Fatalf("the refused drop kept leaf workbenches: %+v", a.leafWorkspaces)
		}
		if !a.workspace.HoldsTab("terminal", terminalID) || !a.workspace.ShowsTerminal(terminalID) {
			t.Fatalf("the refused transfer dropped the right workspace's terminal: tabs=%+v", workspaceTabs(a.workspace))
		}
		if len(a.paneUndo) != beforeUndo {
			t.Fatalf("the refused drop left %d undo steps, want %d", len(a.paneUndo), beforeUndo)
		}
		saved, hadSaved := a.savedPaneLayout(a.projectID)
		if hadSaved != beforeHadSaved || !reflect.DeepEqual(saved, beforeSaved) {
			t.Fatalf("the refused drop changed the saved layout: %+v (saved=%v), want %+v (saved=%v)", saved, hadSaved, beforeSaved, beforeHadSaved)
		}
	})
}
