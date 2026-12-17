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
			count, mounted := ui.NewSignal(230), ui.NewSignal(true)
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(a.palette.UI())
				a.configureMotion()
				ui.Show(mounted.Get, func() {
					ui.DynamicOn(count.Get, func(n int) {
						batch := blocks[:n]
						a.activityGroup(transcriptRow{ID: groupID, Activity: batch, Summary: contracts.SummarizeActivity(batch)},
							contracts.Message{ID: "message", Streaming: true, Blocks: batch}, "", nil)
					})
				})
			}, 420, 560)
			if tt.HasText("Activity history 0") {
				t.Fatal("a folded group built its detail")
			}
			count.Set(235)
			tt.Frame()
			if err := tt.Click("Activity: " + contracts.SummarizeActivity(blocks[:count.Peek()]).Label()); err != nil {
				t.Fatal(err)
			}
			for _, block := range blocks[:count.Peek()] {
				if start, seen := a.activityReveals[groupID+":"+block.ID]; !seen || !start.IsZero() {
					t.Fatalf("existing row %s was scheduled to animate: %v", block.ID, start)
				}
			}
			tt.Advance(activityFoldDuration)
			count.Set(len(blocks))
			tt.Frame()
			first := a.activityReveals[groupID+":235"]
			last := a.activityReveals[groupID+":239"]
			if first.IsZero() || last.Sub(first) != activityStaggerSteps*activityRowStagger {
				t.Fatalf("live batch did not use a bounded stagger: first=%v last=%v", first, last)
			}
			tt.Advance(max(activityRowRevealDuration, activityConnectorDuration) + activityRowStagger*activityStaggerSteps)
			mounted.Set(false)
			tt.Frame()
			mounted.Set(true)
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
			appendText := ui.NewSignal(false)
			scroll := newTranscriptScroll()
			rows := make([]conversationRow, 9)
			for i := range rows {
				rows[i].Key = fmt.Sprint(i)
			}
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(a.palette.UI())
				a.configureMotion()
				a.prepareTranscriptMarkdown()
				root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill))
				root.Children(func() {
					a.transcriptList(scroll, func() []conversationRow { return rows }, func(i int) {
						if i < 8 {
							ui.Textf("Earlier message %d", i).Style(s.Height(90))
						} else {
							a.transcriptMessageForTest(message)
							ui.Show(appendText.Get, func() { ui.Text("New text").Style(s.Height(80)) })
						}
					}).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24))
				})
			}, float32(test.width), 600)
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
				tt.MoveTo(ui.Point{X: float32(test.width - 5), Y: 595})
				for step := 0; step < 32; step++ {
					current, exists := tt.Find(reply)
					if !exists || math.Abs(float64(current.Y-position.Y)) > .1 {
						t.Fatalf("%s moved tail during step %d: y=%v want=%v visible=%t", control, step, current.Y, position.Y, exists)
					}
					tt.Advance(10 * time.Millisecond)
				}
			}

			// Once the fold settles, new content should glide in again,
			// except when the reader has disabled motion.
			appendText.Set(true)
			tt.Frame()
			tt.Advance(32 * time.Millisecond)
			during, found := tt.Find(reply)
			tt.Advance(2 * time.Second)
			after, visible := tt.Find(reply)
			if !found || !visible || after.Y >= position.Y || !scroll.viewport().atEnd {
				t.Fatalf("new text was not followed: before=%v during=%v after=%v", position.Y, during.Y, after.Y)
			}
			if test.reduced && during.Y != after.Y || !test.reduced && !(after.Y < during.Y && during.Y < position.Y) {
				t.Fatalf("wrong follow motion after fold: before=%v during=%v after=%v reduced=%t", position.Y, during.Y, after.Y, test.reduced)
			}
		})
	}
}

func TestActivityFoldMotionBelongsToOwningPaneAndHandlesReverseClicks(t *testing.T) {
	a := testApp(t, "default")
	a.state.Settings.Appearance.MotionPreference = "off"
	a.state.Settings.Appearance.ReduceMotion = false
	mainList, sideList := newTranscriptScroll(), newTranscriptScroll()
	mainOpen, sideOpen := false, false
	tt := ui.NewTester(func() {
		a.configureMotion()
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			for _, pane := range []struct {
				id     string
				scroll *transcriptScroll
				open   *bool
			}{{"main", mainList, &mainOpen}, {"side", sideList, &sideOpen}} {
				a.transcriptList(pane.scroll, func() []conversationRow { return []conversationRow{{Key: pane.id}} }, func(int) {
					expanded := ui.NewSignal(false)
					fold := a.manualActivityFold(pane.id, func() bool { return *pane.open }, "")
					ui.Button(pane.id).OnClick(func() {
						*pane.open = !*pane.open
						fold()
						expanded.Set(*pane.open)
					})
					ui.Show(expanded.Get, func() { ui.Text(pane.id + " body").Style(s.Height(160)) })
				}).Style(s.Width(s.Percent(50)), s.Height(s.Fill))
			}
		})
	}, 760, 500)
	if err := tt.Click("main"); err != nil {
		t.Fatal(err)
	}
	if !mainOpen || sideOpen || !tt.HasText("main body") {
		t.Fatal("main fold changed the wrong pane")
	}
	tt.Advance(45 * time.Millisecond)
	if err := tt.Click("main"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(activityFoldDuration + 40*time.Millisecond)
	if mainOpen || sideOpen || tt.HasText("main body") {
		t.Fatal("reverse fold did not finish or modified the other pane")
	}
}
