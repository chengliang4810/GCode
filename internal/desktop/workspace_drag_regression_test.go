package desktop

import (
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

func TestClosingLeafKeepsComposerFileReference(t *testing.T) {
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
	ref := contracts.PromptReference{Kind: "file", ID: "go.mod", Label: "go.mod"}
	if a.draft != ref.Markdown() || a.prompt.doc == nil || promptCanonical(a.prompt.doc.Text()) != a.draft {
		t.Errorf("file reference after closing sibling: draft=%q, want %q", a.draft, ref.Markdown())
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
	a.switchPaneLayout(backProj.ID, true)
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

func TestSeamAndDropPreviewPixelsWithSidebar(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			a := testApp(t)
			a.state.Settings.Appearance.Mode = mode
			a.state.Settings.Appearance.ThemeID = "gcode-" + mode
			a.saveSettings()
			a.sidebar = true
			a.selectSession(a.state.Sessions[0].ID)
			tt := ui.NewTester(a.View, 1600, 1000)
			defer tt.Close()
			tt.Frame()
			tree := conversationTee()
			installConversationTree(t, a, tt, tree, leafSessions(t, a, tree), "conversation-1")
			chat := a.liveFrame().Rects[columnChat]
			if chat.X < 200 || a.palette.Dark != (mode == "dark") {
				t.Fatalf("sidebar or theme missing: %+v", chat)
			}
			base := tt.Image()
			bg := rgbAt(base, 1598, 400)
			accent := a.palette.Accent
			ink := [3]uint8{accent.R, accent.G, accent.B}
			for _, seam := range worklayout.Seams(tree, a.conversationArea()) {
				segment := seam.Handle()
				if !segment.OK {
					t.Fatal("missing divider handle")
				}
				x, y := float32(chat.X+segment.Line.From.X), float32(chat.Y+segment.Line.From.Y)
				zone := ui.Rect{W: design.WorkspaceGap, H: design.WorkspaceHandleLength}
				if paneSeamAxis(seam) {
					y = float32(chat.Y + segment.Grip.Mid())
				} else {
					x = float32(chat.X + segment.Grip.Mid())
					zone.W, zone.H = zone.H, zone.W
				}
				zone.X, zone.Y = x-zone.W/2, y-zone.H/2
				if !nearColor(rgbAt(base, int(x), int(y)), bg, 1) {
					t.Fatalf("divider at rest marked an empty gutter in %v", zone)
				}
				tt.MoveTo(zone.Center())
				tt.Frame()
				hovered := tt.Image()
				if count := newColorPixels(base, hovered, zone, ink, 10); count < 40 {
					t.Fatalf("divider at %v has only %d new accent pixels on hover", zone, count)
				}
				local := zone
				local.X -= float32(chat.X)
				if count := newColorPixels(base, hovered, local, ink, 10); count != 0 {
					t.Fatalf("divider also drawn in local coordinates: %v", local)
				}
				tt.MoveTo(ui.Point{X: 100, Y: 100})
				tt.Frame()
				if !nearColor(rgbAt(tt.Image(), int(x), int(y)), bg, 1) {
					t.Fatal("divider stayed visible after leaving gutter")
				}
			}
			box := dropPreviewLeafBox(a, "conversation-1")
			a.setPaneDrop(paneDrop{Active: true, Payload: worklayout.PayloadSession, Target: "conversation-1", Zone: worklayout.ZoneLeft, Visible: true})
			tt.Frame()
			preview := tt.Image()
			_, line := a.dropBandGeometry(box, worklayout.SideLeft, design.WorkspaceDropLine)
			tint := design.WorkspaceDropBand(a.palette, true)
			want := [3]uint8{tint.R, tint.G, tint.B}
			if count := newColorPixels(base, preview, line, want, 10); count < int(line.H) {
				t.Fatalf("drop line at %v has only %d new pixels", line, count)
			}
			line.X -= float32(chat.X)
			if count := newColorPixels(base, preview, line, want, 10); count > 0 {
				t.Fatalf("drop preview also drawn at local coordinates: %v", line)
			}
			a.clearPaneDrop()
		})
	}
}

// A workbench FileDrag over the shell seam handle yields the pointer to the
// conversation leaf underneath (section 4), just like a session payload: the
// handle steps aside so even the last few pixels accept a reference.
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
		if box, ok := seamHandleHit(worklayout.HandleSegment(seam.Line, seam.Crossings)); ok {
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
	if !drop.Active || drop.Target != "conversation-1" || drop.Disabled || drop.Intent.Kind != worklayout.IntentReference || !promptHasReference(a.draft, contracts.PromptReference{Kind: "file", ID: "go.mod"}) {
		t.Errorf("file reference at seam: %+v, draft=%q", drop, a.draft)
	}
}
