package desktop

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
)

// fileRowCenter finds a workbench file row inside the files dock and returns
// the point a drag grabs it at.
func fileRowCenter(t *testing.T, tt *ui.Tester, name string) ui.Point {
	t.Helper()
	explorer, ok := tt.Find("Files explorer")
	if !ok {
		t.Fatalf("files explorer missing: %v", tt.Texts())
	}
	row, ok := tt.Find(name)
	if !ok {
		t.Fatalf("file row %q missing: %v", name, tt.Texts())
	}
	if row.X < explorer.X-1 || row.X+row.W > explorer.X+explorer.W+1 ||
		row.Y < explorer.Y-1 || row.Y+row.H > explorer.Y+explorer.H+1 {
		t.Fatalf("file row %q at %+v sits outside the files explorer %+v", name, row, explorer)
	}
	return row.Center()
}

// projectFiles makes the fixture conversations use the project's files, so
// the workbench shows the project's real rows (directories and files) in the
// files dock.
func projectFiles(t *testing.T, a *App) {
	t.Helper()
	next := a.state
	next.Sessions = slices.Clone(next.Sessions)
	for i := range next.Sessions {
		next.Sessions[i].CWD = ""
	}
	next.Revision++
	a.apply(next)
}

// splitWithFilesDock opens two conversation leaves beside the files dock, so
// the workbench's real file rows can be dragged onto the leaves.
func splitWithFilesDock(t *testing.T, width, height float32) (*App, *ui.Tester, []worklayout.Leaf) {
	t.Helper()
	a := fileProjectApp(t)
	secondID := a.state.Sessions[1].ID
	a.selectSession(a.state.Sessions[0].ID)
	projectFiles(t, a)
	a.sidebar = false
	a.files = true
	tt := ui.NewTester(a.View, width, height)
	tt.Frame()
	a.openSessionBeside(secondID)
	tt.Frame()
	a.files = true
	a.refreshPanelLayout()
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 2 {
		t.Fatalf("fixture opened %d leaves, want 2", len(leaves))
	}
	return a, tt, leaves
}

// hasAccessBox reports whether assistive technology sees role/name at exactly
// the given box, which is how a hidden handle is told from a visible one.
func hasAccessBox(tt *ui.Tester, role ui.AccessRole, name string, want ui.Rect) bool {
	for _, info := range tt.AccessAll() {
		if info.Role != role || info.Name != name {
			continue
		}
		b := info.Bounds
		if math.Abs(float64(b.X-want.X)) < .6 && math.Abs(float64(b.Y-want.Y)) < .6 &&
			math.Abs(float64(b.W-want.W)) < .6 && math.Abs(float64(b.H-want.H)) < .6 {
			return true
		}
	}
	return false
}

// A center drop on the active leaf updates the composer editor as well as the
// draft: the chip is on screen before the next keystroke, and typing afterwards
// keeps it instead of writing the old document back over the draft (section 8).
func TestActiveLeafDropSyncsComposerPrompt(t *testing.T) {
	a := testApp(t)
	secondID := a.state.Sessions[1].ID
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	a.selectSession(a.state.Sessions[0].ID)
	tt.Frame()
	if err := tt.Click("Message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("first ")
	tt.Frame()
	row, _ := a.sessionByID(secondID)
	area := conversationAreaBox(t, tt)
	tcPaneDrag(tt, sidebarGrip(t, tt, row.Title), area.Center())
	tt.Frame()
	ref := contracts.PromptReference{Kind: "session", ID: secondID, Label: row.Title}
	prompt := &a.prompt
	if !promptHasReference(prompt.raw, ref) {
		t.Fatalf("composer editor holds %q right after the drop, want the reference %q", prompt.raw, ref.Markdown())
	}
	if !strings.Contains(prompt.raw, "first ") {
		t.Fatalf("composer editor lost the prose that was there: %q", prompt.raw)
	}
	chips := 0
	for _, run := range prompt.doc.Text().Runs(0, prompt.doc.Text().Len()) {
		if run.Attributes.Attachment != nil && run.Attributes.Tag == ref.Markdown() {
			chips++
		}
	}
	if chips != 1 {
		t.Fatalf("the composer document holds %d chips for the reference, want 1", chips)
	}
	// Typing afterwards keeps the reference: the editor never writes the
	// document it had before the drop back over the draft.
	if err := tt.Click("Message"); err != nil {
		t.Fatal(err)
	}
	tt.Type(" after")
	tt.Frame()
	if !strings.Contains(a.draft, " after") || !promptHasReference(a.draft, ref) {
		t.Fatalf("typing after the drop lost the reference: %q", a.draft)
	}
	if !promptHasReference(prompt.raw, ref) {
		t.Fatalf("the composer editor lost the reference after typing: %q", prompt.raw)
	}
}

// A real workbench file drag and a real directory drag become PromptReference
// chips in a split conversation leaf, both over the transcript and over the
// composer, never the plain " @path" mention (sections 6-8).
func TestSplitLeafFileAndDirectoryDropsInsertReferences(t *testing.T) {
	a, tt, _ := splitWithFilesDock(t, 1900, 900)
	active := a.paneRegion().active
	box := paneLeafBox(a, active)

	// A file dropped on the leaf's transcript center is a center reference.
	fileRef := contracts.PromptReference{Kind: "file", ID: "go.mod", Label: "go.mod"}
	center := ui.Point{X: float32(box.X) + float32(box.W)/2, Y: float32(box.Y) + float32(box.H)*.4}
	tcPaneDrag(tt, fileRowCenter(t, tt, "go.mod"), center)
	tt.Frame()
	if !promptHasReference(a.draft, fileRef) {
		t.Fatalf("the file drop left the draft %q, want the file reference %q", a.draft, fileRef.Markdown())
	}
	if strings.Contains(a.draft, " @go.mod") {
		t.Fatalf("the file drop arrived as plain mention text: %q", a.draft)
	}
	if !promptHasReference(a.prompt.raw, fileRef) {
		t.Fatalf("the composer editor holds %q, want the file chip", a.prompt.raw)
	}

	// A directory dropped over the composer is the same reference, with the
	// leaf's center preview following the pointer instead of disappearing.
	input, ok := tt.Find("Message")
	if !ok {
		t.Fatal("composer input missing")
	}
	from := fileRowCenter(t, tt, "resources")
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
	tt.MoveTo(input.Center())
	tt.Frame()
	if drop := a.paneDrop(); !drop.Active || drop.Target != active || drop.Zone != worklayout.ZoneCenter || drop.Disabled {
		t.Fatalf("a directory over the composer resolved %+v, want an enabled center preview on the active leaf", drop)
	}
	tt.Advance(paneDropDelay + 50*time.Millisecond)
	tt.Frame()
	if drop := a.paneDrop(); !drop.Visible {
		t.Fatalf("the directory preview never showed over the composer: %+v", drop)
	}
	tt.Release(input.Center())
	tt.Frame()
	dirRef := contracts.PromptReference{Kind: "file", ID: "resources", Label: "resources"}
	if !promptHasReference(a.draft, dirRef) {
		t.Fatalf("the directory drop left the draft %q, want the directory reference %q", a.draft, dirRef.Markdown())
	}
	if strings.Contains(a.draft, " @resources") {
		t.Fatalf("the directory drop arrived as plain mention text: %q", a.draft)
	}
	if !promptHasReference(a.prompt.raw, dirRef) {
		t.Fatalf("the composer editor holds %q, want the directory chip", a.prompt.raw)
	}
}

func TestSingleLeafComposerInsertsFileReference(t *testing.T) {
	a := fileProjectApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	projectFiles(t, a)
	a.sidebar = false
	a.files = true
	tt := ui.NewTester(a.View, 1500, 880)
	tt.Frame()
	input, ok := tt.Find("Message")
	if !ok {
		t.Fatal("composer input missing")
	}
	tcPaneDrag(tt, fileRowCenter(t, tt, "go.mod"), input.Center())
	tt.Frame()
	ref := contracts.PromptReference{Kind: "file", ID: "go.mod", Label: "go.mod"}
	if a.draft != ref.Markdown() {
		t.Fatalf("file reference missing: %q", a.draft)
	}
}

// A directory reference has a keyboard path too (section 11): the "@" picker
// offers directories and Enter inserts the same file reference chip a drop
// makes.
func TestDirectoryReferenceFromAtPicker(t *testing.T) {
	a := testApp(t)
	a.projectID = "project"
	a.state.Files = []contracts.File{{ID: "dir-docs", ProjectID: "project", Name: "docs", Path: "docs", Kind: "directory"}}
	a.state.Sessions = []contracts.Session{{ID: "current", Title: "Current", ProjectID: "project"}}
	a.draft = ""
	sends, stops := 0, 0
	tt := promptTester(t, a, 600, &sends, &stops)
	if err := tt.Click("Draft"); err != nil {
		t.Fatal(err)
	}
	tt.Type("@docs")
	ref := contracts.PromptReference{Kind: "file", ID: "docs", Label: "docs"}
	if !a.prompt.open || len(a.prompt.choices) != 1 || a.prompt.choices[0].ref != ref {
		t.Fatalf("the @ picker did not offer the directory: open=%v choices=%+v", a.prompt.open, a.prompt.choices)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if sends != 0 || !promptHasReference(a.draft, ref) {
		t.Fatalf("the keyboard directory reference landed as %q (sends %d)", a.draft, sends)
	}
}

// A committed conversation seam leaves no drag origin: Escape afterwards keeps
// the committed ratio and reaches the running conversation instead of being
// swallowed by the finished drag (sections 4 and 11).
func TestCommittedSeamKeepsItsRatioAndEscapeStopsTheRun(t *testing.T) {
	a, tt, _ := splitTestApp(t)
	divider, ok := tt.Find("Conversation divider")
	if !ok {
		t.Fatal("the conversation seam has no handle")
	}
	start := divider.Center()
	tt.Press(start, 0)
	tt.MoveTo(ui.Point{X: start.X + 120, Y: start.Y})
	tt.Release(ui.Point{X: start.X + 120, Y: start.Y})
	tt.Frame()
	committed, ok := worklayout.SplitRatio(a.paneRegion().tree, nil)
	if !ok || committed <= .5 {
		t.Fatalf("the drag did not commit a new ratio: %g", committed)
	}
	if a.dragOrigin.known || a.paneSeam.active {
		t.Fatalf("a committed seam drag left state behind: origin=%v seam=%+v", a.dragOrigin.known, a.paneSeam)
	}
	a.state.Settings.General.StopWithEscape = true
	setSessionStatus(a, contracts.Working)
	tt.Frame()
	if err := tt.Click("Message"); err != nil {
		t.Fatal(err)
	}
	holdDesktopJobs(t, a)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if got, _ := worklayout.SplitRatio(a.paneRegion().tree, nil); math.Abs(got-committed) > 1e-6 {
		t.Fatalf("Escape after the commit restored the ratio to %g, want %g", got, committed)
	}
	stopped := false
	for _, command := range queuedOperations[contracts.StopMessage](a) {
		if command.SessionID == a.sessionID && command.RunID == "active" {
			stopped = true
		}
	}
	if !stopped {
		t.Fatal("Escape after the seam commit was swallowed instead of stopping the run")
	}
}

// A committed shell seam and a keyboard step forget their origin too: Escape
// afterwards never moves a width that already settled.
func TestCommittedShellSeamKeepsItsWidthOnEscape(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	divider, ok := tt.Find("Divider")
	if !ok {
		t.Fatal("sidebar divider missing")
	}
	start := divider.Center()
	tt.Press(start, 0)
	tt.MoveTo(ui.Point{X: start.X + 60, Y: start.Y})
	tt.Release(ui.Point{X: start.X + 60, Y: start.Y})
	tt.Frame()
	committed := a.sidebarWidth
	if committed <= 256 {
		t.Fatalf("the shell seam drag did not commit: %g", committed)
	}
	if a.dragOrigin.known || a.seamDrag.active {
		t.Fatalf("a committed shell seam drag left state behind: origin=%v seam=%+v", a.dragOrigin.known, a.seamDrag)
	}
	if a.cancelPaneDrag() {
		t.Fatal("Escape claimed a committed shell seam drag")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.sidebarWidth != committed {
		t.Fatalf("Escape restored a committed width: %g, want %g", a.sidebarWidth, committed)
	}
	// A keyboard step is one committed change as well.
	if err := tt.Focus("Divider"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	stepped := a.sidebarWidth
	if stepped <= committed {
		t.Fatalf("the keyboard step did not widen the sidebar: %g from %g", stepped, committed)
	}
	if a.dragOrigin.known {
		t.Fatal("a keyboard step left a drag origin behind")
	}
	if a.cancelPaneDrag() || a.sidebarWidth != stepped {
		t.Fatalf("Escape restored a keyboard step: width %g, want %g", a.sidebarWidth, stepped)
	}
	// A keyboard step taken while a seam drag is still held is one committed
	// move too: it drops the drag's origin, so Escape afterwards keeps the
	// stepped width instead of restoring the width the drag started from.
	tt.Frame()
	divider, ok = tt.Find("Divider")
	if !ok {
		t.Fatal("sidebar divider missing before the held drag")
	}
	start = divider.Center()
	tt.Press(start, 0)
	tt.MoveTo(ui.Point{X: start.X + 60, Y: start.Y})
	tt.Frame()
	held := a.sidebarWidth
	if !a.dragOrigin.known || held <= stepped {
		t.Fatalf("the held drag recorded no origin or moved nothing: origin=%v width=%g (from %g)", a.dragOrigin.known, held, stepped)
	}
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	advanced := a.sidebarWidth
	if a.dragOrigin.known || advanced <= held {
		t.Fatalf("a keyboard step during a held drag left the drag origin behind: origin=%v width=%g (held %g)", a.dragOrigin.known, advanced, held)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.sidebarWidth != advanced || a.cancelPaneDrag() {
		t.Fatalf("Escape restored a width already stepped during the drag: %g, want %g", a.sidebarWidth, advanced)
	}
	tt.Release(ui.Point{X: start.X + 60, Y: start.Y})
	tt.Frame()
	if a.sidebarWidth != advanced {
		t.Fatalf("releasing the held drag moved the stepped width: %g, want %g", a.sidebarWidth, advanced)
	}
}

// While a payload is dragged, the shell's seam handle yields the pointer to the
// leaf below it (sections 4 and 6): a drop aimed at the leaf edge where the
// handle sits still resolves the band, shows its preview and splits the leaf.
func TestPayloadWinsOverShellSeamHandle(t *testing.T) {
	a := testApp(t)
	secondID := a.state.Sessions[1].ID
	a.selectSession(a.state.Sessions[0].ID)
	a.sidebar, a.right, a.files = true, true, true
	a.panelOpened = [3]uint64{1, 2, 3}
	a.workspace.OpenSurface("changes")
	tt := ui.NewTester(a.View, 2000, 900)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 1 {
		t.Fatalf("fixture opened %d leaves, want 1", len(leaves))
	}
	var handle ui.Rect
	for _, seam := range a.liveSeams() {
		if seam.Key != string(columnRight) {
			continue
		}
		if box, ok := seamHandleHit(worklayout.HandleSegment(seam.Line, seam.Crossings)); ok {
			handle = box
		}
	}
	if handle.W == 0 && handle.H == 0 {
		t.Fatal("the conversation/tools seam has no handle")
	}
	// The handle's half that overlaps the conversation leaf: this is the
	// coordinate where the handle used to swallow the drop.
	target := ui.Point{X: handle.Center().X - 2, Y: handle.Center().Y}
	if !hasAccessBox(tt, ui.RoleSplitter, "Divider", handle) {
		t.Fatalf("the shell seam handle %+v is not on screen at rest", handle)
	}
	row, _ := a.sessionByID(secondID)
	from := sidebarGrip(t, tt, row.Title)
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
	tt.MoveTo(target)
	tt.Frame()
	if hasAccessBox(tt, ui.RoleSplitter, "Divider", handle) {
		t.Fatal("the shell seam handle stayed on screen while a payload was dragged")
	}
	drop := a.paneDrop()
	if !drop.Active || drop.Target != leaves[0].ID || drop.Zone != worklayout.ZoneRight || drop.Disabled {
		t.Fatalf("payload on the seam handle resolved %+v, want the leaf's enabled right band", drop)
	}
	tt.Advance(paneDropDelay + 50*time.Millisecond)
	tt.Frame()
	if got := a.paneDrop(); !got.Visible {
		t.Fatalf("the preview never showed over the seam handle: %+v", got)
	}
	tt.Release(target)
	tt.Frame()
	if after := worklayout.Leaves(a.paneRegion().tree); len(after) != 2 {
		t.Fatalf("the drop on the seam handle left %d leaves, want 2", len(after))
	}
}

// conversationTee is a three-leaf T tree: one full-height leaf beside two
// stacked ones.
func conversationTee() worklayout.Tree {
	leaf := func(id string) *worklayout.Leaf {
		return &worklayout.Leaf{Kind: worklayout.PaneKindSession, ID: worklayout.PaneID(id)}
	}
	tree := &worklayout.Split{Axis: worklayout.AxisHorizontal, Ratio: .5,
		First: leaf("conversation-1"),
		Second: &worklayout.Split{Axis: worklayout.AxisVertical, Ratio: .5,
			First: leaf("conversation-2"), Second: leaf("conversation-3")},
	}
	return tree
}

// conversationCross is a four-leaf cross tree: both sides split top and bottom.
func conversationCross() worklayout.Tree {
	leaf := func(id string) *worklayout.Leaf {
		return &worklayout.Leaf{Kind: worklayout.PaneKindSession, ID: worklayout.PaneID(id)}
	}
	column := func(top, bottom string) worklayout.Tree {
		return &worklayout.Split{Axis: worklayout.AxisVertical, Ratio: .5, First: leaf(top), Second: leaf(bottom)}
	}
	tree := &worklayout.Split{Axis: worklayout.AxisHorizontal, Ratio: .5,
		First:  column("conversation-1", "conversation-2"),
		Second: column("conversation-3", "conversation-4"),
	}
	return tree
}

func leafSessions(t *testing.T, a *App, tree worklayout.Tree) map[worklayout.PaneID]string {
	t.Helper()
	leaves := worklayout.Leaves(tree)
	for len(a.state.Sessions) <= len(leaves) {
		addDesktopSession(t, a, a.projectID, fmt.Sprintf("Conversation %d", len(a.state.Sessions)+1))
	}
	sessions := make(map[worklayout.PaneID]string, len(leaves))
	for i, leaf := range leaves {
		sessions[leaf.ID] = a.state.Sessions[i+1].ID
	}
	return sessions
}

// installConversationTree puts a prepared conversation region on screen and
// selects its active leaf's conversation.
func installConversationTree(t *testing.T, a *App, tt *ui.Tester, tree worklayout.Tree, sessions map[worklayout.PaneID]string, active worklayout.PaneID) {
	t.Helper()
	region := a.paneRegion()
	region.tree = tree
	region.sessions = sessions
	region.active = active
	region.next = len(sessions) + 2
	a.selectSession(sessions[active])
	a.reconcilePaneProjections(nil)
	a.markPaneLayout()
	a.refreshPanelLayout()
	a.refreshSessionSubscription()
	tt.Frame()
	tt.Frame()
}

// No divider blocks the crossing between independent cards.
func TestPaneGuttersStayClearAtCrossings(t *testing.T) {
	for _, tc := range []struct {
		name string
		tree func() worklayout.Tree
	}{
		{"T junction", conversationTee},
		{"cross junction", conversationCross},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			a.sidebar = false
			tree := tc.tree()
			sessions := leafSessions(t, a, tree)
			a.selectSession(a.state.Sessions[0].ID)
			tt := ui.NewTester(a.View, 2200, 1400)
			tt.Frame()
			installConversationTree(t, a, tt, tree, sessions, "conversation-1")
			area := a.conversationArea()
			chat := a.liveFrame().Rects[columnChat]
			seams := worklayout.Seams(a.paneRegion().tree, area)
			crossings := 0
			for _, seam := range seams {
				for _, crossing := range seam.Crossings {
					crossings++
					if seam.Handle().Hit(crossing) {
						t.Fatalf("seam at %+v accepted a hit on its crossing %g", seam.Line, crossing)
					}
				}
			}
			if crossings == 0 {
				t.Fatalf("the tree has no crossing: %+v", seams)
			}
			img := tt.Image()
			for _, seam := range seams {
				for _, cross := range seam.Crossings {
					x, y := seam.Line.From.X, cross
					if seam.Line.From.Y == seam.Line.To.Y {
						x, y = y, seam.Line.From.Y
					}
					if pixel := rgbAt(img, int(chat.X+x), int(chat.Y+y)); !nearColor(pixel, rgbAt(img, 2198, 700), 1) {
						t.Errorf("crossing painted at %v,%v: %v", x, y, pixel)
					}
				}
			}
			// The divider handles stay away from the anchor points.
			for _, info := range tt.AccessAll() {
				if info.Role != ui.RoleSplitter || info.Name != "Conversation divider" {
					continue
				}
				for _, seam := range seams {
					for _, crossing := range seam.Crossings {
						var px, py float32
						if seam.Line.From.X == seam.Line.To.X {
							px, py = float32(seam.Line.From.X), float32(crossing)
						} else {
							px, py = float32(crossing), float32(seam.Line.From.Y)
						}
						px += float32(chat.X)
						py += float32(chat.Y)
						b := info.Bounds
						if px > b.X && px < b.X+b.W && py > b.Y && py < b.Y+b.H {
							t.Fatalf("divider handle %+v covers the cross anchor at (%g,%g)", b, px, py)
						}
					}
				}
			}
		})
	}
}

// The preview must land on the committed seam, including the card insets.
func TestSingleLeafPreviewMatchesTheSplitSeam(t *testing.T) {
	a := testApp(t)
	secondID := a.state.Sessions[1].ID
	a.selectSession(a.state.Sessions[0].ID)
	a.sidebar, a.right, a.files = false, false, false
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 1 {
		t.Fatalf("fixture opened %d leaves, want 1", len(leaves))
	}
	id := leaves[0].ID
	chat := a.liveFrame().Rects[columnChat]
	band := float64(a.shellBand)
	if band <= 0 {
		t.Fatalf("the window's title band is %g, want a non-zero band", band)
	}
	if box := paneLeafBox(a, id); box != chat {
		t.Fatalf("the lone leaf renders at %+v, want the whole column %+v", box, chat)
	}
	dropBox := a.paneDropRects(a.paneRegion().tree)[id]
	if dropBox != chat || chat.Y != band {
		t.Fatalf("the lone drop box %+v does not match the card below the %g band: %+v", dropBox, band, chat)
	}
	// The bottom band boundary is 25% of the split box, not of the whole column.
	bottomEdge := dropBox.Y + dropBox.H*.75
	at := func(y float64) worklayout.Zone {
		return a.paneConstraints().Zone(dropBox, worklayout.Point{X: dropBox.X + dropBox.W/2, Y: y})
	}
	if zone := at(bottomEdge + 1); zone != worklayout.ZoneBottom {
		t.Fatalf("a point just inside the bottom band classified %v, want the bottom band", zone)
	}
	if zone := at(bottomEdge - 1); zone != worklayout.ZoneCenter {
		t.Fatalf("a point above the bottom band classified %v, want the center", zone)
	}
	leaf := ui.Rect{X: float32(dropBox.X), Y: float32(dropBox.Y), W: float32(dropBox.W), H: float32(dropBox.H)}
	_, previewLine := a.dropBandGeometry(leaf, worklayout.SideBottom, design.WorkspaceDropLine)
	if _, ok := a.splitPane(id, worklayout.SideBottom, secondID); !ok {
		t.Fatal("the bottom split did not fit in the fixture")
	}
	seamY := float32(-1)
	for _, seam := range worklayout.Seams(a.paneRegion().tree, a.conversationArea()) {
		if seam.Line.From.Y == seam.Line.To.Y {
			seamY = a.shellBand + float32(seam.Line.From.Y)
		}
	}
	if seamY < 0 {
		t.Fatal("the bottom split drew no horizontal seam")
	}
	if got := previewLine.Y + previewLine.H/2; math.Abs(float64(got-seamY)) > .01 {
		t.Fatalf("the lone leaf's bottom preview line sits at %g, the committed seam at %g", got, seamY)
	}
}

// rgbAt reads one opaque RGB pixel of a tester frame.
func rgbAt(img *image.RGBA, x, y int) [3]uint8 {
	i := img.PixOffset(x, y)
	return [3]uint8{img.Pix[i], img.Pix[i+1], img.Pix[i+2]}
}

// nearColor reports two RGB colours within tol on every channel.
func nearColor(a, b [3]uint8, tol int) bool {
	for i := range 3 {
		d := int(a[i]) - int(b[i])
		if d < 0 {
			d = -d
		}
		if d > tol {
			return false
		}
	}
	return true
}

// inUIRect reports whether a pixel lies in r grown by pad.
func inUIRect(x, y int, r ui.Rect, pad int) bool {
	return float32(x) >= r.X-float32(pad) && float32(x) < r.X+r.W+float32(pad) &&
		float32(y) >= r.Y-float32(pad) && float32(y) < r.Y+r.H+float32(pad)
}

// countDiff counts pixels that differ between two frames inside r grown by pad.
func countDiff(before, after *image.RGBA, r ui.Rect, pad int) int {
	b := after.Bounds()
	count := 0
	for y := max(b.Min.Y, int(r.Y)-pad-1); y <= min(b.Max.Y-1, int(r.Y+r.H)+pad+1); y++ {
		for x := max(b.Min.X, int(r.X)-pad-1); x <= min(b.Max.X-1, int(r.X+r.W)+pad+1); x++ {
			if !inUIRect(x, y, r, pad) {
				continue
			}
			if rgbAt(before, x, y) != rgbAt(after, x, y) {
				count++
			}
		}
	}
	return count
}

// diffOutside counts pixels that differ between two frames outside every box
// in allowed (each grown by pad).
func diffOutside(before, after *image.RGBA, allowed []ui.Rect, pad int) int {
	b := after.Bounds()
	count := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if rgbAt(before, x, y) == rgbAt(after, x, y) {
				continue
			}
			ok := false
			for _, r := range allowed {
				if inUIRect(x, y, r, pad) {
					ok = true
					break
				}
			}
			if !ok {
				count++
			}
		}
	}
	return count
}

// newColorPixels counts pixels inside r that carry want within tol after the
// overlay and did not carry it before, so underlying accent content does not
// count as the preview's own ink.
func newColorPixels(before, after *image.RGBA, r ui.Rect, want [3]uint8, tol int) int {
	b := after.Bounds()
	count := 0
	for y := max(b.Min.Y, int(r.Y)); y <= min(b.Max.Y-1, int(r.Y+r.H)); y++ {
		for x := max(b.Min.X, int(r.X)); x <= min(b.Max.X-1, int(r.X+r.W)); x++ {
			if inUIRect(x, y, r, 0) && nearColor(rgbAt(after, x, y), want, tol) && !nearColor(rgbAt(before, x, y), want, tol) {
				count++
			}
		}
	}
	return count
}

// previewFixture draws a lone conversation in the given theme, ready for a
// preview state to be set directly (no drag ghost mixes into the pixels).
func dropPreviewTester(t *testing.T, mode string) (*App, *ui.Tester, worklayout.PaneID) {
	t.Helper()
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.sidebar, a.right, a.files = false, false, false
	a.state.Settings.Appearance.Mode = mode
	a.state.Settings.Appearance.ThemeID = "gcode-" + mode
	a.rebuildAppearanceTheme()
	tt := ui.NewTester(a.View, 1200, 800)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 1 {
		t.Fatalf("drop preview opened %d leaves, want 1", len(leaves))
	}
	return a, tt, leaves[0].ID
}

func dropPreviewLeafBox(a *App, id worklayout.PaneID) ui.Rect {
	box := a.paneDropRects(a.paneRegion().tree)[id]
	return ui.Rect{X: float32(box.X), Y: float32(box.Y), W: float32(box.W), H: float32(box.H)}
}

// An edge-band preview paints its placeholder block and preview line inside
// the leaf, in the theme's accent when enabled and muted when disabled, in
// both light and dark themes (section 6).
func TestDropPreviewBandDrawsInBothThemes(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			a, tt, id := dropPreviewTester(t, mode)
			leaf := dropPreviewLeafBox(a, id)
			a.setPaneDrop(paneDrop{})
			tt.Frame()
			base := tt.Image()
			block, line := a.dropBandGeometry(leaf, worklayout.SideLeft, design.WorkspaceDropLine)
			accentColor := design.WorkspaceDropBand(a.palette, true)
			accent := [3]uint8{accentColor.R, accentColor.G, accentColor.B}
			mutedColor := design.WorkspaceDropBand(a.palette, false)
			muted := [3]uint8{mutedColor.R, mutedColor.G, mutedColor.B}
			cx := int(line.X + line.W/2)
			sample := func(img *image.RGBA, want [3]uint8) (matched, total int) {
				y0, y1 := int(math.Ceil(float64(line.Y)))+2, int(math.Floor(float64(line.Y+line.H)))-2
				for y := y0; y < y1; y++ {
					total++
					if nearColor(rgbAt(img, cx, y), want, 8) {
						matched++
					}
				}
				return matched, total
			}

			a.setPaneDrop(paneDrop{Active: true, Payload: worklayout.PayloadSession, Target: id, Zone: worklayout.ZoneLeft, Visible: true})
			tt.Frame()
			enabled := tt.Image()
			if got := diffOutside(base, enabled, []ui.Rect{block, line}, 1); got != 0 {
				t.Fatalf("the band preview painted %d pixels outside its block and line", got)
			}
			nearSeam := ui.Rect{X: leaf.X + leaf.W*.38, Y: leaf.Y + 40, W: leaf.W * .1, H: 40}
			if countDiff(base, enabled, nearSeam, 0) < int(nearSeam.W*nearSeam.H*.9) {
				t.Fatal("the preview left a gap between the hit zone and the seam")
			}
			if matched, total := sample(enabled, accent); total == 0 || matched < total*4/5 {
				t.Fatalf("the preview line matched the accent in %d/%d pixels", matched, total)
			}

			a.setPaneDrop(paneDrop{Active: true, Payload: worklayout.PayloadSession, Target: id, Zone: worklayout.ZoneLeft, Visible: true, Disabled: true})
			tt.Frame()
			disabled := tt.Image()
			if matched, total := sample(disabled, muted); total == 0 || matched < total*4/5 {
				t.Fatalf("the disabled preview line matched the muted ink in %d/%d pixels", matched, total)
			}
			if matched, _ := sample(disabled, accent); matched > 0 {
				t.Fatalf("the disabled preview line kept %d accent pixels", matched)
			}
			if countDiff(base, disabled, block, 0) == 0 {
				t.Fatal("a disabled band lost its placeholder block")
			}
		})
	}
}

// A center preview paints its inset box and glyph inside the leaf and never
// the band block or split line; a disabled one keeps the box in muted ink, in
// both themes (section 6).
func TestDropPreviewCenterDrawsInBothThemes(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			a, tt, id := dropPreviewTester(t, mode)
			leaf := dropPreviewLeafBox(a, id)
			a.setPaneDrop(paneDrop{})
			tt.Frame()
			base := tt.Image()
			block, line := a.dropBandGeometry(leaf, worklayout.SideLeft, design.WorkspaceDropLine)
			inner, ok := dropReferenceGeometry(leaf)
			if !ok {
				t.Fatalf("the leaf %+v has no center box", leaf)
			}
			glyph := dropReferenceGlyphGeometry(inner)
			accentColor := design.WorkspaceDropBand(a.palette, true)
			accent := [3]uint8{accentColor.R, accentColor.G, accentColor.B}
			mutedColor := design.WorkspaceDropBand(a.palette, false)
			muted := [3]uint8{mutedColor.R, mutedColor.G, mutedColor.B}

			a.setPaneDrop(paneDrop{Active: true, Payload: worklayout.PayloadSession, Target: id, Zone: worklayout.ZoneCenter, Visible: true})
			tt.Frame()
			enabled := tt.Image()
			if got := diffOutside(base, enabled, []ui.Rect{inner}, 1); got != 0 {
				t.Fatalf("the center preview painted %d pixels outside its box", got)
			}
			if countDiff(base, enabled, inner, 0) == 0 {
				t.Fatal("the center preview painted nothing")
			}
			// Outside the center box the band block and split line stay clear:
			// their strips beside the inset box carry no preview paint.
			bandStrip := ui.Rect{X: block.X, Y: block.Y, W: max(inner.X-block.X-1, 0), H: block.H}
			lineStrip := ui.Rect{X: line.X, Y: line.Y, W: line.W, H: max(inner.Y-line.Y-1, 0)}
			if got := countDiff(base, enabled, bandStrip, 0); got != 0 {
				t.Fatalf("the center preview painted %d pixels in the band block", got)
			}
			if got := countDiff(base, enabled, lineStrip, 0); got != 0 {
				t.Fatalf("the center preview painted %d pixels on the split line", got)
			}
			if newColorPixels(base, enabled, inner, accent, 30) == 0 {
				t.Fatal("the center preview has no accent box")
			}
			if countDiff(base, enabled, glyph, 0) == 0 {
				t.Fatal("the center preview drew no reference glyph")
			}

			a.setPaneDrop(paneDrop{Active: true, Payload: worklayout.PayloadSession, Target: id, Zone: worklayout.ZoneCenter, Visible: true, Disabled: true})
			tt.Frame()
			disabled := tt.Image()
			if countDiff(base, disabled, inner, 1) == 0 {
				t.Fatal("a disabled center preview lost its shape")
			}
			if newColorPixels(base, disabled, inner, muted, 30) == 0 {
				t.Fatal("the disabled center preview kept no muted ink")
			}
			// A translucent wash over existing graphite text can approach the
			// graphite accent. Check the reference glyph, not unrelated text.
			if newColorPixels(base, disabled, glyph, accent, 3) != 0 {
				t.Fatal("the disabled center preview kept the accent")
			}
		})
	}
}

// dragFromSidebar presses a sidebar conversation's grip and moves the pointer
// to target, holding the drag for the caller to read the preview or let go.
func dragFromSidebar(t *testing.T, tt *ui.Tester, title string, target ui.Point) {
	t.Helper()
	from := sidebarGrip(t, tt, title)
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
	tt.MoveTo(target)
	tt.Frame()
}

// cancelHeldDrag gives a held drag up with Escape instead of dropping it.
func cancelHeldDrag(tt *ui.Tester, at ui.Point) {
	tt.Key(0, ui.KeyEscape)
	tt.Release(at)
	tt.Frame()
}

// edgeTarget is a point four points inside the leaf's given band.
func edgeTarget(rect worklayout.Rect, side worklayout.Side) ui.Point {
	switch side {
	case worklayout.SideLeft:
		return ui.Point{X: float32(rect.X) + 4, Y: float32(rect.Y + rect.H/2)}
	case worklayout.SideRight:
		return ui.Point{X: float32(rect.Right()) - 4, Y: float32(rect.Y + rect.H/2)}
	case worklayout.SideTop:
		return ui.Point{X: float32(rect.X + rect.W/2), Y: float32(rect.Y) + 4}
	default:
		return ui.Point{X: float32(rect.X + rect.W/2), Y: float32(rect.Bottom()) - 4}
	}
}

// The conversation region draws T (3 leaves) and cross (4 leaves) trees; a
// payload dragged over a leaf's band resolves and previews that leaf's own box
// in the enabled and the greyed case, and a center drop resolves the reference
// zone.
func TestConversationRegionTAndCrossDropPreviews(t *testing.T) {
	for _, tc := range []struct {
		name       string
		tree       func() worklayout.Tree
		bandLeaf   worklayout.PaneID
		bandSide   worklayout.Side
		centerLeaf worklayout.PaneID
	}{
		{"T junction", conversationTee, "conversation-1", worklayout.SideRight, "conversation-3"},
		{"cross junction", conversationCross, "conversation-2", worklayout.SideBottom, "conversation-4"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			a.selectSession(a.state.Sessions[0].ID)
			a.sidebar = true
			a.sidebarUI.projectsClosed = false
			tt := ui.NewTester(a.View, 2200, 1400)
			tt.Frame()
			tree := tc.tree()
			sessions := leafSessions(t, a, tree)
			installConversationTree(t, a, tt, tree, sessions, "conversation-1")
			leaves := worklayout.Leaves(a.paneRegion().tree)
			if len(leaves) != len(sessions) {
				t.Fatalf("the region drew %d leaves, want %d", len(leaves), len(sessions))
			}
			area := a.conversationArea()
			rects := worklayout.Layout(a.paneRegion().tree, area)
			seams := worklayout.Seams(a.paneRegion().tree, area)
			if len(seams) != len(leaves)-1 {
				t.Fatalf("the region drew %d seams for %d leaves, want %d", len(seams), len(leaves), len(leaves)-1)
			}
			// Each title occupies its own band directly above the card.
			for _, leaf := range leaves {
				want := paneHeaderBox(a, leaf.ID)
				title := a.paneTitle(a.sessionOfLeaf(leaf.ID), true)
				header, ok := tt.Find(paneCloseName(title))
				if !ok || !insideLeaf(header, want) {
					t.Fatalf("leaf %s header %+v is outside its box %+v (found=%v)", leaf.ID, header, want, ok)
				}
			}
			row := a.state.Sessions[0]
			// An edge band previews the split on a leaf that can take it. The
			// pointer starts on geometry this test derives itself: the leaf's
			// box comes from worklayout.Layout and the region's window origin,
			// and the production drop boxes must agree with it. A point
			// computed from paneDropRects and then checked against
			// paneDropRects would only prove the map agrees with itself.
			wantBand := a.paneWindowRect(rects[tc.bandLeaf])
			bandRect := a.paneDropRects(a.paneRegion().tree)[tc.bandLeaf]
			if math.Abs(bandRect.X-wantBand.X) > .01 || math.Abs(bandRect.Y-wantBand.Y) > .01 ||
				math.Abs(bandRect.W-wantBand.W) > .01 || math.Abs(bandRect.H-wantBand.H) > .01 {
				t.Fatalf("leaf %s drop box %+v disagrees with its laid-out window box %+v", tc.bandLeaf, bandRect, wantBand)
			}
			bandAt := edgeTarget(wantBand, tc.bandSide)
			base := tt.Image()
			a.revealSidebarSession(row)
			tt.Frame()
			dragFromSidebar(t, tt, row.Title, bandAt)
			wantZone := zoneOfSide(tc.bandSide)
			drop := a.paneDrop()
			if !drop.Active || drop.Target != tc.bandLeaf || drop.Zone != wantZone || drop.Disabled {
				t.Fatalf("side band over %s resolved %+v, want an enabled %v band", tc.bandLeaf, drop, wantZone)
			}
			tt.Advance(paneDropDelay + 50*time.Millisecond)
			tt.Frame()
			if got := a.paneDrop(); !got.Visible {
				t.Fatalf("the band preview never showed: %+v", got)
			}
			// The preview block and line are checked against the box the
			// layout derived above, not against the drop map.
			leafBox := ui.Rect{X: float32(wantBand.X), Y: float32(wantBand.Y), W: float32(wantBand.W), H: float32(wantBand.H)}
			leafBounds := wantBand
			if bandAt.X < leafBox.X || bandAt.X > leafBox.X+leafBox.W || bandAt.Y < leafBox.Y || bandAt.Y > leafBox.Y+leafBox.H {
				t.Fatalf("the drop point %+v is outside the leaf box %+v it resolved on", bandAt, leafBox)
			}
			block, line := a.dropBandGeometry(leafBox, tc.bandSide, design.WorkspaceDropLine)
			wantW, wantH := leafBox.W, leafBox.H
			if tc.bandSide == worklayout.SideLeft || tc.bandSide == worklayout.SideRight {
				wantW = (wantW - design.WorkspaceGap) / 2
			} else {
				wantH = (wantH - a.shellBand - design.WorkspaceGap) / 2
			}
			if tc.bandSide == worklayout.SideBottom || leafBox.Y > float32(a.liveFrame().Rects[columnChat].Y) {
				wantH += a.shellBand
			}
			if block.W != wantW || block.H != wantH {
				t.Fatalf("preview does not match card: %v in %v", block, leafBox)
			}
			if !insideLeaf(block, leafBounds) || !insideLeaf(line, leafBounds) {
				t.Fatalf("the band preview block %+v and line %+v left the leaf %+v", block, line, leafBox)
			}
			// The preview line is the split the edge drop takes: the seam on
			// the leaf's own middle.
			switch tc.bandSide {
			case worklayout.SideLeft, worklayout.SideRight:
				if got, want := line.X+line.W/2, leafBox.X+leafBox.W/2; math.Abs(float64(got-want)) > .5 {
					t.Fatalf("the band preview line sits at x=%g, want the leaf's middle %g", got, want)
				}
			case worklayout.SideTop, worklayout.SideBottom:
				if got, want := line.Y+line.H/2, leafBox.Y+(leafBox.H-a.shellBand)/2; math.Abs(float64(got-want)) > .5 {
					t.Fatalf("the band preview line sits at y=%g, want the leaf's middle %g", got, want)
				}
			}
			// The rendered frame carries the preview line's accent ink along
			// that middle seam, so the painter and the pointer resolve in the
			// same window geometry.
			accentColor := design.WorkspaceDropBand(a.palette, true)
			accent := [3]uint8{accentColor.R, accentColor.G, accentColor.B}
			if got := newColorPixels(base, tt.Image(), line, accent, 10); got < 200 {
				t.Fatalf("the band preview line painted %d accent pixels inside %+v, want the leaf's middle seam", got, line)
			}
			cancelHeldDrag(tt, bandAt)

			// The center of a leaf previews a reference, again computed from
			// the laid-out window box.
			wantCenter := a.paneWindowRect(rects[tc.centerLeaf])
			centerRect := a.paneDropRects(a.paneRegion().tree)[tc.centerLeaf]
			if math.Abs(centerRect.X-wantCenter.X) > .01 || math.Abs(centerRect.Y-wantCenter.Y) > .01 ||
				math.Abs(centerRect.W-wantCenter.W) > .01 || math.Abs(centerRect.H-wantCenter.H) > .01 {
				t.Fatalf("leaf %s drop box %+v disagrees with its laid-out window box %+v", tc.centerLeaf, centerRect, wantCenter)
			}
			centerAt := ui.Point{X: float32(wantCenter.X + wantCenter.W/2), Y: float32(wantCenter.Y + wantCenter.H/2)}
			dragFromSidebar(t, tt, row.Title, centerAt)
			drop = a.paneDrop()
			if !drop.Active || drop.Target != tc.centerLeaf || drop.Zone != worklayout.ZoneCenter || drop.Disabled {
				t.Fatalf("center over %s resolved %+v, want an enabled center reference", tc.centerLeaf, drop)
			}
			tt.Advance(paneDropDelay + 50*time.Millisecond)
			tt.Frame()
			if got := a.paneDrop(); !got.Visible {
				t.Fatalf("the center preview never showed: %+v", got)
			}
			centerBox := ui.Rect{X: float32(wantCenter.X), Y: float32(wantCenter.Y), W: float32(wantCenter.W), H: float32(wantCenter.H)}
			if centerAt.X < centerBox.X || centerAt.X > centerBox.X+centerBox.W || centerAt.Y < centerBox.Y || centerAt.Y > centerBox.Y+centerBox.H {
				t.Fatalf("the center drop point %+v is outside the leaf box %+v it resolved on", centerAt, centerBox)
			}
			inner, ok := dropReferenceGeometry(centerBox)
			if !ok || !insideLeaf(inner, wantCenter) {
				t.Fatalf("the center preview box %+v left its leaf %+v", inner, centerBox)
			}
			if math.Abs(float64(inner.X+inner.W/2-(centerBox.X+centerBox.W/2))) > .5 || math.Abs(float64(inner.Y+inner.H/2-(centerBox.Y+centerBox.H/2))) > .5 {
				t.Fatalf("the center preview box %+v is not centered on its leaf %+v", inner, centerBox)
			}
			// The rendered frame paints the center box's accent ink inside
			// the box the layout derived.
			if got := newColorPixels(base, tt.Image(), inner, accent, 30); got == 0 {
				t.Fatalf("the center preview painted no accent ink inside %+v", inner)
			}
			cancelHeldDrag(tt, centerAt)

			// Narrower, the same band is greyed and its drop is refused.
			tt.Resize(1600, 900)
			tt.Frame()
			narrow := a.paneDropRects(a.paneRegion().tree)[tc.bandLeaf]
			narrowAt := edgeTarget(narrow, tc.bandSide)
			dragFromSidebar(t, tt, row.Title, narrowAt)
			drop = a.paneDrop()
			if !drop.Active || drop.Target != tc.bandLeaf || drop.Zone != wantZone || !drop.Disabled {
				t.Fatalf("narrow side band over %s resolved %+v, want a greyed %v band", tc.bandLeaf, drop, wantZone)
			}
			tt.Advance(paneDropDelay + 50*time.Millisecond)
			tt.Frame()
			if got := a.paneDrop(); !got.Visible {
				t.Fatalf("the greyed band preview never showed: %+v", got)
			}
			tt.Release(narrowAt)
			tt.Frame()
			if after := worklayout.Leaves(a.paneRegion().tree); len(after) != len(leaves) {
				t.Fatalf("a greyed band split the leaf into %d leaves", len(after))
			}
		})
	}
}

// zoneOfSide names the band zone a split side belongs to.
func zoneOfSide(side worklayout.Side) worklayout.Zone {
	switch side {
	case worklayout.SideLeft:
		return worklayout.ZoneLeft
	case worklayout.SideRight:
		return worklayout.ZoneRight
	case worklayout.SideTop:
		return worklayout.ZoneTop
	default:
		return worklayout.ZoneBottom
	}
}

func TestTouchTitleUsableWithoutHover(t *testing.T) {
	for _, tc := range []struct {
		name string
		pref ui.Preferences
	}{
		{"coarse pointer", ui.Preferences{Pointer: ui.PointerCoarse}},
		{"no hover", ui.Preferences{NoHover: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt, leaves := splitTestApp(t)
			title := a.paneTitle(a.sessionOfLeaf(leaves[0].ID), true)
			gripLabel := paneGripName(title)
			before, ok := tt.Find(gripLabel)
			if !ok {
				t.Fatal("missing conversation title handle")
			}
			tt.SetPreferences(tc.pref)
			tt.Frame()
			if got, ok := tt.Find(gripLabel); !ok || got != before {
				t.Fatalf("title handle unavailable without hover for %+v", tc.pref)
			}
			tt.ClickAt(before.Center())
			if a.paneRegion().active != leaves[0].ID {
				t.Fatal("touch did not activate conversation")
			}
		})
	}
}

func TestSplitWorkspacePreviewMatchesDroppedPane(t *testing.T) {
	a, tt, _ := splitTestApp(t)
	t.Cleanup(tt.Close)
	a.workspace.OpenSurface("changes")
	a.workspace.OpenSurface("files")
	tt.Frame()
	tt.Resize(2180, 1140)
	tt.Advance(time.Second)
	target := a.paneRegion().active
	leaf := dropPreviewLeafBox(a, target)
	from := tabCenter(t, tt, "Files")
	to := ui.Point{X: leaf.Center().X, Y: leaf.Y + leaf.H - 18}
	tt.Press(from, 0)
	tt.MoveTo(ui.Point{X: from.X + 10, Y: from.Y + 10})
	tt.MoveTo(to)
	tt.Frame()
	tt.Advance(paneDropDelay + time.Millisecond*50)
	tt.Frame()
	if d := a.paneDrop(); !d.Visible || d.Zone != worklayout.ZoneBottom || d.Disabled || d.Target != target {
		t.Fatalf("preview = %+v", d)
	}
	captureTitlebarImage(t, "workspace-preview-bottom", tt)
	block, _ := a.dropBandGeometry(leaf, worklayout.SideBottom, design.WorkspaceDropLine)
	tt.Release(to)
	tt.Advance(time.Second)
	tt.Frame()
	for _, l := range worklayout.Leaves(a.paneRegion().tree) {
		if l.Kind != worklayout.PaneKindWorkspace {
			continue
		}
		actual := dropPreviewLeafBox(a, l.ID)
		t.Logf("target=%v preview=%v dropped=%v", leaf, block, actual)
		card := actual
		card.Y -= a.shellBand
		card.H += a.shellBand
		if block != card {
			t.Errorf("preview %v != card %v", block, card)
		}
		tt.MoveTo(ui.Point{X: actual.Center().X, Y: actual.Y + 12})
		tt.Frame()
		grip, ok := tt.Find("Move workspace Files")
		if !ok || grip.X < actual.X || grip.X+grip.W > actual.X+actual.W || grip.Y+grip.H > actual.Y || grip.W < design.WorkspacePaneGripHit {
			t.Errorf("workspace grip %v, pane %v", grip, actual)
		}
		captureTitlebarImage(t, "workspace-dropped-bottom", tt)
		return
	}
	t.Fatal("no workspace after drop")
}

func TestSplitFileReferenceAcrossCard(t *testing.T) {
	a, tt, leaves := splitWithFilesDock(t, 1900, 900)
	t.Cleanup(tt.Close)
	active, other := activeAndInactive(a.paneRegion(), leaves)
	id := a.paneSession(other)
	box := paneLeafBox(a, other)
	for _, side := range []worklayout.Side{worklayout.SideTop, worklayout.SideBottom, worklayout.SideLeft, worklayout.SideRight} {
		from := fileRowCenter(t, tt, "resources")
		to := edgeTarget(box, side)
		tt.Press(from, 0)
		tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
		tt.MoveTo(to)
		tt.Advance(paneDropDelay + 50*time.Millisecond)
		tt.Frame()
		if d := a.paneDrop(); d.Disabled || !d.Visible || d.Target != other || d.Intent.Kind != worklayout.IntentReference {
			t.Fatalf("side %v, drag=%+v", side, d)
		}
		if side == worklayout.SideTop {
			captureTitlebarImage(t, "file-preview", tt)
		}
		tt.Release(to)
		tt.Frame()
		ref := contracts.PromptReference{Kind: "file", ID: "resources", Label: "resources"}
		if got := a.sessionDraft(id); got != ref.Markdown() || a.panes.active != active || a.draft != "" {
			t.Fatalf("side=%v target=%q active=%s draft=%q", side, got, a.panes.active, a.draft)
		}
	}
	a.setPanel(2, false)
	tt.Advance(time.Second)
	a.setPanel(2, true)
	tt.Advance(time.Second)
	box = paneLeafBox(a, other)
	tt.ClickAt(ui.Point{X: float32(box.X + box.W/2), Y: float32(box.Y + box.H/2)})
	tt.Frame()
	if a.sessionID != id || !a.files || !tt.Focused("Message") || paneLeafBox(a, other) != box || !promptHasReference(a.draft, contracts.PromptReference{Kind: "file", ID: "resources"}) {
		t.Fatalf("switch after drop changed panels or draft, files=%v draft=%q", a.files, a.draft)
	}
	captureTitlebarImage(t, "file-reference", tt)
}

func TestSideFileReferenceAcrossCard(t *testing.T) {
	a := fileProjectApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	child := createSideSession(t, a)
	projectFiles(t, a)
	a.workspace.OpenSession(child.ID)
	a.sidebar, a.files = true, true
	tt := ui.NewTester(a.View, 2200, 960)
	t.Cleanup(tt.Close)
	tt.Frame()
	input, ok := tt.Find("Message to " + child.Title)
	if !ok {
		t.Fatal("side composer missing")
	}
	target := ui.Point{X: input.Center().X, Y: input.Y - 150}
	from := fileRowCenter(t, tt, "go.mod")
	tcPaneDrag(tt, from, target)
	ref := contracts.PromptReference{Kind: "file", ID: "go.mod", Label: "go.mod"}
	if got := a.sideComposer(child.ID).Draft; got != ref.Markdown() || a.draft != "" {
		t.Fatalf("side=%q main=%q", got, a.draft)
	}
}
