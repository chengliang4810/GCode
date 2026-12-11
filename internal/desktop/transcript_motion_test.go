package desktop

import (
	"fmt"
	"math"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestLongActivityGroupDoesNotReplayHistoryOnOpen(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			a := testApp(t, "default")
			a.palette = design.Palette("gcode", dark)
			a.state.Settings.Appearance.MotionPreference = "full"
			a.state.Settings.General.AutoExpandToolGroups = false
			const groupID = "long-group"
			blocks := make([]contracts.Block, 240)
			for i := range blocks {
				blocks[i] = contracts.Block{ID: fmt.Sprint(i), Kind: "reasoning", Text: fmt.Sprintf("Activity history %d", i)}
			}
			count, mounted := 230, true
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(a.palette.UI())
				a.configureMotion()
				if mounted {
					a.activityGroup(transcriptRow{ID: groupID, Activity: blocks[:count]},
						contracts.Message{ID: "message", Streaming: true, Blocks: blocks[:count]}, "")
				}
			}, 420, 560)
			if tt.HasText("Activity history 0") {
				t.Fatal("a folded group built its detail")
			}
			count = 235
			tt.Frame()
			a.expanded["activity-open:"+groupID] = true
			tt.Frame()
			for _, block := range blocks[:count] {
				if start, seen := a.activityReveals[groupID+":"+block.ID]; !seen || !start.IsZero() {
					t.Fatalf("existing row %s was scheduled to animate: %v", block.ID, start)
				}
			}
			tt.Advance(activityFoldDuration)
			count = len(blocks)
			tt.Frame()
			first := a.activityReveals[groupID+":235"]
			last := a.activityReveals[groupID+":239"]
			if first.IsZero() || last.Sub(first) != activityStaggerSteps*activityRowStagger {
				t.Fatalf("live batch did not use a bounded stagger: first=%v last=%v", first, last)
			}
			mounted = false
			tt.Frame()
			mounted = true
			tt.Frame()
			if start := a.activityReveals[groupID+":239"]; !start.IsZero() {
				t.Fatalf("reopening the pane replayed an existing row: %v", start)
			}
		})
	}
}

func TestActivityManualFoldsKeepTailStableAndRestoreStreamFollowing(t *testing.T) {
	for _, test := range []struct {
		name    string
		width   int
		dark    bool
		reduced bool
	}{
		{name: "light", width: 760},
		{name: "narrow-dark", width: 420, dark: true},
		{name: "reduced", width: 760, reduced: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := testApp(t, "default")
			a.palette = design.Palette("gcode", test.dark)
			a.state.Settings.Appearance.MotionPreference = "off"
			a.state.Settings.Appearance.ReduceMotion = test.reduced
			message := activityFixture()
			reply := message.Blocks[len(message.Blocks)-1].Text
			// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
			list := ui.ListState{FollowEnd: true, Key: func(i int) any { return i }}
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(a.palette.UI())
				a.configureMotion()
				a.prepareTranscriptMarkdown()
				root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill))
				a.transcriptListScope(root, &list, "root", func() {
					// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
					ui.List(&list, 9, func(i int) {
						if i < 8 {
							ui.Textf("Earlier message %d", i).Style(s.Height(90))
						} else {
							a.transcriptMessageForTest(message)
						}
					}).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24))
				})
			}, test.width, 600)
			tt.Advance(time.Second)
			position, ok := tt.Find(reply)
			if !ok {
				t.Fatal("tail is missing")
			}
			summary := "Activity: " + contracts.SummarizeActivity(message.Blocks[:len(message.Blocks)-1]).Label()
			// A settled thought names its first line, so the row is found by what it says.
			for _, control := range []string{summary, "Thought process: I’ll read the layout contract, then run the regression check.", "Thought process: I’ll read the layout contract, then run the regression check.", summary} {
				if err := tt.Click(control); err != nil {
					t.Fatal(err)
				}
				tt.Move(float32(test.width-5), 595)
				for step := 0; step < 32; step++ {
					current, exists := tt.Find(reply)
					if !exists || math.Abs(float64(current.Y-position.Y)) > .1 {
						t.Fatalf("%s moved tail during step %d: y=%v want=%v visible=%t", control, step, current.Y, position.Y, exists)
					}
					tt.Advance(10 * time.Millisecond)
				}
				if test.reduced {
					if list.FollowAnimation != nil {
						t.Fatal("reduced motion enabled a follow animation")
					}
				} else if list.FollowAnimation != &ui.Smooth {
					t.Fatal("manual fold disabled subsequent normal stream following")
				}
			}
		})
	}
}

func TestActivityFoldMotionBelongsToOwningPaneAndHandlesReverseClicks(t *testing.T) {
	a := testApp(t, "default")
	a.state.Settings.Appearance.MotionPreference = "off"
	a.state.Settings.Appearance.ReduceMotion = false
	// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
	mainList, sideList := ui.ListState{}, ui.ListState{}
	mainOpen, sideOpen := false, false
	tt := ui.NewTester(func() {
		a.configureMotion()
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			for _, pane := range []struct {
				id   string
				list *ui.ListState
				open *bool
			}{{"main", &mainList, &mainOpen}, {"side", &sideList, &sideOpen}} {
				root := ui.Column().Key(pane.id).Style(s.Grow(1))
				a.transcriptListScope(root, pane.list, pane.id, func() {
					// TODO(mygo 1.0): ui.CollapsibleBaseWithAnimation is not in 1.0: see docs/ui/migration.md
					parts := ui.CollapsibleBaseWithAnimation(pane.open, activityFoldAnimation)
					parts.Trigger.FillWidth().Height(activityHeaderHeight).Label(pane.id).OnClick(a.manualActivityFold(pane.id, pane.open, ""))
					parts.Trigger.Children(func() { ui.Text(pane.id) })
					parts.Panel(func() { ui.Text(pane.id + " body").Style(s.Height(160)) })
				})
			}
		})
	}, 760, 500)
	if err := tt.Click("main"); err != nil {
		t.Fatal(err)
	}
	if mainList.FollowAnimation != nil || sideList.FollowAnimation != &ui.Smooth {
		t.Fatalf("main fold suppression crossed into the side pane: main=%p side=%p smooth=%p opens=%t/%t", mainList.FollowAnimation, sideList.FollowAnimation, &ui.Smooth, mainOpen, sideOpen)
	}
	tt.Advance(45 * time.Millisecond)
	if err := tt.Click("main"); err != nil {
		t.Fatal(err)
	}
	if mainOpen {
		t.Fatal("reverse click did not close the panel")
	}
	if mainList.FollowAnimation != nil {
		t.Fatal("reverse click prematurely restored follow glide")
	}
	tt.Move(750, 490)
	tt.Advance(activityFoldDuration + 40*time.Millisecond)
	if tt.HasText("main body") || mainList.FollowAnimation != &ui.Smooth || sideOpen {
		t.Fatal("reverse fold did not finish or modified the other pane")
	}
	tt.Advance(time.Second)
	if tt.FramePending() {
		t.Fatal("settled manual fold kept requesting frames")
	}
}

func TestActivityConnectorParts(t *testing.T) {
	incoming, branch := activityConnectorParts(0, false)
	if incoming != 0 || branch != 0 {
		t.Fatalf("first arrival at rest draws %v/%v", incoming, branch)
	}
	incoming, _ = activityConnectorParts(0.62, false)
	if incoming != 1 {
		t.Fatalf("first arrival trunk %v, want complete at 0.62", incoming)
	}
	incoming, branch = activityConnectorParts(0.45, true)
	if incoming != 0 {
		t.Fatalf("later arrival trunk %v, want waiting at 0.45", incoming)
	}
	incoming, branch = activityConnectorParts(1, true)
	if incoming != 1 || branch != 1 {
		t.Fatalf("later arrival at rest draws %v/%v", incoming, branch)
	}
	if got := activityContinuation(0.45); got != 1 {
		t.Fatalf("continuation %v, want complete at the next row's 0.45", got)
	}
	if got := activityContinuation(0); got != 0 {
		t.Fatalf("continuation %v, want none while the next row waits", got)
	}
}

func TestActivityBranchPointsTruncateByDistance(t *testing.T) {
	full := activityBranchPoints(1)
	if len(full) != 26 {
		t.Fatalf("full branch has %d points, want the 24-step bend plus its tip", len(full))
	}
	previous := activityBranchPoints(0.2)
	half := activityBranchPoints(0.5)
	last := func(points [][2]float32) float32 {
		length := float32(0)
		for i := 1; i < len(points); i++ {
			dx, dy := points[i][0]-points[i-1][0], points[i][1]-points[i-1][1]
			length += float32(math.Hypot(float64(dx), float64(dy)))
		}
		return length
	}
	total := last(full)
	if last(previous) >= last(half) || last(half) >= total {
		t.Fatalf("drawn lengths %v/%v/%v, want increasing with progress", last(previous), last(half), total)
	}
}
