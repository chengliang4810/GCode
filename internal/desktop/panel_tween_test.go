package desktop

import (
	"fmt"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"

	"github.com/egoist/mygo/ui"
)

const panelTweenFrame = 16 * time.Millisecond

func TestCaptionStaysInsideWindowDuringWorkspaceTakeover(t *testing.T) {
	if !HideNativeWindowButtons {
		t.Skip("the platform draws its own window caption buttons")
	}
	app := testApp(t)
	firstID := app.state.Sessions[0].ID
	secondID := app.state.Sessions[1].ID
	app.selectSession(firstID)
	app.captionButtons = true
	app.sidebar, app.files, app.right = true, false, false
	first := contracts.BackgroundTask{ID: "task", SessionID: firstID, Title: "Background task", Status: "running"}
	second := contracts.BackgroundTask{ID: "other-task", SessionID: secondID, Title: "Another task", Status: "running"}
	app.state.BackgroundTasks = []contracts.BackgroundTask{first, second}
	const width, height = 900, 960
	view := ui.NewTester(app.View, width, height)
	view.SetTitleBar(ui.TitleBar{})
	view.Frame()
	settled, ok := view.Find("Close window")
	if !ok || settled.X+settled.W > width {
		t.Fatalf("missing window caption before opening the workspace: %+v", settled)
	}
	// Opening a surface expands the workspace when the window is narrower
	// than the chat, workspace and sidebar floors together.
	open := func(task contracts.BackgroundTask) {
		app.openBackgroundTask(task)
		if !app.rightExpanded && width < design.ChatMin+design.RightMin+app.sidebarWidth {
			app.toggleWorkspaceExpanded()
		}
	}
	open(first)
	check := func(stage string) {
		t.Helper()
		for frame := range 17 {
			view.Advance(16 * time.Millisecond)
			if stage == "switching tabs during a close" && frame == 8 {
				captureFrostEvidence(t, view, "workspace-caption-mid-animation")
			}
			close, ok := view.Find("Close window")
			if !ok || close.X > settled.X+1 || close.X+close.W > width {
				t.Errorf("%s frame %d: window close = %+v, normal = %+v", stage, frame, close, settled)
			}
		}
	}
	check("opening")
	if err := view.Click("Close tab " + first.Title); err != nil {
		t.Fatal(err)
	}
	view.Advance(32 * time.Millisecond)
	app.selectSession(second.SessionID)
	open(second)
	check("switching tabs during a close")
	if err := view.Click("Collapse workspace"); err != nil {
		t.Fatal(err)
	}
	check("leaving")
}

func TestBrowserViewportMenuStaysUsableWhileWorkspaceExpands(t *testing.T) {
	app := testApp(t)
	app.selectSession(app.state.Sessions[0].ID)
	app.sidebar, app.right, app.files = true, true, false
	app.workspace.OpenBrowser("")
	view := ui.NewTester(app.View, 900, 600)
	if err := view.Click("Expand workspace"); err != nil {
		t.Fatal(err)
	}
	view.Advance(64 * time.Millisecond)
	if !app.panelAnimating(1) {
		t.Fatal("expansion finished before the browser toolbar was exercised")
	}
	for _, name := range []string{"Reload page", "Device viewport", "Open in default browser"} {
		bounds, ok := view.Find(name)
		if !ok || bounds.X < 0 || bounds.W <= 0 || bounds.X+bounds.W > 900 {
			t.Fatalf("%s escaped the viewport during expansion: %+v", name, bounds)
		}
	}
	if err := view.Click("Device viewport"); err != nil {
		t.Fatal(err)
	}
	const option = "iPhone 13 / 14 (390 × 844)"
	if _, ok := view.AccessByRole(ui.RoleMenuItemRadio, option); !ok {
		t.Fatal("click did not open the browser viewport menu during expansion")
	}
	view.Advance(500 * time.Millisecond)
	if _, ok := view.AccessByRole(ui.RoleMenuItemRadio, option); !ok {
		t.Fatal("browser viewport menu closed when the workspace finished expanding")
	}
}

// Width tweens must preserve the pane's full-height layout on every frame,
// including the footer's bottom anchor, rather than expanding vertically only
// after the width has settled.
func TestPanelToggleKeepsContentHeight(t *testing.T) {
	core := projectCore(t, t.TempDir(), completeChat)
	for _, panel := range []struct {
		name, toggle, content string
		index                 int
	}{
		{"sidebar", "Toggle sidebar", "Session sidebar", 0},
		{"workspace", "Toggle right pane", "Tools workspace", 1},
		{"files", "Files", "Files explorer", 2},
	} {
		for _, mode := range []string{"light", "dark"} {
			for _, size := range []struct{ width, height int }{{900, 600}, {1600, 1000}} {
				t.Run(fmt.Sprintf("%s/%s/%dx%d", panel.name, mode, size.width, size.height), func(t *testing.T) {
					a := openTestWindow(t, core)
					a.selectSession(a.state.Sessions[0].ID)
					a.state.Settings.Appearance.Mode = mode
					a.state.Settings.Appearance.ThemeID = "gcode-" + mode
					a.state.Settings.Appearance.MotionPreference = "full"
					a.state.Settings.Appearance.ReduceMotion = false
					a.workspace.OpenSurface("changes")
					a.sidebar, a.right, a.files = panel.index == 0, panel.index == 1, panel.index == 2
					tt := ui.NewTester(a.View, float32(size.width), float32(size.height))
					defer tt.Close()
					initial, ok := tt.Find(panel.content)
					height := float32(size.height)
					if panel.index != 0 {
						height -= titlebarBandHeight() + design.WorkspaceInset
					}
					if !ok || initial.H != height {
						t.Fatalf("initial pane %+v, want height %g", initial, height)
					}
					footer, _ := tt.Find("Settings")
					check := func(stage string) {
						t.Helper()
						if a.panelPainted[panel.index] <= 0.5 {
							return
						}
						rect, found := tt.Find(panel.content)
						if !found || rect.Y != initial.Y || rect.H != initial.H {
							t.Errorf("%s: pane compressed vertically: got %+v, want y=%g h=%g", stage, rect, initial.Y, initial.H)
						}
						if panel.index == 0 {
							button, found := tt.Find("Settings")
							if !found || button.Y != footer.Y {
								t.Errorf("%s: footer left the bottom: got %+v, want y=%g", stage, button, footer.Y)
							}
						}
					}
					openWidth := a.panelPainted[panel.index]
					for _, direction := range []string{"close", "open"} {
						previous := a.panelPainted[panel.index]
						if err := tt.Click(panel.toggle); err != nil {
							t.Fatal(err)
						}
						intermediate := 0
						for frame := range int(panelTweenMax / panelTweenFrame) {
							tt.Advance(panelTweenFrame)
							check(fmt.Sprintf("%s/frame-%d", direction, frame))
							width := a.panelPainted[panel.index]
							if direction == "open" && width < previous || direction == "close" && width > previous {
								t.Fatalf("%s frame %d reversed from %g to %g", direction, frame, previous, width)
							}
							if width > 1 && width < openWidth-1 && (width > previous+1 || width < previous-1) {
								intermediate++
							}
							previous = width
						}
						tt.Advance(300 * time.Millisecond)
						check(direction + "/settled")
						want := float32(0)
						if direction == "open" {
							want = openWidth
						}
						if width := a.panelPainted[panel.index]; width != want || intermediate < 2 {
							t.Errorf("%s ended at %g, want %g with at least 2 intermediate widths, saw %d", direction, width, want, intermediate)
						}
					}
				})
			}
		}
	}
}

// A panel toggle eases its column between the painted and settled widths
// instead of flashing in or out; the content keeps the width it had so the
// moving edge reveals it rather than reflowing it every frame.
func TestPanelColumnsEaseOpenAndClose(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	openWidth := a.panelPainted[0]
	if openWidth < design.SidebarMin-1 {
		t.Fatalf("the sidebar started at %g", openWidth)
	}
	if err := tt.Click("Toggle sidebar"); err != nil {
		t.Fatal(err)
	}
	if !a.panelAnimating(0) {
		t.Fatal("closing did not start a width tween")
	}
	// Click can advance the frame clock before it returns.
	if got := a.panelPainted[0]; got <= 0 || got > openWidth+1 {
		t.Fatalf("the close snapped to %g instead of easing", got)
	}
	if got := a.panelContent[0]; got < openWidth-1 {
		t.Fatalf("the closing content was reflowed to %g", got)
	}
	tt.Advance(90 * time.Millisecond)
	mid := a.panelPainted[0]
	if mid <= 0 || mid >= openWidth-1 {
		t.Fatalf("halfway through the close the column was %g, want between", mid)
	}
	tt.Advance(300 * time.Millisecond)
	if got := a.panelPainted[0]; got != 0 {
		t.Fatalf("the closed column settled at %g", got)
	}
	if err := tt.Click("Toggle sidebar"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	if got := a.panelPainted[0]; got < openWidth-1 || got > openWidth+1 {
		t.Fatalf("the reopened column settled at %g, want its original width %g", got, openWidth)
	}
}

// Reduced motion snaps the toggle in one frame, as the reference does.
func TestPanelToggleSnapsUnderReducedMotion(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.state.Settings.Appearance.ReduceMotion = true
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	if a.panelPainted[0] < design.SidebarMin-1 {
		t.Fatal("the sidebar did not open")
	}
	if err := tt.Click("Toggle sidebar"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.panelAnimating(0) || a.panelPainted[0] != 0 {
		t.Fatalf("reduced motion eased the close: animating=%v width=%g", a.panelAnimating(0), a.panelPainted[0])
	}
}

// The columns beside the sidebar move with the seam in the same frame: a drag
// never leaves the conversation and workspace a frame behind the divider.
func TestSidebarDragMovesColumnsInTheSameFrame(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	tt := ui.NewTester(a.View, 1600, 1000)
	tt.Frame()
	divider, ok := tt.Find("Divider")
	if !ok {
		t.Fatal("sidebar divider missing")
	}
	start, ok := tt.Find("Conversation pane")
	if !ok {
		t.Fatal("conversation missing")
	}
	handle := divider.Center()
	tt.Press(handle, 0)
	defer tt.Release(handle)
	for _, dx := range []float32{40, 80, 40, 0, -10} {
		tt.MoveTo(ui.Point{X: handle.X + dx, Y: handle.Y})
		tt.Frame()
		chat, ok := tt.Find("Conversation pane")
		if !ok || chat.X != start.X+dx || chat.W != start.W-dx {
			t.Fatalf("dx=%g: the conversation column lagged the seam: start=%+v now=%+v", dx, start, chat)
		}
	}
}

func TestPanelRetargetKeepsPaintedEdgeAndDistanceTiming(t *testing.T) {
	now := time.Unix(10, 0)
	var open, close, reverse, wide panelWidthTween
	open.begin(now, 0, 256, false)
	close.begin(now, 256, 0, false)
	wide.begin(now, 0, 2048, false)
	if close.duration >= open.duration || wide.duration != panelTweenMax {
		t.Fatal("exit or distance budget lost")
	}
	for _, pair := range []struct {
		tween panelWidthTween
		to    float32
	}{{open, 256}, {close, 0}} {
		tween := pair.tween
		previous := tween.from
		for elapsed := time.Duration(0); elapsed < tween.duration; elapsed += time.Millisecond {
			current := tween.value(now.Add(elapsed), pair.to)
			if current < 0 || current > 256 || tween.closing && current > previous || !tween.closing && current < previous {
				t.Fatalf("panel reversed before its target: %g -> %g", previous, current)
			}
			previous = current
		}
		if tween.value(now.Add(tween.duration), pair.to) != pair.to || tween.running {
			t.Fatal("panel did not settle exactly")
		}
	}
	turn := now.Add(14 * time.Millisecond)
	edge := close.value(turn, 0)
	reverse.begin(turn, edge, 256, false)
	if !reverse.running || reverse.value(turn, 256) != edge || reverse.duration >= open.duration {
		t.Fatalf("short reversal at %v: %+v", edge, reverse)
	}
	reverse.begin(turn, edge, 256, true)
	if reverse.running || reverse.value(turn, 256) != 256 {
		t.Fatal("reduced motion retained a preview width")
	}
}

func TestPanelMotionCanStopMidFlight(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	tt := ui.NewTester(a.View, 1320, 880)
	if err := tt.Click("Toggle sidebar"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(32 * time.Millisecond)
	if !a.panelAnimating(0) {
		t.Fatal("no live panel")
	}
	a.state.Settings.Appearance.ReduceMotion = true
	a.refreshPanelLayout()
	tt.Frame()
	if a.panelAnimating(0) || a.panelPainted[0] != 0 {
		t.Fatalf("reduced motion left the sidebar at %g", a.panelPainted[0])
	}
}
