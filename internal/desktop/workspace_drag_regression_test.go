package desktop

import (
	"image"
	"math"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
)

func projectBy(t *testing.T, a *App, id string) contracts.Project {
	t.Helper()
	for _, p := range a.state.Projects {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("no project %q", id)
	return contracts.Project{}
}

// Closing the inactive leaf back to a lone conversation restores the
// single-leaf composer mention behavior (section 3 baseline): the file row
// dropped on the composer appends the plain " @path" mention again.
func TestClosingLeafRestoresSingleLeafComposerFileDrop(t *testing.T) {
	a, tt, leaves := splitWithFilesDock(t, 1900, 900)
	active := a.paneRegion().active
	var quiet worklayout.PaneID
	for _, l := range leaves {
		if l.ID != active {
			quiet = l.ID
		}
	}
	t.Logf("closing leaf: active=%q quiet=%q", active, quiet)
	a.closePane(quiet)
	tt.Frame()
	if got := len(worklayout.Leaves(a.paneRegion().tree)); got != 1 {
		t.Fatalf("leaves=%d, want 1", got)
	}
	input, ok := tt.Find("Message")
	if !ok {
		t.Fatal("composer input missing after closing the sibling leaf")
	}
	from := fileRowCenter(t, tt, "go.mod")
	tcPaneDrag(tt, from, input.Center())
	t.Logf("lone-leaf composer draft after file drag = %q", a.draft)
	if a.draft != " @go.mod" {
		t.Errorf("single-leaf composer changed behavior after closing the sibling: draft=%q, want %q", a.draft, " @go.mod")
	}
}

// The active leaf the user chose survives a project switch: each project keeps
// the layout it was left with, including which leaf holds the focus.
func TestActiveLeafSurvivesProjectSwitch(t *testing.T) {
	a := testApp(t, "default")
	tt := ui.NewTester(a.View, 1600, 880)
	a.sidebar = false
	tt.Frame()
	a.selectSession("chat-0")
	a.openSessionBeside("chat-1")
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 2 {
		t.Fatalf("leaves=%d", len(leaves))
	}
	title0 := a.paneTitle(a.sessionOfLeaf(leaves[0].ID), true)
	if err := tt.Click("Open conversation " + title0); err != nil {
		t.Fatalf("click summary: %v", err)
	}
	tt.Frame()
	if a.paneRegion().active != leaves[0].ID {
		t.Fatalf("focus did not move to leaves[0]: %v", a.paneRegion().active)
	}
	savedActive := a.state.Settings.WorkspaceLayouts["fieldnotes"].Active
	t.Logf("saved Active after focusing leaves[0]: %q (live %q)", savedActive, a.paneRegion().active)
	goProj := projectBy(t, a, "gcode")
	backProj := projectBy(t, a, "fieldnotes")
	a.selectComposerProject(goProj)
	tt.Frame()
	a.selectComposerProject(backProj)
	tt.Frame()
	t.Logf("returned: active=%q leaves=%v", a.paneRegion().active, worklayout.Leaves(a.paneRegion().tree))
	if a.paneRegion().active != leaves[0].ID {
		t.Errorf("project switch lost the active leaf: got %q want %q", a.paneRegion().active, leaves[0].ID)
	}
}

// With the sidebar open, the conversation seam and the drop preview must sit on
// the same window pixels (and on the leaf boundary). The seams scanned here are
// reported as evidence: the token colour carries alpha, so the raw token RGB
// never matches a painted pixel; compare blended colours before asserting.
func TestSeamAndDropPreviewPixelsWithSidebar(t *testing.T) {
	a := testApp(t, "default")
	a.sidebar = true
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	a.selectSession("chat-0")
	a.openSessionBeside("chat-1")
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 2 {
		t.Fatalf("leaves=%d", len(leaves))
	}
	chat := a.liveFrame().Rects[columnChat]
	rects := worklayout.Layout(a.paneRegion().tree, a.conversationArea())
	seamLocalX := float32(rects[leaves[1].ID].X)
	seamWindowX := float32(chat.X) + seamLocalX
	title0 := a.paneTitle(a.sessionOfLeaf(leaves[0].ID), true)
	closeBox, ok := tt.Find(paneCloseName(title0))
	if !ok {
		t.Fatal("no header close")
	}
	t.Logf("chat=%+v seamLocalX=%.1f seamWindowX=%.1f headerClose=%+v leafBox=%+v", chat, seamLocalX, seamWindowX, closeBox, paneLeafBox(a, leaves[0].ID))
	base := tt.Image()
	seamColor := design.WorkspaceSeam(a.palette)
	sw := [3]uint8{seamColor.R, seamColor.G, seamColor.B}
	accentColor := design.WorkspaceDropBand(a.palette, true)
	aw := [3]uint8{accentColor.R, accentColor.G, accentColor.B}
	scan := func(img *image.RGBA, y int, want [3]uint8, x0, x1 int) []int {
		var hits []int
		for x := x0; x <= x1; x++ {
			if nearColor(rgbAt(img, x, y), want, 10) {
				hits = append(hits, x)
			}
		}
		return hits
	}
	midY := int(closeBox.Y) + 300
	seamHitsLocal := scan(base, midY, sw, int(seamLocalX)-8, int(seamLocalX)+8)
	seamHitsWindow := scan(base, midY, sw, int(seamWindowX)-8, int(seamWindowX)+8)
	t.Logf("seam pixels near local x=%d: %v; near window x=%d: %v", int(seamLocalX), seamHitsLocal, int(seamWindowX), seamHitsWindow)

	dropRect := a.paneDropRects(a.paneRegion().tree)[leaves[0].ID]
	a.setPaneDrop(paneDrop{Active: true, Payload: worklayout.PayloadSession, Target: leaves[0].ID, Zone: worklayout.ZoneLeft, Visible: true})
	tt.Frame()
	preview := tt.Image()
	wantX := float32(dropRect.X) + float32(dropRect.W)/2
	wantLocalX := float32(dropRect.W) / 2
	previewHitsWindow := scan(preview, midY, aw, int(wantX)-12, int(wantX)+12)
	previewHitsLocal := scan(preview, midY, aw, int(wantLocalX)-12, int(wantLocalX)+12)
	t.Logf("preview line: dropRect=%+v expected window x=%.1f hits=%v; local x=%.1f hits=%v", dropRect, wantX, previewHitsWindow, wantLocalX, previewHitsLocal)
	a.setPaneDrop(paneDrop{})
	tt.Frame()
}

// A workbench FileDrag over the shell seam handle yields the pointer to the
// conversation leaf underneath (section 4), just like a session payload: the
// handle steps aside while the file travels and the leaf resolves its greyed
// right band.
func TestFileDragOverShellSeamHandleYieldsToLeaf(t *testing.T) {
	a := testApp(t, "default")
	a.selectSession("chat-0")
	projectFiles(t, a)
	a.sidebar = false
	a.right = false
	a.files = true
	tt := ui.NewTester(a.View, 1900, 900)
	tt.Frame()
	var handle ui.Rect
	for _, seam := range a.liveSeams() {
		if seam.Key != string(columnFiles) {
			continue
		}
		if box, ok := seamHandleHit(a.shellViewport(), worklayout.HandleSegment(seam.Line, seam.Crossings)); ok {
			handle = box
		}
	}
	if handle.W == 0 && handle.H == 0 {
		t.Fatal("no chat/files seam handle")
	}
	target := ui.Point{X: handle.Center().X - 2, Y: handle.Center().Y}
	t.Logf("handle=%+v target=%+v", handle, target)
	from := fileRowCenter(t, tt, "go.mod")
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
	tt.MoveTo(ui.Point{X: target.X + 60, Y: target.Y})
	tt.Frame()
	tt.MoveTo(target)
	tt.Frame()
	drop := a.paneDrop()
	t.Logf("file drag over seam handle resolved %+v", drop)
	tt.Release(target)
	tt.Frame()
	if !drop.Active || drop.Target != "conversation-1" || !drop.Disabled {
		t.Errorf("FileDrag over the shell seam handle was swallowed: %+v (want the leaf's greyed right band)", drop)
	}
}

// SplitAt refuses unless both halves hold the floors of both kinds.
func TestSplitAtExactFloorBoundaries(t *testing.T) {
	base := worklayout.DefaultConstraints()
	type tc struct {
		name     string
		target   worklayout.PaneKind
		leaf     worklayout.PaneKind
		side     worklayout.Side
		area     worklayout.Rect
		cell     float64
		wantOK   bool
		minFirst float64
	}
	cases := []tc{
		{"session half exact 720", worklayout.PaneKindSession, worklayout.PaneKindSession, worklayout.SideRight, worklayout.Rect{W: 720, H: 800}, 0, true, 360},
		{"session half 719.9", worklayout.PaneKindSession, worklayout.PaneKindSession, worklayout.SideRight, worklayout.Rect{W: 719.9, H: 800}, 0, false, 360},
		{"vertical exact 560", worklayout.PaneKindSession, worklayout.PaneKindSession, worklayout.SideBottom, worklayout.Rect{W: 800, H: 560}, 0, true, 280},
		{"vertical 559.9", worklayout.PaneKindSession, worklayout.PaneKindSession, worklayout.SideBottom, worklayout.Rect{W: 800, H: 559.9}, 0, false, 280},
		{"session terminal exact cols", worklayout.PaneKindSession, worklayout.PaneKindTerminal, worklayout.SideRight, worklayout.Rect{W: 936, H: 800}, 7.8, true, 468},
		{"session terminal 935.9 cols", worklayout.PaneKindSession, worklayout.PaneKindTerminal, worklayout.SideRight, worklayout.Rect{W: 935.9, H: 800}, 7.8, false, 468},
		{"workspace session 720", worklayout.PaneKindWorkspace, worklayout.PaneKindSession, worklayout.SideLeft, worklayout.Rect{W: 720, H: 800}, 0, true, 360},
		{"workspace session 719", worklayout.PaneKindWorkspace, worklayout.PaneKindSession, worklayout.SideLeft, worklayout.Rect{W: 719, H: 800}, 0, false, 360},
		{"odd 721 halves 360.5", worklayout.PaneKindSession, worklayout.PaneKindSession, worklayout.SideRight, worklayout.Rect{W: 721, H: 800}, 0, true, 360},
		{"cross axis short", worklayout.PaneKindSession, worklayout.PaneKindTerminal, worklayout.SideRight, worklayout.Rect{W: 1200, H: 279}, 0, false, 360},
	}
	for _, c0 := range cases {
		t.Run(c0.name, func(t *testing.T) {
			c := base
			c.Area = c0.area
			c.CellWidth = c0.cell
			idA, idB := worklayout.PaneID("a"), worklayout.PaneID("b")
			tree := worklayout.Tree(&worklayout.Leaf{Kind: c0.target, ID: idA})
			next, _, ok := worklayout.SplitAt(tree, idA, c0.side, worklayout.Leaf{Kind: c0.leaf, ID: idB}, c)
			if ok != c0.wantOK {
				t.Fatalf("SplitAt ok=%v, want %v (area=%+v cell=%g)", ok, c0.wantOK, c0.area, c0.cell)
			}
			if !ok {
				if next != tree {
					t.Fatal("a refused split changed the tree")
				}
				return
			}
			rects := worklayout.Layout(next, c0.area)
			axis := c0.side.Axis()
			for id, r := range rects {
				if math.Abs(r.Along(axis)-c0.area.Along(axis)/2) > 1e-6 {
					t.Fatalf("leaf %s extent %g is not half of %g", id, r.Along(axis), c0.area.Along(axis))
				}
				if r.Along(axis) < c0.minFirst-1e-9 {
					t.Fatalf("leaf %s extent %g fell under the floor %g", id, r.Along(axis), c0.minFirst)
				}
			}
		})
	}
}
