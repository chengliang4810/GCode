package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

// The phone's two shapes: one pane at a time on a portrait phone, and the list
// beside the open conversation once the window is wide enough. These tests read
// the built screen, not a window: they prove the layout and the state it shows,
// not how the pixels land on a device.

// paneCentre is the x a finger aims at for the composer: the middle of the
// conversation pane, which is the middle of the window when the list is not
// shown.
func paneCentre(k tokens, width int) float32 {
	w := float32(width)
	if w < k.WideAt {
		return w / 2
	}
	return k.ListWidth + (w-k.ListWidth)/2
}

// rowInfo is what assistive technology sees of the row a conversation is
// listed as, found by the name it starts with.
func rowInfo(t *testing.T, tt *ui.Tester, prefix string) ui.AccessInfo {
	t.Helper()
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && strings.HasPrefix(info.Name, prefix) {
			return info
		}
	}
	t.Fatalf("no row named %q: %v", prefix, tt.Texts())
	return ui.AccessInfo{}
}

// twoConversations is one host with an open conversation and another one to
// choose, the state the list is for.
func twoConversations() *app {
	a := newApp()
	a.projectID = unassignedProjectID
	a.link.phase = phaseLive
	a.link.host = "wss://example.test#workstation"
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{
			{ID: "s1", Title: "Fix the build", ModelID: "m", UpdatedAt: time.Now()},
			{ID: "s2", Title: "New conversation", ModelID: "m", UpdatedAt: time.Now().Add(-time.Hour)},
		},
		Messages: map[string][]contracts.Message{
			"s1": {{
				ID: "m1", SessionID: "s1", Role: "assistant",
				Blocks: []contracts.Block{{ID: "b1", Kind: "text", Text: "I fixed the build."}},
			}},
		},
	}
	return a
}

// A wide window shows the list and the open conversation at once: opening a
// conversation no longer replaces the list, which is the one thing a tablet or
// a landscape phone has room for that a portrait phone does not.
func TestAWideWindowShowsTheListAndTheConversationTogether(t *testing.T) {
	a := twoConversations()
	a.screen = screenSessions
	// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	k := phoneTokens()
	width := int(k.WideAt) + 200 // 800, the landscape phone and the tablet
	tt := ui.NewTester(func() { a.view() }, width, 800)
	tt.Frame()

	if !tt.HasText("Fix the build") || !tt.HasText("New conversation") {
		t.Fatalf("the wide window lost the list: %v", tt.Texts())
	}
	// Nothing is open yet, and the right-hand pane says so instead of showing
	// an empty transcript.
	if !tt.HasText(a.t("No conversation open")) {
		t.Fatalf("the empty conversation pane does not say what it wants: %v", tt.Texts())
	}

	row := rowBox(t, tt, "Fix the build")
	if row.W > k.ListWidth {
		t.Fatalf("a list row is %g DIP wide, over the list's column of %g", row.W, k.ListWidth)
	}
	tt.ClickAt(row.X+row.W/2, row.Y+row.H/2)
	tt.Frame()
	if a.openSession != "s1" || a.screen != screenTranscript {
		t.Fatalf("opening a row left session=%q screen=%d", a.openSession, a.screen)
	}
	// Both panes are still there: the conversation did not replace the list.
	if !tt.HasText("New conversation") {
		t.Fatalf("opening a conversation hid the list: %v", tt.Texts())
	}
	// The same text may be visible as a conversation-list preview. The
	// transcript body must also be exposed as text inside the right pane.
	if !slices.ContainsFunc(tt.AccessAll(), func(node ui.AccessInfo) bool {
		return node.Role == ui.RoleText && node.Name == "I fixed the build." && node.Bounds.X >= k.ListWidth
	}) {
		t.Fatalf("the conversation pane lost its message: %v", tt.Texts())
	}
	homeNewMenuBox(t, tt, a)
	if _, found := tt.AccessByRole(ui.RoleButton, "workstation"); found {
		t.Fatal("unexpected device selector in the wide list header")
	}
}

// The breakpoint is one width for the whole app: under it the window is a
// portrait phone and keeps one pane, at it the list takes its column and the
// conversation keeps the rest.
func TestTheWideLayoutStartsAtItsBreakpoint(t *testing.T) {
	// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	k := phoneTokens()
	for _, tc := range []struct {
		name  string
		width int
		wide  bool
	}{
		{"one DIP under", int(k.WideAt) - 1, false},
		{"at the breakpoint", int(k.WideAt), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := twoConversations()
			a.screen = screenSessions
			tt := ui.NewTester(func() { a.view() }, tc.width, 800)
			tt.Frame()
			if got := tt.HasText(a.t("No conversation open")); got != tc.wide {
				t.Fatalf("at %d DIP the second pane is shown=%v, want %v: %v", tc.width, got, tc.wide, tt.Texts())
			}
			row := rowBox(t, tt, "Fix the build")
			if tc.wide {
				if row.W > k.ListWidth {
					t.Fatalf("the list takes %g DIP of the %d wide window, over its %g column", row.W, tc.width, k.ListWidth)
				}
			} else if row.W < float32(tc.width)-1 {
				// The one-pane list still fills the window: the breakpoint
				// did not leave a column of it behind.
				t.Fatalf("the one-pane list takes %g DIP of %d, it no longer fills the window", row.W, tc.width)
			}
		})
	}
}

// The open conversation is marked in the list: the wide layout never takes the
// list away, so its rows are the only thing that says which conversation the
// right-hand pane belongs to. The mark is a face a person sees and a state
// assistive technology reads.
func TestTheOpenConversationIsMarkedInTheList(t *testing.T) {
	a := twoConversations()
	a.screen = screenTranscript
	a.openSession = "s1"
	// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	k := phoneTokens()
	tt := ui.NewTester(func() { a.view() }, int(k.WideAt)+200, 1280)
	tt.SetScale(3)
	tt.Frame()

	open := rowBox(t, tt, "Fix the build")
	other := rowBox(t, tt, "New conversation")
	// The row's own left padding, clear of the title and the hairline.
	selected := at(tt, int(k.WideAt)+200, open.X+6, open.Y+open.H/2)
	plain := at(tt, int(k.WideAt)+200, other.X+6, other.Y+other.H/2)
	if selected == plain {
		t.Fatalf("the open conversation's row is drawn as any other: %v", selected)
	}
	if selected != k.Surface {
		t.Fatalf("the open row is %v, want the control surface %v", selected, k.Surface)
	}
	if info := rowInfo(t, tt, "Fix the build"); !info.Checked {
		t.Fatalf("assistive technology does not read the open conversation as chosen: %+v", info)
	}
	if info := rowInfo(t, tt, "New conversation"); info.Checked {
		t.Fatalf("a closed conversation reads as chosen: %+v", info)
	}
}

// A narrow window keeps the two screens it had: the list alone, then the
// conversation with the way back. Turning a tablet or a landscape phone into
// one column must not leave the second pane or a stale conversation behind.
func TestANarrowWindowKeepsOnePaneAtATime(t *testing.T) {
	a := twoConversations()
	a.screen = screenSessions
	tt := ui.NewTester(func() { a.view() }, 360, 800)
	tt.Frame()
	if tt.HasText(a.t("No conversation open")) {
		t.Fatalf("a portrait phone shows the wide empty pane: %v", tt.Texts())
	}
	if err := tt.Click(a.t("Fix the build")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("I fixed the build.") {
		t.Fatalf("the transcript is missing its message: %v", tt.Texts())
	}
	if !tt.HasText(a.t("Back")) {
		t.Fatalf("the one-pane transcript lost its way back: %v", tt.Texts())
	}
	if tt.HasText("New conversation") {
		t.Fatalf("the one-pane transcript still shows the list: %v", tt.Texts())
	}
}
