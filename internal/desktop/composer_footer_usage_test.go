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
		{contracts.ContextUsage{}, "Context usage not reported by this harness yet"},
		{contracts.ContextUsage{Tokens: footerNumber(0)}, "0 Token used\nContext limit not reported"},
		{contracts.ContextUsage{Window: footerNumber(200000)}, "200,000 Token capacity\nWaiting for context usage"},
		{contracts.ContextUsage{Tokens: footerNumber(0), Window: footerNumber(200000)}, "0 / 200,000 Token\n200,000 Token remaining"},
		{contracts.ContextUsage{Tokens: footerNumber(240000), Window: footerNumber(200000)}, "240,000 / 200,000 Token\n0 Token remaining"},
	} {
		if got := footerContextDetails(tc.usage); got != tc.want {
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
		{contracts.ContextUsage{Tokens: footerNumber(0), Window: footerNumber(200000)}, "0/200,000 (0.0%)"},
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
		{.74, p.Muted}, {.75, p.Warning}, {.90, p.Danger},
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
		// TODO(mygo 1.0): .TextColor(a.palette.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
	if !ok || ring.W != 28 {
		t.Fatalf("side context ring missing or includes text: %+v", ring)
	}
	tt.MoveTo(ui.Point{X: ring.X + ring.W/2, Y: ring.Y + ring.H/2})
	tt.Advance(time.Second)
	if !tt.HasText("18,000/200,000 (9.0%)") || tt.HasText("150,000/200,000 (75.0%)") {
		t.Fatal("side card borrowed the main conversation's context")
	}
	if a.footerUsage.context.open || !a.sideComposer(child.ID).FooterUsage.context.open {
		t.Fatal("side popup changed main popup state")
	}
	applyFooterContext(a, child.ID, contracts.ContextUsage{})
	tt.Frame()
	if _, ok := tt.Find("Context usage in " + child.Title); ok ||
		tt.HasText("18,000/200,000 (9.0%)") || tt.HasText("150,000/200,000 (75.0%)") {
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
	if _, ok := tt.Find("Context usage"); ok || a.footerUsage.context.open {
		t.Fatal("the first user message revealed a ring without any context data")
	}
	applyFooterContext(a, a.sessionID, contracts.ContextUsage{Window: footerNumber(200000)})
	tt.Frame()
	capacityOnly, ok := tt.Find("Context usage")
	if !ok || capacityOnly.W != 28 || tt.HasText("—") {
		t.Fatalf("capacity arrival did not reveal an icon-only ring: %+v", capacityOnly)
	}
	applyFooterContext(a, a.sessionID, contracts.ContextUsage{Tokens: footerNumber(12000), Window: footerNumber(200000)})
	tt.Frame()
	reported, ok := tt.Find("Context usage")
	if !ok || tt.HasText("6%") || reported.X != capacityOnly.X || reported.W != capacityOnly.W {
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
	if !ok || ring.W != 28 || ring.H != 24 || tt.HasText("9%") || tt.HasText("Context window") {
		t.Fatalf("context entry must be only a ring: bounds=%+v texts=%v", ring, tt.Texts())
	}
	enter := func() {
		tt.MoveTo(ui.Point{X: ring.X + ring.W/2, Y: ring.Y + ring.H/2})
		tt.Advance(time.Second)
	}
	enter()
	panel, ok := tt.Find("Context window menu")
	if !ok || !tt.HasText("18,000/200,000 (9.0%)") || tt.HasText("Context usage: 9%") {
		t.Fatalf("hover did not replace the tooltip with full details: %v", tt.Texts())
	}
	tt.MoveTo(ui.Point{X: panel.X + 4, Y: panel.Y + 4})
	tt.Advance(time.Second)
	if !a.footerUsage.context.open {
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
	type windowCase struct {
		name          string
		width, height int
		want          ui.Rect
	}
	for _, card := range []struct {
		name, trigger, panel string
		width, height        float32
		cases                []windowCase
	}{
		{"context", "Context usage", "Context window menu", 360, 74, []windowCase{
			{"ordinary", 840, 560, ui.Rect{X: 456, Y: 432, W: 360, H: 74}},
			{"small-gaps-use-native-insets", 387, 132, ui.Rect{X: 8, Y: 8, W: 360, H: 70}},
			{"window-edges-use-native-insets", 384, 128, ui.Rect{X: 8, Y: 8, W: 360, H: 66}},
			{"overflow-on-both-axes", 383, 127, ui.Rect{X: 8, Y: 8, W: 360, H: 65}},
			{"oversized-card-fits-the-available-space", 160, 80, ui.Rect{X: 8, Y: 8, W: 144, H: 18}},
		}},
	} {
		t.Run(card.name, func(t *testing.T) {
			_, tt := footerUsageTester(t, contracts.ContextUsage{Tokens: footerNumber(42000), Window: footerNumber(200000)})
			activate := func() {
				t.Helper()
				tt.MoveTo(ui.Point{X: 1, Y: 1})
				for tries := 0; tries < 10 && !tt.Focused(card.trigger); tries++ {
					tt.Key(0, ui.KeyTab)
				}
				if !tt.Focused(card.trigger) {
					t.Fatal("footer trigger is not keyboard accessible")
				}
				tt.Key(0, ui.KeyEnter)
			}
			activate()
			for _, tc := range card.cases {
				t.Run(tc.name, func(t *testing.T) {
					tt.Resize(float32(tc.width), float32(tc.height))
					tt.Advance(time.Second)
					panel, ok := tt.Find(card.panel)
					if !ok || !nearRect(panel, tc.want) {
						t.Fatalf("native popover placement = %+v, %v; want %+v", panel, ok, tc.want)
					}
				})
			}
			// Reopening after the window moves must use the new anchor, not
			// the earlier card box or a retained UI Element.
			tt.Key(0, ui.KeyEscape)
			tt.Resize(840, 560)
			activate()
			tt.Advance(time.Second)
			if panel, ok := tt.Find(card.panel); !ok || panel.W != card.width || panel.H != card.height {
				t.Fatalf("reopened card lost production geometry: %+v, %v", panel, ok)
			}
		})
	}
}
