package desktop

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestRightPaneStartsBelowTitlebar(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.right = true
	tt := ui.NewTester(a.View, 1600, 1000)
	// The first frame binds the workspace to the selected conversation;
	// surfaces opened before it belong to the previous scope.
	a.workspace.OpenSurface("changes")
	tt.Frame()

	pane, ok := tt.Find("Workspace surface")
	if !ok {
		t.Fatal("right pane surface missing")
	}
	if pane.Y != titlebarBandHeight() {
		t.Fatalf("right pane surface starts at y=%v, want %v below the title bar", pane.Y, titlebarBandHeight())
	}
	tabs, ok := tt.Find("Workspace tabs")
	if !ok {
		t.Fatal("workspace tabs missing")
	}
	if band := titlebarBandHeight(); tabs.Y < 0 || tabs.Y+tabs.H > band {
		t.Fatalf("workspace tabs at %+v, want inside the %vpx titlebar band", tabs, band)
	}
	content, ok := tt.Find("No changes")
	if !ok {
		t.Fatal("changes surface content missing")
	}
	if band := titlebarBandHeight(); content.Y < band {
		t.Fatalf("pane content starts at y=%v, behind the %vpx titlebar band", content.Y, band)
	}
}

func TestFilesDockStartsBelowTitlebar(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.right, a.files = true, true
	tt := ui.NewTester(a.View, 1700, 1000)

	dock, ok := tt.Find("Files explorer")
	if !ok {
		t.Fatal("files dock surface missing")
	}
	if dock.Y != titlebarBandHeight() {
		t.Fatalf("files dock surface starts at y=%v, want %v below the title bar", dock.Y, titlebarBandHeight())
	}
	search, ok := tt.Find("Search files")
	if !ok {
		t.Fatal("files dock search missing")
	}
	if band := titlebarBandHeight(); search.Y < band {
		t.Fatalf("files dock content starts at y=%v, behind the %vpx titlebar band", search.Y, band)
	}
}

func TestTitlebarToggleStaysClickable(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.right = true
	tt := ui.NewTester(a.View, 1600, 1000)
	if err := tt.Click("Toggle right pane"); err != nil {
		t.Fatal(err)
	}
	if a.right {
		t.Fatal("titlebar pane toggle did not reach the button over the pane surface")
	}
}

func TestTitlebarKeepsConversationTitleVisibleWithLongDeviceName(t *testing.T) {
	const title = "File recovery"
	const device = "Windows Lab Workstation - EAST-07"
	const deviceLabel = "~ @ " + device
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.state.Sessions[0].Title = title
	for i := range a.state.Devices {
		if a.state.Devices[i].ID == a.deviceID {
			a.state.Devices[i].Name = device
		}
	}
	a.state.Settings.Appearance.FontSize = 20
	a.state.Settings.Appearance.ReduceMotion = true
	a.sidebar, a.right, a.files, a.captionButtons = false, true, false, true
	a.rightWidth = 520
	tt := ui.NewTester(a.View, 1600, 600)
	a.workspace.OpenSurface("changes")
	tt.Frame()
	// The same title has a different natural width on each platform.
	fullTitle, found := tt.Find(title)
	if !found || fullTitle.W <= 0 {
		t.Fatal("unconstrained conversation title missing")
	}
	tt.Resize(900, 600)
	tt.Frame()
	name, found := tt.Find(title)
	host, available := tt.Find(deviceLabel)
	if !found || !available || name.W+.5 < fullTitle.W || host.W > 140 || host.W <= 0 || host.X < name.X+name.W {
		t.Fatalf("conversation title and source device overlap or crowd the title: name=%+v full width=%v device=%+v", name, fullTitle.W, host)
	}
	deviceLabels := func() int {
		return len(slices.DeleteFunc(tt.Texts(), func(text string) bool { return text != deviceLabel }))
	}
	if got := deviceLabels(); got != 1 {
		t.Fatalf("before hover: found %d copies of %q, want 1", got, deviceLabel)
	}
	tt.MoveTo(ui.Point{X: host.X + host.W/2, Y: host.Y + host.H/2})
	tt.Advance(time.Second)
	if got := deviceLabels(); got != 2 {
		t.Fatalf("after hover: found %d copies of %q, want the title bar label and its tooltip", got, deviceLabel)
	}
	if err := tt.Click("Session information"); err != nil {
		t.Fatal(err)
	}
}
