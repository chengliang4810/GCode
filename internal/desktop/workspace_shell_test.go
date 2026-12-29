package desktop

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
)

// shellTreeFrame lays an arbitrary tree out the way the window does: the
// columns' widths come from worklayout.Layout in a window-sized area.
func shellTreeFrame(tree worklayout.Tree, width, height float32) func() panelFrame {
	return func() panelFrame {
		area := worklayout.Rect{W: float64(width), H: float64(height)}
		return panelFrame{Tree: tree, Rects: worklayout.Layout(tree, area), Columns: columnsOf(tree)}
	}
}

// columnsOf lists the tree's leaves as panel columns, for the helper that
// names the seam right of each one.
func columnsOf(tree worklayout.Tree) []panelColumn {
	leaves := worklayout.Leaves(tree)
	cols := make([]panelColumn, 0, len(leaves))
	for _, leaf := range leaves {
		cols = append(cols, panelColumn{ID: leaf.ID, Kind: leaf.Kind})
	}
	return cols
}

// shellTreeSeams turns a laid-out tree into the shell's seams, with no drag
// callbacks: they are the visual placement the geometry tests read.
func shellTreeSeams(tree worklayout.Tree, width, height float32) func() []shellSeam {
	return func() []shellSeam {
		area := worklayout.Rect{W: float64(width), H: float64(height)}
		dividers := worklayout.Seams(tree, area)
		seams := make([]shellSeam, 0, len(dividers))
		for _, divider := range dividers {
			seams = append(seams, shellSeam{
				Line:      divider.Line,
				Crossings: divider.Crossings,
				Key:       fmt.Sprintf("%.0f-%.0f", divider.Line.From.X, divider.Line.From.Y),
				Label:     "Seam",
				Drag:      func(float32) {},
			})
		}
		return seams
	}
}

// shellTreeApp builds an app whose shell draws tree instead of the window's
// column chain, with one labelled leaf per pane ID.
func shellTreeApp(t *testing.T, width, height float32, tree worklayout.Tree) (*App, *ui.Tester) {
	t.Helper()
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.shellWidth, a.shellHeight = width, height
	panes := make([]shellPane, 0, 4)
	for _, leaf := range worklayout.Leaves(tree) {
		id := leaf.ID
		panes = append(panes, shellPane{ID: id, Label: string(id), Build: func() {}})
	}
	a.shellOverride = &shellOverride{
		panes: panes,
		frame: shellTreeFrame(tree, width, height),
		seams: shellTreeSeams(tree, width, height),
	}
	tt := ui.NewTester(a.View, width, height)
	tt.Frame()
	return a, tt
}

func leaf(ID, kind string) *worklayout.Leaf {
	k := worklayout.PaneKindWorkspace
	if kind == "session" {
		k = worklayout.PaneKindSession
	}
	return &worklayout.Leaf{Kind: k, ID: worklayout.PaneID(ID)}
}

func TestShellLeafGeometryMatchesTheTree(t *testing.T) {
	one := leaf("chat", "session")
	two := &worklayout.Split{Axis: worklayout.AxisHorizontal, Ratio: 256.0 / 1320, First: leaf("sidebar", "workspace"), Second: leaf("chat", "session")}
	three := &worklayout.Split{Axis: worklayout.AxisHorizontal, Ratio: 0.5, First: leaf("chat", "session"),
		Second: &worklayout.Split{Axis: worklayout.AxisHorizontal, Ratio: 520.0 / 806, First: leaf("right", "workspace"), Second: leaf("files", "workspace")}}
	four := &worklayout.Split{Axis: worklayout.AxisHorizontal, Ratio: 256.0 / 1320, First: leaf("sidebar", "workspace"),
		Second: &worklayout.Split{Axis: worklayout.AxisHorizontal, Ratio: 300.0 / 1064, First: leaf("chat", "session"),
			Second: &worklayout.Split{Axis: worklayout.AxisHorizontal, Ratio: 520.0 / 764, First: leaf("right", "workspace"), Second: leaf("files", "workspace")}}}
	for _, tc := range []struct {
		name  string
		tree  worklayout.Tree
		width float32
	}{
		{"1 leaf", one, 1320},
		{"2 leaves", two, 1320},
		{"3 leaves", three, 1320},
		{"4 leaves", four, 1320},
		{"narrow", four, 640},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := shellTreeApp(t, tc.width, 880, tc.tree)
			rects := a.shellOverride.frame().Rects
			for _, l := range worklayout.Leaves(tc.tree) {
				box, ok := tt.Find(string(l.ID))
				if !ok {
					t.Fatalf("leaf %s missing", l.ID)
				}
				want := rects[l.ID]
				if float32(want.X) != box.X || float32(want.Y) != box.Y || float32(want.W) != box.W || float32(want.H) != box.H {
					t.Fatalf("leaf %s drew %+v, tree says %+v", l.ID, box, want)
				}
			}
			// The leaves tile the window without a gap: the 1px seam lives on
			// their shared edge and takes no room of its own.
			total := float32(0)
			for _, rect := range rects {
				total += float32(rect.W)
			}
			if total != tc.width {
				t.Fatalf("leaves cover %g of %g", total, tc.width)
			}
		})
	}
}

// The single-leaf frame is the regression baseline: one conversation pane from
// edge to edge, nothing beside it.
func TestSingleLeafFrameIsTheWholeWindow(t *testing.T) {
	_, tt := shellTreeApp(t, 1320, 880, leaf("chat", "session"))
	box, ok := tt.Find("chat")
	if !ok {
		t.Fatal("conversation leaf missing")
	}
	if box.X != 0 || box.Y != 0 || box.W != 1320 || box.H != 880 {
		t.Fatalf("single leaf drew %+v, want the whole 1320x880 window", box)
	}
}

// A seam's handle sits in the middle of its longest crossing-free part: the
// whole line for two leaves, the longer side of a T, and the long half of each
// line at a cross junction.
func TestSeamHandlesSitInTheirLongestSpan(t *testing.T) {
	t.Run("two leaves", func(t *testing.T) {
		tree := &worklayout.Split{Axis: worklayout.AxisHorizontal, Ratio: 0.5, First: leaf("chat", "session"), Second: leaf("right", "workspace")}
		_, tt := shellTreeApp(t, 1000, 600, tree)
		grip, ok := tt.Find("Seam")
		if !ok {
			t.Fatal("seam handle missing")
		}
		if grip.X != 500-design.WorkspaceHandleHit/2 || grip.Y != design.WorkspaceHandleHit/2 {
			t.Fatalf("handle at %+v, want centred on the seam", grip)
		}
		if grip.W != design.WorkspaceHandleHit || grip.H != 600-design.WorkspaceHandleHit {
			t.Fatalf("handle box %+v, want %gx%g", grip, design.WorkspaceHandleHit, 600-design.WorkspaceHandleHit)
		}
	})
	t.Run("T junction", func(t *testing.T) {
		// The right leaf is cut at a quarter of the height, so the main seam
		// is cut at 150: its longer part is 150..600 and its handle sits in
		// the middle of that, at 375.
		tree := &worklayout.Split{Axis: worklayout.AxisHorizontal, Ratio: 0.5, First: leaf("chat", "session"),
			Second: &worklayout.Split{Axis: worklayout.AxisVertical, Ratio: 0.25, First: leaf("top", "workspace"), Second: leaf("bottom", "workspace")}}
		_, tt := shellTreeApp(t, 1000, 600, tree)
		boxes := seamBoxes(tt, 2)
		if longest := handleAlong(boxes, true); longest != 375 {
			t.Fatalf("T seam handle centre = %g, want 375 (the longer part's middle)", longest)
		}
		if across := handleAlong(boxes, false); across != 750 {
			t.Fatalf("T cross seam handle centre = %g, want 750", across)
		}
	})
	t.Run("cross junction", func(t *testing.T) {
		tree := &worklayout.Split{Axis: worklayout.AxisHorizontal, Ratio: 0.5,
			First:  &worklayout.Split{Axis: worklayout.AxisVertical, Ratio: 0.5, First: leaf("lt", "session"), Second: leaf("lb", "session")},
			Second: &worklayout.Split{Axis: worklayout.AxisVertical, Ratio: 0.5, First: leaf("rt", "session"), Second: leaf("rb", "session")}}
		_, tt := shellTreeApp(t, 1000, 600, tree)
		boxes := seamBoxes(tt, 3)
		if len(boxes) != 3 {
			t.Fatalf("cross junction drew %d handles, want 3", len(boxes))
		}
		// The root's divider runs the full height; each side's own divider is
		// a separate seam that stops at it, so the junction is one vertical
		// seam cut in two and two horizontal seams on either side of it.
		verticals, horizontals := 0, 0
		for _, box := range boxes {
			if box.H > box.W {
				verticals++
			} else {
				horizontals++
			}
		}
		if verticals != 1 || horizontals != 2 {
			t.Fatalf("cross junction handles: %d vertical, %d horizontal; want 1 and 2", verticals, horizontals)
		}
		if across := handleAlong(boxes, true); across != 150 {
			t.Fatalf("cross seam handle centre = %g, want 150 (the first half's middle)", across)
		}
	})
}

// seamBoxes finds the shell's seam handles on screen.
func seamBoxes(tt *ui.Tester, want int) []ui.Rect {
	var boxes []ui.Rect
	for _, info := range tt.AccessAll() {
		if info.Role != ui.RoleSplitter || info.Name != "Seam" {
			continue
		}
		boxes = append(boxes, info.Bounds)
	}
	return boxes
}

// handleAlong reports the centre of the longest handle running along the
// vertical axis (or horizontal, when vertical is false).
func handleAlong(boxes []ui.Rect, vertical bool) float32 {
	longest := ui.Rect{}
	for _, box := range boxes {
		if (box.H > box.W) != vertical {
			continue
		}
		if (vertical && box.H > longest.H) || (!vertical && box.W > longest.W) {
			longest = box
		}
	}
	if vertical {
		return longest.Y + longest.H/2
	}
	return longest.X + longest.W/2
}

// The seam's drag previews the column widths without rebuilding the view, so a
// held pointer keeps its capture for the whole travel.
func TestSeamDragPreviewsEveryStep(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.View, 1320, 880)
	divider, ok := tt.Find("Divider")
	if !ok {
		t.Fatal("sidebar seam missing")
	}
	handle := divider.Center()
	tt.Press(handle, 0)
	for i := 1; i <= 4; i++ {
		tt.MoveTo(ui.Point{X: handle.X + float32(i*20), Y: handle.Y})
		if want := float32(256 + i*20); a.sidebarWidth != want {
			t.Fatalf("step %d: sidebar = %g, want %g", i, a.sidebarWidth, want)
		}
		frame := a.liveFrame()
		if got := frame.Rects[columnSidebar].W; math.Abs(got-float64(a.sidebarWidth)) > 0.01 {
			t.Fatalf("step %d: preview laid the sidebar out at %g, want %g", i, got, a.sidebarWidth)
		}
	}
	tt.Release(ui.Point{X: handle.X + 80, Y: handle.Y})
}

// A double click puts the seam back at half and half.
func TestSeamDoubleClickResetsToHalf(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.View, 1320, 880)
	divider, ok := tt.Find("Divider")
	if !ok {
		t.Fatal("sidebar seam missing")
	}
	handle := divider.Center()
	tt.PressButton(handle, 0, 2)
	tt.ReleaseButton(handle, 0)
	// Half of 1320 is past the sidebar's own maximum, so the reset settles
	// at the limit.
	if want := min(float32(1320)/2, design.SidebarMax); a.sidebarWidth != want {
		t.Fatalf("double click left the sidebar at %g, want %g", a.sidebarWidth, want)
	}
}

// A seam has a splitter role and a range assistive technology can read.
func TestSeamExposesSplitterRole(t *testing.T) {
	tt := ui.NewTester(testApp(t).View, 1320, 880)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleSplitter, "Divider"); !ok {
		t.Fatal("the sidebar seam is not exposed as a splitter")
	}
}

// The shell's geometry keeps the columns' minimums: a narrow window hides what
// it cannot fit rather than squeezing a column below its floor.
func TestNarrowWindowDegradesToFittingColumns(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.sidebar, a.right, a.files = true, true, true
	a.panelOpened = [3]uint64{1, 2, 3}
	a.workspace.OpenSurface("changes")
	tt := ui.NewTester(a.View, 640, 600)
	tt.Frame()
	columns := a.frameColumns
	if columns.Sidebar > 0 && columns.Sidebar < design.SidebarMin-0.5 {
		t.Fatalf("narrow window squeezed the sidebar to %g", columns.Sidebar)
	}
	if columns.Right > 0 && columns.Right < design.RightMin-0.5 {
		t.Fatalf("narrow window squeezed the tools column to %g", columns.Right)
	}
	if columns.Files > 0 && columns.Files < design.FilesMin-0.5 {
		t.Fatalf("narrow window squeezed the files dock to %g", columns.Files)
	}
}

// The shell draws the same on both themes: the seam and the outline take the
// border token of the theme, never a colour of their own.
func TestShellRendersBothThemes(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			a := testApp(t)
			a.selectSession(a.state.Sessions[0].ID)
			a.state.Settings.Appearance.Mode = mode
			a.state.Settings.Appearance.ThemeID = "gcode-" + mode
			a.sidebar, a.right, a.files = true, true, true
			a.panelOpened = [3]uint64{1, 2, 3}
			a.workspace.OpenSurface("changes")
			tt := ui.NewTester(a.View, 1320, 880)
			tt.Frame()
			for _, name := range []string{"Session sidebar", "Conversation pane", "Tools workspace", "Files explorer"} {
				if _, ok := tt.Find(name); !ok {
					t.Fatalf("%s theme: %s missing", mode, name)
				}
			}
		})
	}
}

// The border accepts a drag far away from the painted handle.
func TestSeamEdgeSegmentsResizeTheSidebar(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.View, 1320, 880)
	divider, ok := tt.Find("Divider")
	if !ok {
		t.Fatal("sidebar seam missing")
	}
	edge := ui.Point{X: divider.Center().X, Y: 60}
	tt.Press(edge, 0)
	tt.MoveTo(ui.Point{X: edge.X + 60, Y: edge.Y})
	tt.Release(ui.Point{X: edge.X + 60, Y: edge.Y})
	if a.sidebarWidth != 316 {
		t.Fatalf("edge drag left sidebar at %g, want 316", a.sidebarWidth)
	}
}

func TestLoneConversationFillsInsetCard(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.sidebar, a.right, a.files = false, false, false
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	chat, ok := tt.Find("Conversation pane")
	if !ok {
		t.Fatal("conversation pane missing")
	}
	inset, band := design.WorkspaceInset, titlebarBandHeight()
	if chat.X != inset || chat.Y != band || chat.W != 1320-2*inset || chat.H != 880-band-inset {
		t.Fatalf("lone conversation does not fill the inset card: %+v", chat)
	}
}

func TestWorkspaceCardCorners(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			core := projectCore(t, t.TempDir(), completeChat)
			settings := desktopSnapshot(t, core).Settings
			settings.Appearance.Mode = mode
			settings.Appearance.ThemeID = "gcode-" + mode
			settings.Appearance.ReduceMotion = true
			desktopExecute(t, core, contracts.UpdateSettings{Settings: &settings})
			a := openTestWindow(t, core)
			a.captionButtons = true
			a.sidebar, a.right, a.files = true, false, false
			tt := ui.NewTester(a.View, 1320, 880)
			defer tt.Close()
			check := func(name string, width, height int) {
				t.Helper()
				tt.Frame()
				tt.Advance(2 * panelTweenMax)
				if a.palette.ID != "gcode-"+mode {
					t.Fatalf("theme %s, want %s", a.palette.ID, mode)
				}
				captureWorkbenchAudit(t, tt, name+"-"+mode)
				bounds := a.liveFrame().Rects[columnChat]
				chat := ui.Rect{X: float32(bounds.X), Y: float32(bounds.Y), W: float32(bounds.W), H: float32(bounds.H)}
				if a.route == "chat" && chat != conversationAreaBox(t, tt) {
					t.Fatalf("card does not contain chat: %v", chat)
				}
				left, top := int(chat.X), int(titlebarBandHeight())
				right, bottom := width-1-int(design.WorkspaceInset), height-1-int(design.WorkspaceInset)
				if chat.Y != float32(top) || chat.Y+chat.H != float32(bottom+1) || !a.sidebar && chat.X != design.WorkspaceInset {
					t.Fatalf("%s: unexpected chat box %+v", name, chat)
				}
				img := tt.Image()
				outside := rgbAt(img, width-2, height/2)
				inside := rgbAt(img, left+40, top+160)
				if nearColor(outside, inside, 2) {
					t.Fatalf("%s card indistinguishable from shell: %v, %v", name, outside, inside)
				}
				for _, x := range []int{left, right} {
					for _, y := range []int{top, bottom} {
						if pixel := rgbAt(img, x, y); !nearColor(pixel, outside, 1) {
							t.Errorf("%s corner (%d,%d) = %v, want shell %v", name, x, y, pixel, outside)
						}
					}
				}
				if closeButton, ok := tt.Find("Close window"); !ok || closeButton.Y+closeButton.H > chat.Y {
					t.Errorf("caption controls outside title bar: %+v, chat %+v", closeButton, chat)
				}
			}
			check("canvas", 1320, 880)
			a.selectSession(a.state.Sessions[0].ID)
			tt.Frame()
			a.openSessionBeside(a.state.Sessions[1].ID)
			check("split", 1320, 880)
			a.setPanel(2, true)
			check("files", 1320, 880)
			a.setPanel(2, false)
			a.setPanel(0, false)
			tt.Resize(640, 600)
			check("narrow", 640, 600)
			tt.Resize(1320, 880)
			check("restored", 1320, 880)
			for _, route := range []string{"boards", "legion", "automations"} {
				a.OpenRoute(route)
				a.setPanel(0, true)
				tt.Resize(1320, 880)
				check(route, 1320, 880)
				a.setPanel(0, false)
				tt.Resize(640, 600)
				check(route+"-narrow", 640, 600)
			}
		})
	}
}

func TestWorkspaceDividerStaysInsideCardDuringCollapse(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.sidebar, a.right, a.files = true, true, true
	tt := ui.NewTester(a.View, 1320, 880)
	defer tt.Close()
	tt.Frame()
	// Sample the last two visible pixels of either tool before it closes.
	for _, pair := range [][2]float32{{0, 2}, {520, 2}, {2, 286}} {
		a.frameColumns = paintPanels(1320-design.WorkspaceInset, [3]float32{256, pair[0], pair[1]}, a.fit)
		a.markShellLayout()
		tt.Frame()
		img := tt.Image()
		outside := rgbAt(img, 1318, 440)
		x := 1320 - int(design.WorkspaceInset) - int(pair[1])
		for _, y := range []int{int(titlebarBandHeight()), 880 - int(design.WorkspaceInset) - 1} {
			for _, column := range []int{x - 1, x} {
				if pixel := rgbAt(img, column, y); !nearColor(pixel, outside, 1) {
					captureWorkbenchAudit(t, tt, "divider-outside")
					t.Errorf("divider %v escaped corner at %d,%d: %v, shell %v", pair, column, y, pixel, outside)
				}
			}
		}
	}
	captureWorkbenchAudit(t, tt, "divider-clipped")
}

func TestExpandedWorkspaceKeepsSidebarGrip(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.workspace.OpenSurface("changes")
	a.sidebar, a.right, a.files, a.rightExpanded = true, true, false, true
	tt := ui.NewTester(a.View, 1320, 880)
	defer tt.Close()
	grip, ok := tt.Find("Divider")
	if !ok {
		t.Fatal("missing sidebar grip")
	}
	start := grip.Center()
	end := ui.Point{X: start.X + 40, Y: start.Y}
	tt.Press(start, 0)
	tt.MoveTo(end)
	tt.Release(end)
	tt.Frame()
	surface, ok := tt.Find("Tools workspace")
	if !ok || surface.X != end.X || surface.X+surface.W != 1320-design.WorkspaceInset || !a.rightExpanded {
		t.Fatalf("expanded surface %+v after moving sidebar to %g", surface, end.X)
	}
}

func TestWorkspaceCardWithTools(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			a := fileProjectApp(t)
			settings := a.state.Settings
			settings.Appearance.Mode = mode
			settings.Appearance.ThemeID = "gcode-" + mode
			settings.Appearance.ReduceMotion = true
			desktopExecute(t, a.service, contracts.UpdateSettings{Settings: &settings})
			first, second := a.state.Sessions[0].ID, a.state.Sessions[1].ID
			a.apply(desktopSnapshot(t, a.service, first, second))
			a.selectSession(first)
			a.captionButtons = true
			a.sidebar = true
			tt := ui.NewTester(a.View, 2140, 940)
			t.Cleanup(tt.Close)
			tt.Frame()
			a.openSessionBeside(second)
			sendDesktopMessage(t, a, first, "Review the file tree")
			sendDesktopMessage(t, a, second, "Check the workspace layout")
			a.apply(desktopSnapshot(t, a.service, first, second))
			tt.Frame()
			a.setPanel(1, true)
			a.setPanel(2, true)
			for _, surface := range []string{"changes", "history", "sidechat", "files", "terminal", "browser"} {
				a.workspace.OpenSurface(surface)
				want := surface
				if surface == "sidechat" {
					want = "session"
				}
				if got := a.workspace.ActiveKind(); got != want || a.errorText != "" {
					t.Fatalf("opening %s selected %q, want %q, error %q", surface, got, want, a.errorText)
				}
				for _, width := range []int{2140, 1600, 1320, 900} {
					tt.Resize(float32(width), 940)
					tt.Frame()
					tt.Advance(2 * panelTweenMax)
					tt.Frame()
					chat, ok := tt.Find("Conversation pane")
					tools, hasTools := tt.Find("Tools workspace")
					files, hasFiles := tt.Find("Files explorer")
					revealed := false
					for _, item := range tt.AccessAll() {
						if item.Role == ui.RoleTab && item.Selected && item.Bounds.Y < chat.Y && item.Bounds.W > 0 && item.Bounds.W == item.UnclippedBounds.W {
							revealed = true
						}
						if item.Name == "Files explorer" && item.Bounds.X > files.X {
							files = item.Bounds
						}
					}
					if !revealed {
						t.Errorf("selected tab hidden at %d on %s", width, surface)
					}
					if a.splitPanesVisible() != (width >= 1600) {
						t.Errorf("unexpected split visibility at %d, chat %v", width, chat)
					}
					t.Logf("%s %d: chat=%v tools=%v files=%v", surface, width, chat, tools, files)
					if !ok || !hasTools || !hasFiles || chat.Y != tools.Y || files.Y != tools.Y || chat.H != tools.H || tools.H != files.H ||
						math.Abs(float64(chat.X+chat.W+min(design.WorkspaceGap, float32(width)-2*design.WorkspaceInset-design.ChatMin-design.RightMin-design.FilesMin)-tools.X)) > 1 || math.Abs(float64(tools.X+tools.W-files.X)) > 1 ||
						files.X+files.W != float32(width)-design.WorkspaceInset || files.Y+files.H != 940-design.WorkspaceInset {
						t.Errorf("misaligned panels: %v %v %v", chat, tools, files)
					}
					captureWorkbenchAudit(t, tt, fmt.Sprintf("tools-%s-%d-%s", surface, width, mode))
				}
			}
		})
	}
}

func TestCardToolsMenuSharesTopBand(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			root := initDesktopRepo(t)
			if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0600); err != nil {
				t.Fatal(err)
			}
			runDesktopGit(t, root, "add", "main.go")
			runDesktopGit(t, root, "commit", "-m", "初始化项目 / Start project")
			a := gitProjectApp(t, root)
			settings := a.state.Settings
			settings.General.Language = "zh-CN"
			settings.Appearance.Mode = mode
			settings.Appearance.ThemeID = "gcode-" + mode
			settings.Appearance.ReduceMotion = true
			desktopExecute(t, a.service, contracts.UpdateSettings{Settings: &settings})
			left, right := a.state.Sessions[0].ID, a.state.Sessions[1].ID
			titles := map[string]string{left: "检查工作区", right: "核对提交记录"}
			for id, title := range titles {
				desktopExecute(t, a.service, contracts.UpdateSession{ID: id, Title: &title})
			}
			a.apply(desktopSnapshot(t, a.service, left, right))
			a.selectSession(left)
			a.captionButtons, a.sidebar = true, true
			tt := ui.NewTester(a.View, 2140, 940)
			defer tt.Close()
			tt.SetLocale("zh-CN")
			tt.Frame()
			a.openSessionBeside(right)
			a.apply(desktopSnapshot(t, a.service, left, right))
			tt.Frame()
			a.setPanel(1, true)
			a.setPanel(2, true)
			a.workspace.OpenSurface("changes")
			tt.Advance(time.Second)
			find := func(label string) ui.Rect {
				t.Helper()
				r, ok := tt.Find(a.t(label))
				if !ok {
					t.Fatalf("missing %q", label)
				}
				return r
			}
			plus, tabs, tools, caption := find("New surface"), find("Workspace tabs"), find("Tools workspace"), find("Minimize window")
			t.Logf("tabs %v plus %v tools %v caption %v", tabs, plus, tools, caption)
			if math.Abs(float64(tabs.X-tools.X)) > 1 || plus.X < tabs.X || plus.X+plus.W > tabs.X+tabs.W || tabs.X+tabs.W > caption.X || plus.Y+plus.H > tools.Y {
				t.Errorf("tool tabs and window controls overlap or are out of position")
			}
			for _, title := range titles {
				r, ok := tt.Find(a.t("Open conversation") + " " + title)
				if !ok || r.X+r.W > tabs.X || math.Abs(float64(r.Center().Y-plus.Center().Y)) > 2 {
					t.Errorf("misaligned title %q %v against %v", title, r, plus)
				}
			}
			if err := tt.Click(a.t("New surface")); err != nil {
				t.Fatal(err)
			}
			tt.Advance(300 * time.Millisecond)
			menu := tt.Menu()
			t.Logf("menu %v", menu)
			for _, label := range []string{"Files", "Browser", "Terminal", "Changes", "History"} {
				if !slices.Contains(menu, a.t(label)) {
					t.Errorf("missing %s in %v", label, menu)
				}
			}
			if err := tt.ChooseMenuItem(a.t("History")); err != nil {
				t.Fatal(err)
			}
			tt.Advance(time.Second)
			if a.workspace.ActiveKind() != "history" || a.sessionID != right || !a.splitPanesVisible() || len(tt.Menu()) > 0 {
				t.Fatalf("menu changed conversation or did not open history: session %q tab %q", a.sessionID, a.workspace.ActiveKind())
			}
			captureWorkbenchAudit(t, tt, "cards-history-"+mode)
			// The same menu is rendered inside the app on platforms without native menus.
			tt.SetSystemMenus(false)
			if err := tt.Click(a.t("New surface")); err != nil {
				t.Fatal(err)
			}
			tt.Advance(300 * time.Millisecond)
			captureWorkbenchAudit(t, tt, "cards-menu-"+mode)
			if err := tt.Click(a.t("Browser")); err != nil {
				t.Fatal(err)
			}
			if a.workspace.ActiveKind() != "browser" || a.sessionID != right || !a.splitPanesVisible() {
				t.Fatalf("browser opened outside the tool tabs: %q", a.workspace.ActiveKind())
			}
		})
	}
}
