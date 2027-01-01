package desktop

import (
	"maps"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func footerNumber(value uint64) *uint64 { return &value }

func applyFooterContext(a *App, sessionID string, usage contracts.ContextUsage) {
	snapshot := a.state
	snapshot.ContextUsage = maps.Clone(snapshot.ContextUsage)
	snapshot.ContextUsage[sessionID] = usage
	snapshot.Revision++
	a.apply(snapshot)
}

func TestFooterContextDetailsKeepUnknownZeroAndOverCapacity(t *testing.T) {
	for _, tc := range []struct {
		usage contracts.ContextUsage
		want  string
	}{
		{contracts.ContextUsage{}, "Context usage unavailable"},
		{contracts.ContextUsage{Tokens: footerNumber(0)}, "0 Token used\nContext limit not reported"},
		{contracts.ContextUsage{Window: footerNumber(200000)}, "200,000 Token capacity\nWaiting for context usage"},
		{contracts.ContextUsage{Tokens: footerNumber(0), Window: footerNumber(200000)}, "0 / 200,000 Token\n200,000 Token remaining"},
		{contracts.ContextUsage{Tokens: footerNumber(240000), Window: footerNumber(200000)}, "240,000 / 200,000 Token\n0 Token remaining"},
	} {
		if got := footerContextDetails(tc.usage, "en"); got != tc.want {
			t.Errorf("details = %q, want %q", got, tc.want)
		}
	}
	for _, tc := range []struct {
		usage contracts.ContextUsage
		want  string
	}{
		{contracts.ContextUsage{}, "—"},
		{contracts.ContextUsage{Tokens: footerNumber(12000)}, "12,000/—"},
		{contracts.ContextUsage{Window: footerNumber(200000)}, "—/200,000"},
		{contracts.ContextUsage{Tokens: footerNumber(0), Window: footerNumber(200000)}, "0%  0 / 200,000"},
	} {
		if got := footerContextSummary(tc.usage, "en"); got != tc.want {
			t.Errorf("summary = %q, want %q", got, tc.want)
		}
	}
	p := design.Palette("gcode-dark", true)
	for _, tc := range []struct {
		fraction float64
		want     style.Color
	}{
		{.79, p.Muted}, {.80, p.Warning}, {.95, p.Danger},
	} {
		if footerUsageColor(p, tc.fraction) != tc.want {
			t.Fatalf("wrong threshold %+v", tc)
		}
	}
}

func footerUsageTester(t *testing.T, usage contracts.ContextUsage) (*App, *ui.Tester) {
	t.Helper()
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.state.ContextUsage[a.sessionID] = usage
	tt := ui.NewTester(func() {
		c := ui.Current()
		a.palette = design.Palette("gcode-dark", true)
		c.SetTheme(a.palette.UI())
		c.Root().Style(style.Font("Geist"), style.FontSize(13), style.TextColor(a.palette.Text))
		design.ApplyReferenceTypography()
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(24), style.Justify(style.End), style.Align(style.End)).Children(func() { a.composerUsage(a.currentSession(), &a.footerUsage, false) })
	}, 840, 560)
	tt.Advance(time.Second)
	return a, tt
}

func TestFooterUsageIsIndependentAcrossMainAndSide(t *testing.T) {
	a, tt, child := sideViewTester(t)
	applyFooterContext(a, a.sessionID, contracts.ContextUsage{Tokens: footerNumber(150000), Window: footerNumber(200000)})
	applyFooterContext(a, child.ID, contracts.ContextUsage{Tokens: footerNumber(18000), Window: footerNumber(200000)})
	tt.Frame()
	ring, ok := tt.Find("Context usage in " + child.Title)
	if !ok || ring.W <= 28 {
		t.Fatalf("side context ring missing its percentage: %+v", ring)
	}
	tt.MoveTo(ui.Point{X: ring.X + ring.W/2, Y: ring.Y + ring.H/2})
	tt.Advance(time.Second)
	if !tt.HasText("9%  18,000 / 200,000") || tt.HasText("75%  150,000 / 200,000") {
		t.Fatal("side card borrowed the main conversation's context")
	}
	if a.footerUsage.contextVisible.Peek() || !a.sideComposer(child.ID).FooterUsage.contextVisible.Peek() {
		t.Fatal("side popup changed main popup state")
	}
	applyFooterContext(a, child.ID, contracts.ContextUsage{})
	tt.Frame()
	if _, ok := tt.Find("Context usage in " + child.Title); ok ||
		tt.HasText("9%  18,000 / 200,000") || tt.HasText("75%  150,000 / 200,000") {
		t.Fatal("side ring must hide without its own context and never borrow the parent context")
	}
	if _, ok := tt.Find("Context usage"); !ok {
		t.Fatal("clearing the side context also hid the main conversation ring")
	}
}

func TestFooterContextAppearsWithFirstReportedUsageAndKeepsItsWidth(t *testing.T) {
	a, tt := footerUsageTester(t, contracts.ContextUsage{})
	if _, ok := tt.Find("Context usage"); ok {
		t.Fatal("an unreported context exposed the context ring")
	}
	// A sent user message is not evidence of context usage: until the first
	// reply reports a count or a capacity, the ring and its card stay hidden.
	a.state.Messages[a.sessionID] = []contracts.Message{{ID: "first-user-message", Role: "user", SessionID: a.sessionID}}
	tt.Frame()
	if _, ok := tt.Find("Context usage"); ok || a.footerUsage.contextVisible.Peek() {
		t.Fatal("the first user message revealed a ring without any context data")
	}
	applyFooterContext(a, a.sessionID, contracts.ContextUsage{Window: footerNumber(200000)})
	tt.Frame()
	capacityOnly, ok := tt.Find("Context usage")
	if !ok || capacityOnly.W <= 28 || !tt.HasText("—") {
		t.Fatalf("capacity arrival did not reveal an fixed-width meter: %+v", capacityOnly)
	}
	applyFooterContext(a, a.sessionID, contracts.ContextUsage{Tokens: footerNumber(12000), Window: footerNumber(200000)})
	tt.Advance(time.Second)
	reported, ok := tt.Find("Context usage")
	if !ok || !tt.HasText("6%") || reported.X != capacityOnly.X || reported.W != capacityOnly.W {
		t.Fatalf("reported usage shifted the context ring: before=%+v after=%+v", capacityOnly, reported)
	}
	// A count without a capacity is still a real report and keeps the ring.
	applyFooterContext(a, a.sessionID, contracts.ContextUsage{Tokens: footerNumber(12000)})
	tt.Frame()
	if _, ok := tt.Find("Context usage"); !ok {
		t.Fatal("a reported count without capacity hid the context ring")
	}
}

func TestFooterContextHoverShowsDetailsAndDismisses(t *testing.T) {
	a, tt := footerUsageTester(t, contracts.ContextUsage{Tokens: footerNumber(18000), Window: footerNumber(200000)})
	ring, ok := tt.Find("Context usage")
	if !ok || ring.W <= 28 || ring.H != 24 || !tt.HasText("9%") || tt.HasText("Context window") {
		t.Fatalf("context entry must be a ring with percentage: bounds=%+v texts=%v", ring, tt.Texts())
	}
	enter := func() {
		tt.MoveTo(ui.Point{X: ring.X + ring.W/2, Y: ring.Y + ring.H/2})
		tt.Advance(time.Second)
	}
	enter()
	panel, ok := tt.Find("Context window menu")
	if !ok || !tt.HasText("9%  18,000 / 200,000") || tt.HasText("Context usage: 9%") {
		t.Fatalf("hover did not replace the tooltip with full details: %v", tt.Texts())
	}
	tt.MoveTo(ui.Point{X: panel.X + 4, Y: panel.Y + 4})
	tt.Advance(time.Second)
	if !a.footerUsage.contextVisible.Peek() {
		t.Fatal("entering the details panel closed it")
	}
	enter()
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if _, ok := tt.Find("Context window menu"); ok {
		t.Fatal("Escape reopened the panel under the stationary pointer")
	}
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.Advance(time.Second)
	enter()
	if _, ok := tt.Find("Context window menu"); !ok {
		t.Fatal("leaving and reentering did not restore hover")
	}
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.Advance(time.Second)
	if _, ok := tt.Find("Context window menu"); ok {
		t.Fatal("leaving the ring and details panel did not dismiss it")
	}
}

func TestFooterUsagePopoversFollowNativeWindowPlacement(t *testing.T) {
	a, tt := footerUsageTester(t, contracts.ContextUsage{Tokens: footerNumber(42000), Window: footerNumber(200000)})
	defer tt.Close()
	activate := func() {
		t.Helper()
		tt.MoveTo(ui.Point{X: 1, Y: 1})
		for tries := 0; tries < 10 && !tt.Focused("Context usage"); tries++ {
			tt.Key(0, ui.KeyTab)
		}
		if !tt.Focused("Context usage") {
			t.Fatal("footer trigger is not keyboard accessible")
		}
		tt.Key(0, ui.KeyEnter)
		tt.Advance(time.Second)
	}
	bounds := func(label string) ui.Rect {
		t.Helper()
		box, ok := tt.Find(label)
		if !ok || box.Empty() {
			t.Fatalf("missing %q in %v", label, tt.Texts())
		}
		return box
	}

	activate()
	// Native fonts have different line heights. Measure the laid-out content
	// independently of the popup, including the model chip's vertical inset.
	title, model := bounds("Context"), bounds(a.currentSession().ModelID)
	meter, summary := bounds("context-capacity-progress"), bounds("21%  42,000 / 200,000")
	action := bounds("Each request")
	const modelInset, contentInset = 3, 11
	if max(title.Y+title.H, model.Y+model.H+modelInset) > meter.Y ||
		meter.Y+meter.H > summary.Y || summary.Y+summary.H > action.Y {
		t.Fatalf("overlapping context rows: %v %v %v %v %v", title, model, meter, summary, action)
	}
	height := action.Y + action.H - min(title.Y, model.Y-modelInset) + 2*contentInset
	ordinary := ui.Rect{X: 494, Y: 506 - height, W: 322, H: height}
	for _, tc := range []struct {
		name          string
		width, height float32
		want          ui.Rect
	}{
		{"ordinary", 840, 560, ordinary},
		{"moved-anchor", 640, 480, ui.Rect{X: 294, Y: 426 - height, W: 322, H: height}},
		{"small-gaps-use-native-insets", 387, 132, ui.Rect{X: 41, Y: 8, W: 322, H: 70}},
		{"window-edges-use-native-insets", 384, 128, ui.Rect{X: 38, Y: 8, W: 322, H: 66}},
		{"overflow-on-both-axes", 383, 127, ui.Rect{X: 37, Y: 8, W: 322, H: 65}},
		{"oversized-card-fits-the-available-space", 160, 80, ui.Rect{X: 8, Y: 8, W: 144, H: 18}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tt.Resize(tc.width, tc.height)
			tt.Advance(time.Second)
			panel, ok := tt.Find("Context window menu")
			if !ok || !nearRect(panel, tc.want) {
				t.Fatalf("native popover placement = %+v, %v; want %+v", panel, ok, tc.want)
			}
		})
	}
	tt.Key(0, ui.KeyEscape)
	tt.Resize(840, 560)
	activate()
	if panel := bounds("Context window menu"); !nearRect(panel, ordinary) {
		t.Fatalf("reopened popover = %+v, want %+v", panel, ordinary)
	}
}
