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
		open func(t *testing.T, a *App) string
		tab  string
	}{
		{
			name: "address browser",
			open: func(t *testing.T, a *App) string {
				a.workspace.OpenBrowser("https://example.com/first")
				a.workspace.OpenBrowser("https://example.com/second")
				return "https://example.com/second"
			},
			tab: "Browser",
		},
		{
			name: "file preview",
			open: func(t *testing.T, a *App) string {
				dir := t.TempDir()
				if err := a.workspace.OpenFilePreview(filepath.Join(dir, "report.html"), "report.html"); err != nil {
					t.Fatal(err)
				}
				if err := a.workspace.OpenFilePreview(filepath.Join(dir, "notes.html"), "notes.html"); err != nil {
					t.Fatal(err)
				}
				return filepath.Join(dir, "notes.html")
			},
			tab: "notes.html",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			a.sidebar, a.right, a.files = false, true, false
			a.panelOpened = [3]uint64{1, 2, 3}
			first, second := a.state.Sessions[0].ID, a.state.Sessions[1].ID
			a.selectSession(first)
			content := tc.open(t, a)
			if !a.workspace.HoldsTab("browser", "browser-1") || !a.workspace.HoldsTab("browser", "browser-2") {
				t.Fatalf("fixture right tabs = %+v, want browser-1 and browser-2", workspaceTabs(a.workspace))
			}
			// Close browser-1, leaving browser-2 as the only browser tab.
			if !a.workspace.DetachTab("browser", "browser-1") {
				t.Fatal("fixture did not close browser-1")
			}
			before, selected := a.workspace.Tabs()
			a.selectSession(second)
			a.selectSession(first)
			tt := ui.NewTester(a.View, 1600, 880)
			t.Cleanup(tt.Close)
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
			checkRestored := func() {
				t.Helper()
				tabs, active := a.workspace.Tabs()
				if !reflect.DeepEqual(tabs, before) || active != selected || a.workspace.ActiveKind() != "browser" || !tt.HasExactText(content) {
					t.Fatalf("restored tabs=%+v active=%d, want %+v active=%d showing %q", tabs, active, before, selected, content)
				}
			}
			checkRestored()
			a.selectSession(second)
			tt.Frame()
			if a.workspace.TabCount() != 0 || tt.HasExactText(content) {
				t.Fatal("restored tab leaked into the other conversation")
			}
			a.selectSession(first)
			tt.Frame()
			checkRestored()
		})
	}
}

func TestPaneUndoBrowserRejectsLiveDuplicate(t *testing.T) {
	a := testApp(t)
	a.sidebar = false
	first, second := a.state.Sessions[0].ID, a.state.Sessions[1].ID
	a.selectSession(first)
	a.workspace.OpenBrowser("https://example.com/first")
	tt := ui.NewTester(a.View, 1900, 880)
	t.Cleanup(tt.Close)
	tt.Frame()
	tab := workbench.TabRef{Kind: "browser", ID: "browser-1"}
	pane, ok := a.openWorkspacePane(firstConversationPane, worklayout.SideRight, tab)
	if !ok {
		t.Fatal("could not pull out the browser")
	}
	leaf := a.leafWorkspaces[pane]
	history := len(a.paneUndo)
	a.selectSession(second)
	other := a.newWorkspace("other")
	t.Cleanup(func() { _ = other.Close() })
	other.OpenBrowser("https://example.com/second")
	if _, ok := other.TransferTab(a.workspace, tab.Kind, tab.ID); !ok {
		t.Fatal("second conversation could not take the free ID")
	}
	a.selectSession(first)
	tt.Frame()
	if a.undoPaneLayout(nil) || len(a.paneUndo) != history || a.leafWorkspaces[pane] != leaf || !leaf.HoldsTab(tab.Kind, tab.ID) {
		t.Fatal("an occupied ID must preserve the dragged tab, pane and undo step")
	}
	tt.Frame()
	if _, ok := leafOf(a.panes.tree, pane); !ok || a.sessionID != first || !tt.HasExactText("https://example.com/first") {
		t.Fatal("refused undo changed the layout or lost the source page")
	}
	a.selectSession(second)
	tt.Frame()
	if !tt.HasExactText("https://example.com/second") || !a.workspace.DetachTab(tab.Kind, tab.ID) {
		t.Fatal("undo replaced the other conversation's browser")
	}
	if !a.undoPaneLayout(nil) || a.leafWorkspaces[pane] != nil {
		t.Fatal("could not retry undo after freeing the ID")
	}
	tt.Frame()
	if a.sessionID != first || !a.workspace.HoldsTab(tab.Kind, tab.ID) || !tt.HasExactText("https://example.com/first") {
		t.Fatal("retry did not restore the original page to its conversation")
	}
}

func TestPaneUndoBrowserReturnsOnlyToDragSource(t *testing.T) {
	a := testApp(t)
	a.sidebar = false
	a.selectSession(a.state.Sessions[0].ID)
	a.workspace.OpenBrowser("https://example.com/right")
	tt := ui.NewTester(a.View, 2400, 880)
	t.Cleanup(tt.Close)
	tt.Frame()
	owner, ok := a.openWorkspacePane(firstConversationPane, worklayout.SideRight, workbench.TabRef{})
	if !ok {
		t.Fatal("could not open the source pane")
	}
	source := a.leafWorkspaces[owner]
	source.OpenSurface("changes")
	source.OpenBrowser("https://example.com/leaf")
	source.OpenSurface("files")
	tabs, _ := source.Tabs()
	if len(tabs) != 3 || tabs[1] != (workbench.TabRef{Kind: "browser", ID: "browser-1"}) {
		t.Fatalf("expected the browser between two tabs, got %+v", tabs)
	}
	source.OrderTabs(tabs, 1)
	tt.Frame()
	if _, ok := a.openWorkspacePaneFrom(firstConversationPane, worklayout.SideRight, tabs[1], string(owner)); !ok {
		t.Fatal("could not drag out the middle tab")
	}
	// The right column also had browser-1 at snapshot time. Closing that
	// unrelated tab must not make it a destination for the leaf's page.
	if !a.workspace.DetachTab("browser", "browser-1") || !a.undoPaneLayout(nil) {
		t.Fatal("could not close the unrelated page and undo the drag")
	}
	tt.Frame()
	got, active := source.Tabs()
	if !reflect.DeepEqual(got, tabs) || active != 1 || a.workspace.TabCount() != 0 || !tt.HasExactText("https://example.com/leaf") {
		t.Fatalf("undo restored the wrong owner, order or content: tabs=%+v active=%d right=%v", got, active, workspaceTabs(a.workspace))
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
