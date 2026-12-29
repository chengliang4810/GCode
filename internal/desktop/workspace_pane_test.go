package desktop

import (
	"math"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/workbench"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
)

// The fixture language is English, so the tests name the header's controls as
// the view does there: tr() reads the window's language and cannot run outside a
// render.
func paneGripName(title string) string  { return "Move conversation " + title }
func paneCloseName(title string) string { return "Close conversation " + title }

// conversationLeaf is the region's leaf of one pane ID, as the resolver sees it.
func conversationLeaf(id worklayout.PaneID) worklayout.Leaf {
	return worklayout.Leaf{Kind: worklayout.PaneKindSession, ID: id}
}

// chatPaneFrame is the frame a standalone conversation tester draws with: the
// active leaf's own cache and scroll, laid out at the width the tester gives
// the view.
func chatPaneFrame(a *App, width float32) paneFrame {
	return a.livePaneFrame(a.paneRegion().active, func() float32 { return width })
}

// splitTestApp opens two conversation leaves and returns the app, its tester and
// the leaf IDs in window order.
func splitTestApp(t *testing.T) (*App, *ui.Tester, []worklayout.Leaf) {
	t.Helper()
	return splitApp(t, testApp(t))
}
func splitApp(t *testing.T, a *App) (*App, *ui.Tester, []worklayout.Leaf) {
	t.Helper()
	secondID := a.state.Sessions[1].ID
	a.sidebar = false
	// The region resolves a split against the window it has drawn, so the frame
	// comes first.
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	a.selectSession(a.state.Sessions[0].ID)
	a.openSessionBeside(secondID)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 2 {
		t.Fatalf("split opened %d leaves, want 2", len(leaves))
	}
	return a, tt, leaves
}

// The resolver layer is wired, not re-implemented: each payload and zone lands on
// the intent section 7 names, and the leaf's own declaration greys what it does
// not take.
func TestPaneDropMatrix(t *testing.T) {
	a, _, leaves := splitTestApp(t)
	firstID := a.state.Sessions[0].ID
	secondID := a.state.Sessions[1].ID
	thirdID := addDesktopSession(t, a, a.projectID, "Third conversation")
	first, second := leaves[0].ID, leaves[1].ID
	for _, tc := range []struct {
		name string
		drag paneDrag
		zone worklayout.Zone
		// target defaults to the second leaf; a payload is never resolved
		// against its own leaf unless a case says so.
		target   worklayout.PaneID
		want     worklayout.IntentKind
		disabled bool
	}{
		{"sidebar conversation in the middle", paneDrag{kind: worklayout.PayloadSession, session: thirdID, label: "Third"}, worklayout.ZoneCenter, "", worklayout.IntentReference, false},
		{"sidebar conversation on an edge", paneDrag{kind: worklayout.PayloadSession, session: thirdID, label: "Third"}, worklayout.ZoneLeft, "", worklayout.IntentSplit, false},
		{"open conversation on an edge", paneDrag{kind: worklayout.PayloadSession, pane: first, session: firstID, label: "First"}, worklayout.ZoneRight, "", worklayout.IntentMove, false},
		{"open conversation in the middle", paneDrag{kind: worklayout.PayloadSession, pane: first, session: firstID, label: "First"}, worklayout.ZoneCenter, "", worklayout.IntentReference, false},
		{"a conversation on its own leaf", paneDrag{kind: worklayout.PayloadSession, pane: first, session: firstID, label: "First"}, worklayout.ZoneTop, first, worklayout.IntentNone, true},
		{"file in the middle", paneDrag{kind: worklayout.PayloadFile, path: "internal/app.go", label: "internal/app.go"}, worklayout.ZoneCenter, "", worklayout.IntentReference, false},
		{"file on an edge", paneDrag{kind: worklayout.PayloadFile, path: "internal/app.go", label: "internal/app.go"}, worklayout.ZoneBottom, "", worklayout.IntentReference, false},
		// The target is one half of a 1600 point column: 400 points cannot hold
		// the terminal's sixty columns at a 7.8 point cell, so the band is greyed
		// by the geometry, not by the leaf kind (section 3).
		{"terminal on an edge", terminalPaneDrag("terminal-1", "Terminal"), worklayout.ZoneRight, "", worklayout.IntentSplit, true},
		{"terminal in the middle", terminalPaneDrag("terminal-1", "Terminal"), worklayout.ZoneCenter, "", worklayout.IntentNone, true},
		{"workspace tab on an edge", workspacePaneDrag(workbench.TabRef{Kind: "files", ID: "files"}, "Files"), worklayout.ZoneLeft, "", worklayout.IntentSplit, false},
		{"workspace tab in the middle", workspacePaneDrag(workbench.TabRef{Kind: "files", ID: "files"}, "Files"), worklayout.ZoneCenter, "", worklayout.IntentNone, true},
		{"message in the middle", paneDrag{kind: worklayout.PayloadMessage, session: secondID}, worklayout.ZoneCenter, "", worklayout.IntentReference, true},
		{"pane header in the middle", paneDrag{kind: worklayout.PayloadPaneHeader, pane: first, session: firstID}, worklayout.ZoneCenter, "", worklayout.IntentReorder, false},
		{"pane header on an edge", paneDrag{kind: worklayout.PayloadPaneHeader, pane: first, session: firstID}, worklayout.ZoneLeft, "", worklayout.IntentMove, false},
		{"file from another app", paneDrag{kind: worklayout.PayloadForeignFile, path: "/tmp/report.pdf", label: "report.pdf"}, worklayout.ZoneCenter, "", worklayout.IntentReference, true},
		{"prompt item", paneDrag{kind: worklayout.PayloadPromptItem, label: "Compact"}, worklayout.ZoneCenter, "", worklayout.IntentReference, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := tc.target
			if target == "" {
				target = second
			}
			drop := a.resolvePaneDrop(tc.drag, conversationLeaf(target), tc.zone)
			if drop.Intent.Kind != tc.want {
				t.Fatalf("intent = %v, want %v", drop.Intent.Kind, tc.want)
			}
			if drop.Disabled != tc.disabled {
				t.Fatalf("disabled = %v, want %v", drop.Disabled, tc.disabled)
			}
		})
	}
}

func paneHeaderBox(a *App, id worklayout.PaneID) worklayout.Rect {
	r := paneLeafBox(a, id)
	r.Y -= float64(a.shellBand)
	r.H = float64(a.shellBand)
	return r
}

func TestSplitLeafHeaderAndGrip(t *testing.T) {
	a, tt, leaves := splitTestApp(t)
	defer tt.Close()
	for _, leaf := range leaves {
		title := a.paneTitle(a.sessionOfLeaf(leaf.ID), true)
		header := paneHeaderBox(a, leaf.ID)
		button, ok := tt.Find("Open conversation " + title)
		if !ok || !insideLeaf(button, header) || float64(button.X) > header.X+header.W/3 {
			t.Fatalf("missing leading title %v in %v", button, header)
		}
		grip, ok := tt.Find(paneGripName(title))
		if !ok || !button.Contains(grip.Center()) {
			t.Fatalf("missing drag target on title: %v in %v", grip, button)
		}
		close, ok := tt.Find(paneCloseName(title))
		if !ok || !insideLeaf(close, header) || close.X < button.X+button.W+24 || math.Abs(float64(close.Center().Y-button.Center().Y)) > 1 {
			t.Fatalf("title, free window drag area and close button: %v, %v", button, close)
		}
		tt.MoveTo(close.Center())
		tt.Frame()
		if got, ok := tt.Find("Open conversation " + title); !ok || got != button {
			t.Fatalf("title moved or disappeared on hover: %v -> %v", button, got)
		}
		if err := tt.Click("Open conversation " + title); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.paneRegion().active != leaf.ID || a.paneDrop().Active {
			t.Fatal("clicking a title must activate the conversation without dragging")
		}
	}
}

func TestPaneHeaderKeyboardGrip(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			a := testApp(t)
			terminal := addDesktopTerminal(t, a)
			a.state.Settings.Appearance.Mode = mode
			a.state.Settings.Appearance.ThemeID = "gcode-" + mode
			a.saveSettings()
			a.sidebar = false
			session := a.state.Sessions[0]
			a.selectSession(session.ID)
			tt := ui.NewTester(a.View, 2000, 880)
			t.Cleanup(tt.Close)
			tt.Frame()
			if _, ok := a.openTerminalPane(firstConversationPane, worklayout.SideRight, terminal); !ok {
				t.Fatal("could not split off the terminal")
			}
			if _, ok := a.openWorkspacePane(firstConversationPane, worklayout.SideRight, workbench.TabRef{}); !ok {
				t.Fatal("could not split off the workspace")
			}
			tt.Frame()
			if a.palette.Dark != (mode == "dark") {
				t.Fatalf("expected %s theme", mode)
			}
			tt.MoveTo(conversationAreaBox(t, tt).Center())
			for _, label := range []string{"terminal Terminal", "workspace Workspace"} {
				t.Run(label, func(t *testing.T) {
					closeLabel, gripLabel := "Close "+label, "Move "+label
					grip, visible := tt.Find(gripLabel)
					if !visible || grip.W < design.WorkspacePaneGripHit || grip.H < design.WorkspacePaneGripHit {
						t.Fatalf("missing title handle: %+v", grip)
					}
					if err := tt.Focus(gripLabel); err != nil {
						t.Fatal(err)
					}
					tt.Key(0, ui.KeyTab)
					if !tt.Focused(closeLabel) {
						t.Fatal("Tab did not reach the close button")
					}
					captureTitlebarImage(t, "split-"+mode+"-"+strings.Fields(label)[0], tt)
					tt.Key(ui.Shift, ui.KeyTab)
					if !tt.Focused(gripLabel) {
						t.Fatal("Shift+Tab did not return to the title")
					}
					if got, ok := tt.Find(gripLabel); !ok || got != grip {
						t.Fatalf("keyboard focus changed the title: %v -> %v", grip, got)
					}
				})
			}
		})
	}
}

func TestPaneHeaderDragKeepsAdjacentTitle(t *testing.T) {
	a, tt, leaves := splitTestApp(t)
	defer tt.Close()
	from := paneGrip(t, tt, a.sessionOfLeaf(leaves[0].ID).Title)
	other := "Open conversation " + a.sessionOfLeaf(leaves[1].ID).Title
	title, ok := tt.Find(other)
	if !ok {
		t.Fatal("missing adjacent title")
	}
	tt.Press(from, 0)
	held := ui.Point{X: from.X + 15, Y: from.Y + 10}
	tt.MoveTo(held)
	tt.Frame()
	if !a.paneDrop().Header || a.paneDrop().Target != "" {
		t.Fatal("drag within own card should not select a destination")
	}
	captureTitlebarImage(t, "split-drag", tt)
	if got, ok := tt.Find(other); !ok || title != got {
		t.Fatal("adjacent title moved before crossing into its slot")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Release(held)
	if got, ok := tt.Find(other); !ok || title != got || a.paneDrop().Header {
		t.Fatal("cancel changed the adjacent title")
	}
}

func TestNarrowLeafKeepsNameAndGrip(t *testing.T) {
	a := testApp(t)
	secondID := a.state.Sessions[1].ID
	tt := ui.NewTester(a.View, 1320, 700)
	tt.Frame()
	a.selectSession(a.state.Sessions[0].ID)
	a.openSessionBeside(secondID)
	a.sidebar = false
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	tt.Resize(744, 700)
	tt.Frame()
	width := paneLeafBox(a, leaves[0].ID).W
	if width > 370 {
		t.Fatalf("leaf is %g wide, want a narrow one", width)
	}
	title := a.paneTitle(a.sessionOfLeaf(leaves[0].ID), true)
	if _, ok := tt.Find(paneCloseName(title)); !ok {
		t.Fatal("narrow leaf lost its header")
	}
	header, ok := tt.Find(paneCloseName(title))
	if !ok {
		t.Fatal("narrow leaf lost its close control")
	}
	if _, ok := tt.Find("pane-branch:" + string(leaves[0].ID)); ok {
		t.Fatal("narrow leaf kept its branch")
	}
	tt.MoveTo(header.Center())
	if _, ok := tt.Find(paneGripName(title)); !ok {
		t.Fatal("narrow leaf lost its grip")
	}
}

// A grip takes the documented 24pt target, wider than its glyph, so a finger or
// a shaky hand still grabs it (section 5).
func TestPaneGripHitTarget(t *testing.T) {
	a, tt, leaves := splitTestApp(t)
	title := a.paneTitle(a.sessionOfLeaf(leaves[0].ID), true)
	paneGrip(t, tt, title)
	box, ok := tt.Find(paneGripName(title))
	if !ok {
		t.Fatal("grip missing")
	}
	if box.W < design.WorkspacePaneGripHit || box.H < design.WorkspacePaneGripHit {
		t.Fatalf("grip target is %gx%g, want at least %g", box.W, box.H, design.WorkspacePaneGripHit)
	}
}

// Closing one leaf promotes its sibling and keeps its identity; closing the last
// leaf leaves the canvas rather than an empty column (section 3).
func TestCloseLeafPromotesItsSibling(t *testing.T) {
	a, tt, leaves := splitTestApp(t)
	firstTitle := a.paneTitle(a.sessionOfLeaf(leaves[0].ID), true)
	if err := tt.Click(paneCloseName(firstTitle)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if after := worklayout.Leaves(a.paneRegion().tree); len(after) != 1 || after[0].ID != leaves[1].ID {
		t.Fatalf("closing left %+v, want the sibling %v alone", after, leaves[1].ID)
	}
	if a.sessionID != a.paneSession(leaves[1].ID) {
		t.Fatalf("closing moved the focus to %q", a.sessionID)
	}
	// The sibling is alone now, so it keeps today's single-pane frame and
	// draws no header to press: closing it goes through the same leaf
	// operation the header would run.
	lastTitle := a.paneTitle(a.sessionOfLeaf(leaves[1].ID), true)
	if _, ok := tt.Find(paneCloseName(lastTitle)); ok {
		t.Fatal("a lone leaf drew a header over the window's title bar")
	}
	a.closePane(leaves[1].ID)
	tt.Frame()
	if a.sessionID != "" {
		t.Fatalf("closing the last leaf left the focus on %q", a.sessionID)
	}
	if leaves := worklayout.Leaves(a.paneRegion().tree); len(leaves) != 1 {
		t.Fatalf("the region kept %d leaves after its last closed", len(leaves))
	}
}

func TestSidebarRowHidesGripInSplit(t *testing.T) {
	a := testApp(t)
	secondID := a.state.Sessions[1].ID
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	a.selectSession(a.state.Sessions[0].ID)
	a.openSessionBeside(secondID)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	inactive := leaves[0]
	session, _ := a.sessionByID(a.paneSession(inactive.ID))
	if a.paneSession(a.paneRegion().active) == a.paneSession(inactive.ID) {
		t.Fatal("the fixture expected the split leaf to hold the focus")
	}
	row, ok := tt.Find(session.Title)
	if !ok {
		t.Fatal("sidebar row missing")
	}
	tt.MoveTo(row.Center())
	tt.Frame()
	if _, ok := tt.Find(sidebarGripName(session.Title)); ok {
		t.Fatal("split row still shows a second grip")
	}
	if err := tt.Click(session.Title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.sessionID != session.ID || a.paneRegion().active != inactive.ID {
		t.Fatalf("pressing the row focused %q on %q, want %q", a.sessionID, a.paneRegion().active, inactive.ID)
	}
	if a.paneDrop().Active {
		t.Fatal("focusing a leaf started a drag")
	}
}

// Every drop semantic has a keyboard equivalent in the command palette (section
// 11): opening a conversation on the right, inserting it as a reference and
// moving this conversation to the next pane.
func TestPaletteOffersPaneCommands(t *testing.T) {
	a, tt, leaves := splitTestApp(t)
	firstID, secondID := a.state.Sessions[0].ID, a.state.Sessions[1].ID
	addDesktopSession(t, a, a.projectID, "Additional conversation")
	commands := func(query string) []paletteRow {
		a.commands.tab, a.paletteQuery = 2, query
		return a.paletteRows()
	}
	has := func(rows []paletteRow, key string) bool {
		for _, row := range rows {
			if row.key == key {
				return true
			}
		}
		return false
	}
	if rows := commands("next pane"); !has(rows, "pane-move") {
		t.Fatalf("no move command: %+v", rows)
	}
	rows := commands("open on the right")
	splitAny := false
	for _, row := range rows {
		if strings.HasPrefix(row.command, "pane:split:") {
			splitAny = true
		}
	}
	if !splitAny {
		t.Fatalf("no open-on-the-right command: %+v", rows)
	}
	rows = commands("reference")
	referenceAny := false
	for _, row := range rows {
		if strings.HasPrefix(row.command, "pane:reference:") {
			referenceAny = true
		}
	}
	if !referenceAny {
		t.Fatalf("no reference command: %+v", rows)
	}
	_ = tt
	// The move command moves the active leaf beside the next one, as the drop
	// does, and keeps one leaf per conversation.
	a.paneRegion().active = leaves[0].ID
	if ok := a.runPaneCommand(nil, "pane:move"); !ok {
		t.Fatal("the move command ran nothing")
	}
	after := worklayout.Leaves(a.paneRegion().tree)
	if len(after) != 2 || after[1].ID != leaves[0].ID {
		t.Fatalf("move left %+v, want the active leaf beside the next one", after)
	}
	// The reference command inserts the same chip a center drop does.
	a.selectSession(firstID)
	before := a.draft
	if ok := a.runPaneCommand(nil, "pane:reference:"+secondID); !ok {
		t.Fatal("the reference command ran nothing")
	}
	ref := contracts.PromptReference{Kind: "session", ID: secondID, Label: ""}
	if !promptHasReference(a.draft, ref) || a.draft == before {
		t.Fatalf("reference command left the draft %q", a.draft)
	}
}

// A lone conversation keeps today's single-pane frame: the leaf fills the
// conversation column, no header is drawn in place of the window's title bar, and
// the composer sits where it always has (section 3's regression baseline).
func TestLoneLeafKeepsTheSinglePaneFrame(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	a.selectSession(a.state.Sessions[0].ID)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 1 {
		t.Fatalf("the fixture opened %d leaves", len(leaves))
	}
	if box, chat := paneLeafBox(a, leaves[0].ID), a.liveFrame().Rects[columnChat]; box != chat {
		t.Fatalf("lone leaf box %+v, want the conversation column %+v", box, chat)
	}
	if _, ok := tt.Find(paneCloseName(a.paneTitle(a.currentSession(), true))); ok {
		t.Fatal("a lone leaf drew a header over the window's title bar")
	}
	if _, ok := tt.Find("Message"); !ok {
		t.Fatal("the composer left the lone leaf")
	}
}
