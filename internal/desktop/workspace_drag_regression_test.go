package desktop

import (
	"image"
	"math"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/worklayout"
	s "github.com/egoist/mygo/style"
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
	if a.draft != " @go.mod" || a.prompt.doc == nil || promptCanonical(a.prompt.doc.Text()) != a.draft {
		t.Errorf("single-leaf composer changed behavior after closing the sibling: draft=%q, want %q", a.draft, " @go.mod")
	}
}

// The active leaf the user chose survives a project switch: each project keeps
// the layout it was left with, including which leaf holds the focus and which
// conversation each leaf shows. A project with no saved layout opens on its
// own canvas (the switch really happens), and coming back restores the whole
// tree.
func TestActiveLeafSurvivesProjectSwitch(t *testing.T) {
	a := testApp(t)
	projectID := a.projectID
	firstID := a.state.Sessions[0].ID
	secondID := a.state.Sessions[1].ID
	secondProjectID := addDesktopProject(t, a)
	tt := ui.NewTester(a.View, 1600, 880)
	a.sidebar = false
	tt.Frame()
	a.selectSession(firstID)
	a.openSessionBeside(secondID)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 2 {
		t.Fatalf("leaves=%d", len(leaves))
	}
	if a.projectID != projectID {
		t.Fatalf("fixture did not start in fieldnotes: %q", a.projectID)
	}
	title0 := a.paneTitle(a.sessionOfLeaf(leaves[0].ID), true)
	if err := tt.Click("Open conversation " + title0); err != nil {
		t.Fatalf("click conversation title: %v", err)
	}
	tt.Frame()
	if a.paneRegion().active != leaves[0].ID {
		t.Fatalf("focus did not move to leaves[0]: %v", a.paneRegion().active)
	}
	goProj := projectBy(t, a, secondProjectID)
	backProj := projectBy(t, a, projectID)
	a.selectComposerProject(goProj)
	tt.Frame()
	if a.projectID != secondProjectID {
		t.Fatalf("the switch to gcode fell back to %q", a.projectID)
	}
	// Leaving the project wrote its layout: the active leaf and every leaf's
	// conversation are what coming back will read.
	saved := a.state.Settings.WorkspaceLayouts[projectID]
	if saved.Active != string(leaves[0].ID) {
		t.Fatalf("saved Active=%q, live active was %q", saved.Active, leaves[0].ID)
	}
	savedTree, savedLayout, ok := decodePaneLayout(saved.Root)
	if !ok || savedTree == nil {
		t.Fatalf("saved layout did not decode: %+v", saved)
	}
	if savedLayout.sessions[leaves[0].ID] != firstID || savedLayout.sessions[leaves[1].ID] != secondID {
		t.Fatalf("saved leaves = %v, want %q->chat-0 %q->chat-1", savedLayout.sessions, leaves[0].ID, leaves[1].ID)
	}
	if a.sessionID != "" {
		t.Fatalf("gcode has no saved layout, so the window should open its canvas: session=%q", a.sessionID)
	}
	opened := worklayout.Leaves(a.paneRegion().tree)
	if len(opened) != 1 || a.paneRegion().active != opened[0].ID || a.paneSession(opened[0].ID) != "" {
		t.Fatalf("gcode opened %v with active %q, want one empty canvas leaf", opened, a.paneRegion().active)
	}
	a.selectComposerProject(backProj)
	tt.Frame()
	if a.projectID != projectID {
		t.Fatalf("the switch back landed in %q", a.projectID)
	}
	restored := worklayout.Leaves(a.paneRegion().tree)
	if len(restored) != 2 || restored[0].ID != leaves[0].ID || restored[1].ID != leaves[1].ID {
		t.Fatalf("returned leaves=%v, want %v", restored, leaves)
	}
	if a.paneSession(leaves[0].ID) != firstID || a.paneSession(leaves[1].ID) != secondID {
		t.Fatalf("returned sessions: %q=%q %q=%q", leaves[0].ID, a.paneSession(leaves[0].ID), leaves[1].ID, a.paneSession(leaves[1].ID))
	}
	if a.paneRegion().active != leaves[0].ID {
		t.Fatalf("project switch lost the active leaf: got %q want %q", a.paneRegion().active, leaves[0].ID)
	}
	if a.sessionID != firstID {
		t.Fatalf("the restored active leaf did not select its conversation: %q", a.sessionID)
	}
	if again := a.state.Settings.WorkspaceLayouts[projectID].Active; again != string(leaves[0].ID) {
		t.Fatalf("saved Active after returning = %q, live %q", again, a.paneRegion().active)
	}
}

// Use the same premultiplied composite as raster.blendSpan for translucent seams.
func seamBlendOver(dst [3]uint8, seam s.Color) [3]uint8 {
	a := uint32(seam.A)
	inv := 255 - a
	var out [3]uint8
	for i, c := range [3]uint8{seam.R, seam.G, seam.B} {
		src := (uint32(c)*a + 127) / 255
		t := uint32(dst[i])*inv + 128
		out[i] = uint8(min(src+(t+t>>8)>>8, 255))
	}
	return out
}

// seamPixelsNear reports whether one row of img carries layers coats of the
// seam token within pad columns of x, and whether the row is a clean backdrop
// sample at all: rows whose two sides differ carry text, a control or another
// line and say nothing about where the seam landed. A cross anchor sits on the
// seam it crosses, so its upright bar is two coats, not one.
func seamPixelsNear(img *image.RGBA, x, y, pad int, seam s.Color, tol, layers int) (hit, clean bool) {
	bg := rgbAt(img, x-pad-2, y)
	if rgbAt(img, x+pad+2, y) != bg {
		return false, false
	}
	want := bg
	for range layers {
		want = seamBlendOver(want, seam)
	}
	if nearColor(want, bg, tol) {
		return false, false
	}
	for cx := x - pad; cx <= x+pad; cx++ {
		if nearColor(rgbAt(img, cx, y), want, tol) {
			return true, true
		}
	}
	return false, true
}

// countSeamRows counts the clean rows in [y0,y1] that show layers coats of the
// seam token within pad columns of x, and how many clean rows there were.
func countSeamRows(img *image.RGBA, x, y0, y1, pad int, seam s.Color, tol, layers int) (hits, clean int) {
	for y := y0; y <= y1; y++ {
		hit, ok := seamPixelsNear(img, x, y, pad, seam, tol, layers)
		if !ok {
			continue
		}
		clean++
		if hit {
			hits++
		}
	}
	return hits, clean
}

// horizontalSeamAt reports whether the row y at column x carries the seam
// token. A horizontal seam spans the whole row, so its clean backdrop has to
// be read from two rows above and below instead of beside it.
func horizontalSeamAt(img *image.RGBA, x, y int, seam s.Color, tol int) bool {
	bg := rgbAt(img, x, y-3)
	if rgbAt(img, x, y+3) != bg {
		return false
	}
	want := seamBlendOver(bg, seam)
	if nearColor(want, bg, tol) {
		return false
	}
	for dy := -1; dy <= 1; dy++ {
		if nearColor(rgbAt(img, x, y+dy), want, tol) {
			return true
		}
	}
	return false
}

// With the sidebar open the region box starts at chat.X, not at the window's
// left edge: the seams, the cross anchor, the handle capsules and the drop
// preview must all sit on the window pixels the leaf boxes and hit targets
// occupy (sections 2, 4 and 6), not at the box-local coordinates.
func TestSeamAndDropPreviewPixelsWithSidebar(t *testing.T) {
	for _, mode := range []string{"dark", "light"} {
		t.Run(mode, func(t *testing.T) { checkSeamAndDropPreview(t, mode) })
	}
}

func checkSeamAndDropPreview(t *testing.T, mode string) {
	t.Helper()
	a := testApp(t)
	a.state.Settings.Appearance.Mode = mode
	a.state.Settings.Appearance.ThemeID = "gcode-" + mode
	secondID := a.state.Sessions[1].ID
	a.sidebar = true
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	a.selectSession(a.state.Sessions[0].ID)
	a.openSessionBeside(secondID)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 2 {
		t.Fatalf("leaves=%d", len(leaves))
	}
	chat := a.liveFrame().Rects[columnChat]
	if chat.X < 200 {
		t.Fatalf("the sidebar did not open: chat=%+v", chat)
	}
	area := a.conversationArea()
	origin := a.paneOrigin(true)
	rects := worklayout.Layout(a.paneRegion().tree, area)
	seamLocalX := float32(rects[leaves[1].ID].X)
	seamWindowX := float32(chat.X) + seamLocalX
	seam := design.WorkspaceSeam(a.palette)
	base := tt.Image()
	// The rows sit below the headers and clear of the handle capsule in the
	// seam's middle, where the backdrop either side of the seam is flat.
	y0, y1 := int(chat.Y+float64(origin))+36, int(chat.Y+float64(origin))+136
	windowX := int(math.Round(float64(seamWindowX)))
	localX := int(math.Round(float64(seamLocalX)))
	windowHits, cleanRows := countSeamRows(base, windowX, y0, y1, 2, seam, 3, 1)
	localHits, _ := countSeamRows(base, localX, y0, y1, 2, seam, 3, 1)
	t.Logf("chat=%+v seamLocalX=%.1f seamWindowX=%.1f cleanRows=%d windowHits=%d localHits=%d", chat, seamLocalX, seamWindowX, cleanRows, windowHits, localHits)
	if cleanRows < 40 {
		t.Fatalf("only %d clean rows to check the seam against", cleanRows)
	}
	if windowHits < cleanRows-2 {
		t.Fatalf("seam missing from the leaf boundary: x=%d (window %.1f) hit %d of %d clean rows", windowX, seamWindowX, windowHits, cleanRows)
	}
	if localHits != 0 {
		t.Fatalf("seam painted at the box-local x=%d instead of the window column: %d clean rows", localX, localHits)
	}
	// The divider's hit target agrees with the painted seam.
	for _, divider := range worklayout.Seams(a.paneRegion().tree, area) {
		hit, ok := paneSeamHit(area, origin, divider)
		if !ok {
			t.Fatalf("divider %+v has no handle", divider.Line)
		}
		want := ui.Rect{X: hit.X + float32(chat.X), Y: hit.Y + float32(chat.Y), W: hit.W, H: hit.H}
		if !hasAccessBox(tt, ui.RoleSplitter, "Conversation divider", want) {
			t.Fatalf("divider hit box is not at window box %+v", want)
		}
		if math.Abs(float64(want.X+want.W/2-seamWindowX)) > 0.6 {
			t.Fatalf("divider hit box %+v is not centered on the painted seam %.1f", want, seamWindowX)
		}
	}
	// The handle capsule paints in window coordinates too: its body columns
	// (the thickness of the capsule, clear of the 1px seam line at the
	// center) carry the seam token a single coat over the flat backdrop for
	// about the 48pt grip, at the window column and not at the box-local one.
	handle := worklayout.Seams(a.paneRegion().tree, area)[0].Handle()
	if !handle.OK {
		t.Fatal("the two-leaf seam has no handle capsule")
	}
	thickness := int(design.WorkspaceHandleWidth)
	capsuleX := int(math.Round(float64(float32(chat.X) + float32(handle.Line.From.X) - float32(thickness)/2)))
	capsuleY := int(math.Round(float64(float32(chat.Y) + origin + float32(handle.Grip.Start))))
	capsuleRows := 0
	for y := capsuleY - 2; y <= capsuleY+48+2; y++ {
		// Sample symmetrically, clear of the adjacent composer's shadow.
		bg := rgbAt(base, capsuleX-2, y)
		if rgbAt(base, capsuleX+thickness+1, y) != bg {
			continue
		}
		want := seamBlendOver(bg, seam)
		if nearColor(want, bg, 3) {
			continue
		}
		for _, x := range []int{capsuleX, capsuleX + thickness - 1} {
			if nearColor(rgbAt(base, x, y), want, 3) {
				capsuleRows++
				break
			}
		}
	}
	t.Logf("handle capsule window x=%d..%d y=%d rows=%d", capsuleX, capsuleX+thickness-1, capsuleY, capsuleRows)
	if capsuleRows < 42 || capsuleRows > 48 {
		t.Fatalf("the handle capsule covers %d rows at the window columns x=%d..%d, want about the 48pt grip (42..48)", capsuleRows, capsuleX, capsuleX+thickness-1)
	}
	localCapsuleHits, localCapsuleClean := 0, 0
	for y := capsuleY; y < capsuleY+48; y++ {
		bg := rgbAt(base, localX-7, y)
		if rgbAt(base, localX+7, y) != bg {
			continue
		}
		localCapsuleClean++
		want := seamBlendOver(bg, seam)
		for dx := -thickness / 2; dx <= thickness/2; dx++ {
			if nearColor(rgbAt(base, localX+dx, y), want, 3) {
				localCapsuleHits++
				break
			}
		}
	}
	t.Logf("handle capsule local x=%d hits=%d/%d", localX, localCapsuleHits, localCapsuleClean)
	if localCapsuleClean < 20 {
		t.Fatalf("only %d clean rows to check the box-local handle capsule against", localCapsuleClean)
	}
	if localCapsuleHits != 0 {
		t.Fatalf("the handle capsule painted at the box-local x=%d: %d rows", localX, localCapsuleHits)
	}
	// The drop preview already works in window coordinates and must keep
	// matching paneDropRects.
	dropRect := a.paneDropRects(a.paneRegion().tree)[leaves[0].ID]
	a.setPaneDrop(paneDrop{Active: true, Payload: worklayout.PayloadSession, Target: leaves[0].ID, Zone: worklayout.ZoneLeft, Visible: true})
	tt.Frame()
	preview := tt.Image()
	accent := design.WorkspaceDropBand(a.palette, true)
	wantAccent := [3]uint8{accent.R, accent.G, accent.B}
	wantX := int(math.Round(float64(float32(dropRect.X) + float32(dropRect.W)/2)))
	wrongX := int(math.Round(float64(float32(dropRect.W) / 2)))
	fresh := func(img, before *image.RGBA, x int) bool {
		for cx := x - 2; cx <= x+2; cx++ {
			if nearColor(rgbAt(img, cx, y0+40), wantAccent, 10) && !nearColor(rgbAt(before, cx, y0+40), wantAccent, 10) {
				return true
			}
		}
		return false
	}
	if !fresh(preview, base, wantX) {
		t.Fatalf("the drop preview line is not at the window x=%d (dropRect=%+v)", wantX, dropRect)
	}
	if fresh(preview, base, wrongX) {
		t.Fatalf("the drop preview line was painted at the box-local x=%d", wrongX)
	}
	a.setPaneDrop(paneDrop{})
	tt.Frame()
}

// The cross anchor and the horizontal seam of a T tree follow the same
// window-origin shift as the straight seams, and every divider's hit target
// lands where its seam is painted (section 4).
func TestSidebarPaneSeamAnchorPixelsOnTee(t *testing.T) {
	a := testApp(t)
	a.sidebar = true
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	a.selectSession(a.state.Sessions[0].ID)
	tree := conversationTee()
	sessions := leafSessions(t, a, tree)
	installConversationTree(t, a, tt, tree, sessions, "conversation-1")
	chat := a.liveFrame().Rects[columnChat]
	if chat.X < 200 {
		t.Fatalf("the sidebar did not open: chat=%+v", chat)
	}
	area := a.conversationArea()
	origin := a.paneOrigin(true)
	seams := worklayout.Seams(a.paneRegion().tree, area)
	crossingX, crossingY, crossed := float64(0), float64(0), false
	for _, seam := range seams {
		if seam.Line.From.X == seam.Line.To.X && len(seam.Crossings) > 0 {
			crossingX, crossingY, crossed = seam.Line.From.X, seam.Crossings[0], true
		}
	}
	if !crossed {
		t.Fatalf("the T tree has no crossed vertical seam: %+v", seams)
	}
	img := tt.Image()
	seam := design.WorkspaceSeam(a.palette)
	windowCx := int(math.Round(float64(float32(chat.X) + float32(crossingX))))
	localCx := int(math.Round(float64(float32(crossingX))))
	windowCy := int(math.Round(float64(float32(chat.Y) + origin + float32(crossingY))))
	t.Logf("chat=%+v crossing=(%.1f,%.1f) window=(%d,%d) localX=%d", chat, crossingX, crossingY, windowCx, windowCy, localCx)
	// Two rows above and below the horizontal seam only the anchor's upright
	// bar is painted, over the vertical seam it crosses: two coats at the
	// window column, nothing at the box-local column.
	for _, dy := range []int{-2, 2} {
		y := windowCy + dy
		if hit, clean := seamPixelsNear(img, windowCx, y, 2, seam, 3, 2); !clean || !hit {
			t.Fatalf("cross anchor upright missing at window x=%d y=%d (clean=%v hit=%v)", windowCx, y, clean, hit)
		}
		for layers := 1; layers <= 3; layers++ {
			if hit, _ := seamPixelsNear(img, localCx, y, 2, seam, 3, layers); hit {
				t.Fatalf("cross anchor painted at the box-local x=%d instead of the window column %d", localCx, windowCx)
			}
		}
	}
	// The horizontal seam spans the crossed leaf in window coordinates: it
	// reaches the window's right side and never runs left of the window
	// column the crossing sits on.
	lineHits := func(x0, x1 int) (hits, samples int) {
		for x := x0; x <= x1; x += 8 {
			samples++
			if horizontalSeamAt(img, x, windowCy, seam, 3) {
				hits++
			}
		}
		return hits, samples
	}
	rightEnd := int(math.Round(float64(float32(chat.X) + float32(area.W))))
	rightHits, rightSamples := lineHits(rightEnd-140, rightEnd-20)
	if rightSamples == 0 || rightHits < rightSamples-2 {
		t.Fatalf("horizontal seam missing near the window's right edge: x=%d..%d hit %d of %d samples", rightEnd-140, rightEnd-20, rightHits, rightSamples)
	}
	leftHits, _ := lineHits(localCx+20, windowCx-20)
	if leftHits != 0 {
		t.Fatalf("horizontal seam ran left of the window column %d: %d samples hit at box-local columns %d..%d", windowCx, leftHits, localCx+20, windowCx-20)
	}
	// The horizontal seam's handle capsule follows the same window shift: its
	// top and bottom rows carry the seam token across the grip at the window
	// columns, and the box-local columns stay clear. (The seam line itself
	// runs at the capsule's middle row in both, so the probe reads the two
	// rows beside it.)
	var horizontal worklayout.Seam
	for _, seam := range seams {
		if seam.Line.From.Y == seam.Line.To.Y {
			horizontal = seam
			break
		}
	}
	if horizontal.Line.From == horizontal.Line.To {
		t.Fatalf("the T tree has no horizontal seam: %+v", seams)
	}
	hHandle := horizontal.Handle()
	if !hHandle.OK {
		t.Fatal("the horizontal seam has no handle capsule")
	}
	thickness := int(design.WorkspaceHandleWidth)
	capY := int(math.Round(float64(float32(chat.Y) + origin + float32(horizontal.Line.From.Y) - float32(thickness)/2)))
	capsuleColumns := func(x0, x1 int) (hits, clean int) {
		for x := x0; x <= x1; x++ {
			bg := rgbAt(img, x, capY-8)
			if rgbAt(img, x, capY+thickness+5) != bg {
				continue
			}
			clean++
			want := seamBlendOver(bg, seam)
			if nearColor(want, bg, 3) {
				continue
			}
			if nearColor(rgbAt(img, x, capY), want, 3) || nearColor(rgbAt(img, x, capY+thickness-1), want, 3) {
				hits++
			}
		}
		return hits, clean
	}
	capX0 := int(math.Round(float64(float32(chat.X) + float32(hHandle.Grip.Start))))
	capX1 := int(math.Round(float64(float32(chat.X) + float32(hHandle.Grip.End))))
	windowCapsuleHits, windowCapsuleClean := capsuleColumns(capX0+3, capX1-3)
	t.Logf("horizontal capsule window x=%d..%d y=%d hits=%d/%d", capX0, capX1, capY, windowCapsuleHits, windowCapsuleClean)
	if windowCapsuleClean < 36 || windowCapsuleHits < windowCapsuleClean-2 {
		t.Fatalf("the horizontal handle capsule is missing from the window columns x=%d..%d: %d of %d columns", capX0+3, capX1-3, windowCapsuleHits, windowCapsuleClean)
	}
	localX0 := int(math.Round(float64(float32(hHandle.Grip.Start))))
	localX1 := int(math.Round(float64(float32(hHandle.Grip.End))))
	if localHits, _ := capsuleColumns(localX0+3, localX1-3); localHits != 0 {
		t.Fatalf("the horizontal handle capsule painted at the box-local columns x=%d..%d: %d columns", localX0+3, localX1-3, localHits)
	}
	// Every divider's hit target lands where its seam is painted.
	for _, divider := range seams {
		hit, ok := paneSeamHit(area, origin, divider)
		if !ok {
			t.Fatalf("divider %+v has no handle", divider.Line)
		}
		want := ui.Rect{X: hit.X + float32(chat.X), Y: hit.Y + float32(chat.Y), W: hit.W, H: hit.H}
		if !hasAccessBox(tt, ui.RoleSplitter, "Conversation divider", want) {
			t.Fatalf("divider hit box is not at window box %+v", want)
		}
	}
}

// A workbench FileDrag over the shell seam handle yields the pointer to the
// conversation leaf underneath (section 4), just like a session payload: the
// handle steps aside while the file travels and the leaf resolves its greyed
// right band.
func TestFileDragOverShellSeamHandleYieldsToLeaf(t *testing.T) {
	a := fileProjectApp(t)
	a.selectSession(a.state.Sessions[0].ID)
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
