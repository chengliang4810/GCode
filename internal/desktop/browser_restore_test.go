package desktop

import (
	"testing"

	"gcode/internal/workbench"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
)

func TestBrowserRestoreWorkspaceShortcut(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.workspace.OpenBrowser("https://example.test/right")
	a.workspace.CloseActive()
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyT)
	tt.Frame()
	if a.workspace.ActiveKind() != "browser" || !a.right {
		t.Fatal("shortcut did not reopen the last closed right panel page")
	}
	region := a.paneRegion()
	pane, ok := a.openWorkspacePane(region.active, worklayout.SideLeft, workbench.TabRef{})
	if !ok {
		t.Fatal("could not open leaf")
	}
	leaf := a.leafWorkspaces[pane]
	leaf.OpenBrowser("https://example.test/leaf")
	leaf.CloseActive()
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyT)
	tt.Frame()
	if leaf.ActiveKind() != "browser" || a.workspace.TabCount() != 1 {
		t.Fatal("shortcut missed the active leaf")
	}
}
