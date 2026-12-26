package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/transcript"

	"github.com/egoist/mygo/ui"
)

// The screens are built by a headless tester, not by a window: these tests prove
// the projection reaches the interface, not that it looks right on a phone.

func build(t *testing.T, a *app) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(func() { a.view() }, 420, 860)
	tt.Frame()
	return tt
}

func TestProjectSearchAcceptsTextFromTheCenteredHint(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.link.phase = phaseLive
	a.link.mirror.state = contracts.Snapshot{Projects: []contracts.Project{
		{ID: "roslyn", Name: "Roslyn"}, {ID: "books", Name: "Books"},
	}}
	tt := build(t, a)
	field, ok := tt.AccessByRole(ui.RoleTextField, a.t("Search"))
	if !ok {
		t.Fatal("search field missing")
	}
	tt.ClickAt(ui.Point{X: field.Bounds.X + field.Bounds.W/2, Y: field.Bounds.Y + field.Bounds.H/2})
	tt.Type("Roslyn")
	tt.Frame()
	if a.projectQuery.Peek() != "Roslyn" || !tt.HasText("Roslyn") || tt.HasText("Books") {
		t.Fatalf("query %q did not filter project list: %v", a.projectQuery.Peek(), tt.Texts())
	}
}

func TestProjectSessionsCanClearSearchWithNoMatches(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.projectQuery.Set("missing")
	a.projectID = "books"
	a.link.mirror.state = contracts.Snapshot{
		Projects: []contracts.Project{{ID: "books", Name: "Books"}},
		Sessions: []contracts.Session{{ID: "one", ProjectID: "books", Title: "Read a book"}},
	}
	tt := ui.NewTester(func() { a.sessionList(a.phoneTokens(), false) }, 420, 860)
	if !tt.HasText("No matching conversations") || tt.HasText("No conversations yet") {
		t.Fatalf("incorrect filtered state: %v", tt.Texts())
	}
	if err := tt.Click("Clear search"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Read a book") || a.projectQuery.Peek() != "" {
		t.Fatalf("clearing search did not restore conversations: %v", tt.Texts())
	}

	a.link.mirror.state.Sessions = nil
	a.hostProjectionChanged()
	a.projectQuery.Set("missing")
	tt.Frame()
	if !tt.HasText("No conversations yet") || tt.HasText("No matching conversations") || tt.HasText("Clear search") {
		t.Fatalf("empty project showed filter recovery: %v", tt.Texts())
	}
}

func TestSettingsScreenOffersPairingAndVersion(t *testing.T) {
	a := newApp()
	a.screen = screenSettings
	tt := build(t, a)
	for _, want := range []string{
		a.t("Connect to another device"),
		a.t("Paired devices"),
		a.t("About this app"),
	} {
		if !tt.HasText(want) {
			t.Fatalf("the settings screen does not show %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click(a.t("About this app")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(a.t("Check for updates…")) || tt.HasText("Open the frame gate") || tt.HasText("打开帧率检测") {
		t.Fatalf("unexpected About panel: %v", tt.Texts())
	}
}

func TestSessionsScreenShowsTheHostProjection(t *testing.T) {
	a := newApp()
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{
			{ID: "s1", Title: "Fix the build", ModelID: "m", UpdatedAt: time.Now()},
			{ID: "s2", Title: "Old thread", Archived: true, UpdatedAt: time.Now()},
		},
		Messages: map[string][]contracts.Message{
			"s1": {{
				ID: "m1", SessionID: "s1", Role: "assistant",
				Blocks: []contracts.Block{{ID: "b1", Kind: "text", Text: "I fixed the build."}},
			}},
		},
	}
	a.screen = screenSessions
	tt := build(t, a)
	if !tt.HasText("I fixed the build.") {
		t.Fatalf("the conversation is missing: %v", tt.Texts())
	}
	if tt.HasText("Old thread") {
		t.Fatal("an archived conversation must not be listed")
	}
	project := rowBox(t, tt, a.t("Conversations")+" (1)")
	tt.ClickAt(ui.Point{X: project.X + project.W/2, Y: project.Y + project.H/2})
	tt.Frame()
	if err := tt.Click("Fix the build"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.screen != screenTranscript || a.openSession != "s1" {
		t.Fatalf("screen = %d session = %q", a.screen, a.openSession)
	}
	if !tt.HasText("I fixed the build.") {
		t.Fatalf("the transcript is missing its reply: %v", tt.Texts())
	}
}

func TestSessionsScreenDoesNotRepeatUnboundHostInTopBar(t *testing.T) {
	a := newApp()
	a.link.host = "wss://gcode.yixi.top:27656#wpocworx"
	a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{{ID: "s1", Title: "Fix the build", UpdatedAt: time.Now()}}}
	a.screen = screenSessions
	tt := build(t, a)
	if _, ok := tt.AccessByRole(ui.RoleButton, "wpocworx"); ok {
		t.Fatalf("the list repeats its unbound host in a selector: %v", tt.Texts())
	}
}

func TestEmptyConversationStillReachesTheComposer(t *testing.T) {
	a := newApp()
	a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{{ID: "s1", Title: "New thread", UpdatedAt: time.Now()}}}
	a.screen = screenTranscript
	a.openSession = "s1"
	tt := build(t, a)
	if !tt.HasText(a.t("This conversation has no messages yet.")) {
		t.Fatalf("the empty state is missing: %v", tt.Texts())
	}
}

// The three shapes the acceptance run has to cover are portrait, landscape and
// a tablet. A headless tester cannot say whether they look right, but it can say
// the screens still build and still carry the controls a thumb needs at each
// size — which is what a phone that cannot change shape under adb (an OPPO
// build denies shell the write-secure-settings permission `wm size` needs) can
// still be checked for off the device.
func TestScreensBuildAtPortraitLandscapeAndTabletSizes(t *testing.T) {
	sizes := []struct {
		name string
		w, h int
	}{
		// The tester measures in DIPs, like the window does: an OPPO PDKM00 is
		// 1080x2400 at 480 dpi, which is 360x800 DIPs, and a 1600x2560 tablet is
		// 800x1280.
		{"portrait 360x800", 360, 800},
		{"landscape 800x360", 800, 360},
		{"tablet 800x1280", 800, 1280},
	}
	for _, size := range sizes {
		for _, mode := range []string{"light", "dark"} {
			t.Run(size.name+"/"+mode, func(t *testing.T) {
				a := newApp()
				a.link.mirror.state = contracts.Snapshot{
					Sessions: []contracts.Session{
						{ID: "s1", Title: "Fix the build", ModelID: "m", UpdatedAt: time.Now()},
					},
					Messages: map[string][]contracts.Message{
						"s1": {{
							ID: "m1", SessionID: "s1", Role: "assistant",
							Blocks: []contracts.Block{{ID: "b1", Kind: "text", Text: "I fixed the build."}},
						}},
					},
				}
				tt := ui.NewTester(a.view, float32(size.w), float32(size.h))
				defer tt.Close()
				tt.SetScale(3)
				tt.SetDark(mode == "dark")

				a.screen = screenSessions
				tt.Frame()
				if !tt.HasText("I fixed the build.") {
					t.Fatalf("the conversation list lost its row at %s: %v", size.name, tt.Texts())
				}

				a.screen = screenTranscript
				a.openSession = "s1"
				a.syncRoute()
				tt.Frame()
				for _, want := range []string{"I fixed the build.", a.t("Message the host")} {
					if !tt.HasText(want) {
						t.Fatalf("the transcript lost %q at %s: %v", want, size.name, tt.Texts())
					}
				}
				copyMessageEntry(t, tt, a, "GCode")

				input, ok := tt.Find(a.t("Message the host"))
				if !ok {
					t.Fatalf("the transcript lost its field at %s", size.name)
				}
				tt.ClickAt(ui.Point{X: paneCentre(phoneTokens(ui.LightTheme()), size.w), Y: input.Y + input.H/2})
				tt.Frame()
				if active, _ := tt.TextInputActive(); !active {
					t.Fatalf("a tap in the middle of the composer row missed the field at %s", size.name)
				}
				tt.Type("hi")
				tt.Frame()
				if draft := a.conversationNavigation(a.openSession).draftSignal().Peek(); draft != "hi" {
					t.Fatalf("the field at %s did not take the text: %q", size.name, draft)
				}
			})
		}
	}
}

func TestTranscriptActivityKeepsEachToolOutputShutUntilItsRowOpens(t *testing.T) {
	a := newApp()
	started := time.Now()
	finished := started.Add(17 * time.Second)
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "s1", Title: "Build", UpdatedAt: time.Now()}},
		Messages: map[string][]contracts.Message{"s1": {{
			ID: "m1", SessionID: "s1", Role: "assistant",
			Blocks: []contracts.Block{
				{ID: "c", Kind: "tool", Tool: &contracts.ToolCall{
					ID: "t1", Kind: contracts.ToolExec, Command: "go build ./...",
					Output: "internal/mobile: undefined: foo", Status: "completed",
					ExitCode: ptr(1), StartedAt: started, FinishedAt: &finished,
				}},
				{ID: "f", Kind: "tool", Tool: &contracts.ToolCall{
					ID: "t2", Kind: contracts.ToolReadFile, Path: "mobile/main.go",
					Output: "package main", Status: "completed", ReadLines: 37,
					StartedAt: started, FinishedAt: &finished,
				}},
				{ID: "e", Kind: "tool", Tool: &contracts.ToolCall{
					ID: "t3", Kind: contracts.ToolEditFile, Path: "mobile/view.go", Status: "completed",
					Diff: &contracts.Change{Path: "mobile/view.go", Additions: 12, Deletions: 3},
				}},
				textBlock("r", "The build fails."),
			},
		}}},
	}
	a.screen = screenTranscript
	a.openSession = "s1"
	tt := build(t, a)
	blocks := a.link.mirror.state.Messages["s1"][0].Blocks
	if tt.HasText("go build ./...") || tt.HasText("main.go") {
		t.Fatalf("the activity group exposed the individual tools before it opened: %v", tt.Texts())
	}
	openActivity(t, tt, a, blocks[:3])

	file, fileOK := tt.Find("view.go")
	counts, countsOK := tt.Find("+12 -3")
	if !fileOK || !countsOK || file.Y != counts.Y || counts.X < file.X+file.W || counts.X-file.X-file.W > 12 {
		t.Fatalf("diff counts must sit next to the filename: file=%+v, counts=%+v", file, counts)
	}

	if !tt.HasText(a.t("Run")) || !tt.HasText("go build ./...") {
		t.Fatalf("the step has no row of its own: %v", tt.Texts())
	}
	// 退出码在第二行，不和命令抢同一行。
	if !tt.HasText(a.t("Exit code: %d", 1)) {
		t.Fatalf("the row does not say how the command ended: %v", tt.Texts())
	}
	if !tt.HasText("main.go") {
		t.Fatalf("the read tool is missing: %v", tt.Texts())
	}
	for _, hidden := range []string{i18n.Duration(a.language, 17000), a.t("%d lines", 37)} {
		if tt.HasText(hidden) {
			t.Fatalf("the tool row renders an extra reading %q: %v", hidden, tt.Texts())
		}
	}
	if tt.HasText("internal/mobile: undefined: foo") {
		t.Fatalf("the output is on the screen before the row was opened: %v", tt.Texts())
	}
	clickTranscriptDisclosure(t, tt, a.t("Run")+", "+a.t("Failed")+": go build ./..., "+a.t("Exit code: %d", 1))
	if !tt.HasText("internal/mobile: undefined: foo") {
		t.Fatalf("tapping the row did not unfold its output: %v", tt.Texts())
	}
	clickTranscriptDisclosure(t, tt, a.t("Read")+": mobile/main.go")
	if !tt.HasText("package main") {
		t.Fatalf("the read row lost its output: %v", tt.Texts())
	}
}

func TestTranscriptThinkingModes(t *testing.T) {
	for _, mode := range []string{"", "hidden", "collapsed", "auto"} {
		t.Run(mode, func(t *testing.T) {
			a := newApp()
			a.link.mirror.state = contracts.Snapshot{
				Settings: contracts.Settings{Appearance: contracts.AppearanceSettings{ThinkingDisplay: mode}},
				Sessions: []contracts.Session{{ID: "s1", Title: "Think", UpdatedAt: time.Now()}},
				Messages: map[string][]contracts.Message{"s1": {{
					ID: "m1", SessionID: "s1", Role: "assistant",
					Blocks: []contracts.Block{
						{ID: "r", Kind: "reasoning", Text: "The import is missing.\nSo the build fails."},
						textBlock("t", "I added the import."),
					},
				}}},
			}
			a.screen = screenTranscript
			a.openSession = "s1"
			tt := build(t, a)
			openActivity(t, tt, a, a.link.mirror.state.Messages["s1"][0].Blocks[:1])
			label := a.t("Thought process")
			if !tt.HasText(label) {
				t.Fatalf("missing thinking status: %v", tt.Texts())
			}
			visible := func() bool { return strings.Contains(strings.Join(tt.Texts(), "\n"), "The import is missing.") }
			if visible() {
				t.Fatal("reasoning preview revealed content")
			}
			clickTranscriptDisclosure(t, tt, label)
			if visible() != (mode == "collapsed" || mode == "auto") {
				t.Fatalf("mode %q: %v", mode, tt.Texts())
			}
		})
	}
}

func openActivity(t *testing.T, tt *ui.Tester, a *app, blocks []contracts.Block) {
	t.Helper()
	label := a.t("Activity: ") + transcript.SummaryLabel(a.language, contracts.SummarizeActivity(blocks))
	clickTranscriptDisclosure(t, tt, label)
}

func clickTranscriptDisclosure(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	node, ok := tt.AccessByRole(ui.RoleDisclosure, label)
	if !ok {
		t.Fatalf("missing transcript disclosure %q: %v", label, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: node.Bounds.X + node.Bounds.W/2, Y: node.Bounds.Y + node.Bounds.H/2})
	tt.Frame()
	tt.Advance(250 * time.Millisecond)
}

func TestTranscriptActivityChangesFromRunningToSettledInBothModes(t *testing.T) {
	for _, mode := range []struct {
		name    string
		compact bool
	}{{"normal", false}, {"compact", true}} {
		t.Run(mode.name, func(t *testing.T) {
			a := newApp()
			a.language = i18n.English
			a.compactMode = mode.compact
			a.screen, a.openSession = screenTranscript, "s1"
			const command = "go test ./..."
			tool := &contracts.ToolCall{ID: "call", Kind: contracts.ToolExec, Command: command, Status: "running"}
			blocks := []contracts.Block{
				{ID: "tool", Kind: "tool", Tool: tool},
				textBlock("reply", "Final result."),
			}
			a.link.mirror.state = contracts.Snapshot{
				Sessions: []contracts.Session{{ID: "s1", Title: "Build"}},
				Runs:     []contracts.Run{{ID: "turn", SessionID: "s1", Status: contracts.RunStatusRunning}},
				Messages: map[string][]contracts.Message{"s1": {{
					ID: "reply", SessionID: "s1", TurnID: "turn", Role: "assistant", Streaming: true, Blocks: blocks,
				}}},
			}
			tt := build(t, a)
			liveLabel := a.t("Activity status") + ": " + command + "…"
			running, ok := tt.AccessByRole(ui.RoleDisclosure, liveLabel)
			if !ok || running.Expanded {
				t.Fatalf("running activity should show one collapsed status, got %+v: %v", running, tt.Texts())
			}
			if visible := tt.HasText("Final result."); visible == mode.compact {
				t.Fatalf("running reply visibility = %v: %v", visible, tt.Texts())
			}
			tt.ClickAt(ui.Point{X: running.Bounds.X + running.Bounds.W/2, Y: running.Bounds.Y + running.Bounds.H/2})
			tt.Frame()
			if opened, ok := tt.AccessByRole(ui.RoleDisclosure, liveLabel); !ok || !opened.Expanded {
				t.Fatalf("running activity did not open: %+v", opened)
			}

			if slices.Contains(tt.Texts(), a.t("Running")) {
				t.Fatalf("tool showed a separate running label: %v", tt.Texts())
			}
			toolLabel := a.t("Run") + ": " + command
			if _, ok := tt.AccessByRole(ui.RoleDisclosure, joinReading(toolLabel, a.t("Running"))); !ok {
				t.Fatalf("tool did not expose its running status to accessibility: %v", tt.Texts())
			}

			tool.Status, tool.Output = "completed", "Tool output."
			turn := &a.link.mirror.state.Messages["s1"][0]
			turn.Streaming, turn.DurationMS = false, 65000
			a.link.mirror.state.Runs[0].Status = contracts.RunStatusCompleted
			a.hostProjectionChanged()
			tt.Frame()
			if _, ok := tt.AccessByRole(ui.RoleDisclosure, liveLabel); ok {
				t.Fatalf("settled activity kept the running status: %v", tt.Texts())
			}
			if !tt.HasText("Final result.") {
				t.Fatalf("settling hid the final reply: %v", tt.Texts())
			}
			if mode.compact && !tt.HasText(a.t("Worked for ")+i18n.Duration(a.language, 65000)) {
				t.Fatalf("the settled compact group has no turn duration: %v", tt.Texts())
			}
			label := a.t("Activity: ") + transcript.SummaryLabel(a.language, contracts.SummarizeActivity(blocks[:1]))
			activity, ok := tt.AccessByRole(ui.RoleDisclosure, label)
			if !ok || activity.Expanded {
				t.Fatalf("settled activity should have a collapsed summary, got %+v: %v", activity, tt.Texts())
			}
			openActivity(t, tt, a, blocks[:1])
			if !tt.HasText(command) || tt.HasText("Tool output.") {
				t.Fatalf("the settled group did not reveal a collapsed tool: %v", tt.Texts())
			}
		})
	}
}

func TestTranscriptKeepsWorkingCaptionBetweenMessagesAndDuringCompaction(t *testing.T) {
	a := newApp()
	a.language, a.screen, a.openSession = i18n.English, screenTranscript, "s1"
	const command = "go test ./..."
	tool := &contracts.ToolCall{
		ID: "call", Kind: contracts.ToolExec, Command: command, Status: "completed", Output: "ok",
	}
	state := &a.link.mirror.state
	state.Sessions = []contracts.Session{{ID: "s1", Title: "Build", Status: contracts.Working}}
	state.Runs = []contracts.Run{{ID: "turn", SessionID: "s1", Status: contracts.RunStatusRunning}}
	state.Messages = map[string][]contracts.Message{"s1": {{
		ID: "reply", SessionID: "s1", TurnID: "turn", Role: "assistant",
		Blocks: []contracts.Block{{ID: "tool", Kind: "tool", Tool: tool}},
	}}}
	start := time.Unix(1_800_000_000, 0)
	state.Runs[0].StartedAt = start
	tt := ui.NewTesterWith(a.view, 420, 860, ui.TesterOptions{Now: start})

	liveLabel := a.t("Activity status") + ": " + command + "…"
	if node, found := tt.AccessByRole(ui.RoleDisclosure, liveLabel); !found || node.Expanded {
		t.Fatalf("tool finished but its turn is still active: %+v, %v", node, tt.Texts())
	}
	if _, found := tt.Find(i18n.Duration(a.language, 0)); !found {
		t.Fatalf("a newly started turn has no timer: %v", tt.Texts())
	}
	tt.Advance(2 * time.Second)
	if _, found := tt.Find(i18n.Duration(a.language, 2000)); !found {
		t.Fatalf("the timer did not advance with the display clock: %v", tt.Texts())
	}

	state.Runs[0].Compacting = true
	a.hostProjectionChanged()
	tt.Frame()
	label := a.t("Activity status") + ": " + a.t("Compressing context")
	if _, found := tt.AccessByRole(ui.RoleDisclosure, label); !found {
		t.Fatalf("compaction did not replace the tool status: %v", tt.Texts())
	}
	if _, found := tt.Find(i18n.Duration(a.language, 2000)); !found {
		t.Fatalf("compaction lost the turn timer: %v", tt.Texts())
	}
}

func TestTranscriptEndsWithWhatTheTurnCost(t *testing.T) {
	a := newApp()
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "s1", Title: "Cost", UpdatedAt: time.Now()}},
		Messages: map[string][]contracts.Message{"s1": {{
			ID: "m1", SessionID: "s1", Role: "assistant", TurnID: "t1", DurationMS: 65000,
			Blocks: []contracts.Block{textBlock("t", "Done.")},
			Usage:  contracts.Usage{InputTokens: 1200, OutputTokens: 300},
		}}},
		Metrics: map[string]contracts.ConversationMetrics{
			"s1": {Turns: map[string]contracts.ExecutionMetrics{
				"t1": {Totals: contracts.ModelRequestTotals{Input: 1200, Output: 400}},
			}},
		},
	}
	a.screen = screenTranscript
	a.openSession = "s1"
	tt := build(t, a)
	copyButton, ok := tt.AccessByRole(ui.RoleButton, a.t("Copy message"))
	if !ok {
		t.Fatal("copy button is missing")
	}
	for _, want := range []string{
		a.t("Time taken") + " " + i18n.Duration(a.language, 65000),

		a.t("%s Token", "1.6K"),
	} {
		reading, found := tt.Find(want)
		if !found || reading.Y < copyButton.Bounds.Y || reading.Y+reading.H > copyButton.Bounds.Y+copyButton.Bounds.H {
			t.Fatalf("reading %q is not in the copy button row: %v", want, tt.Texts())
		}
	}
}

func TestTranscriptWithoutMetricsShowsNoReadings(t *testing.T) {
	a := newApp()
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "s1", Title: "Bare", UpdatedAt: time.Now()}},
		Messages: map[string][]contracts.Message{"s1": {{
			ID: "m1", SessionID: "s1", Role: "assistant",
			Blocks: []contracts.Block{textBlock("t", "Done.")},
		}}},
	}
	a.screen = screenTranscript
	a.openSession = "s1"
	tt := build(t, a)
	if tt.HasText(a.t("%s Token", "0")) {
		t.Fatalf("a turn nobody measured reports zero tokens: %v", tt.Texts())
	}
	if tt.HasText(a.t("Time taken") + " " + i18n.Duration(a.language, 0)) {
		t.Fatalf("a turn nobody timed reports zero duration: %v", tt.Texts())
	}
}

// 排队与后台任务钉在输入框上方，不属于历史。
func TestTranscriptPinsTheQueueAndBackgroundTasksAboveTheComposer(t *testing.T) {
	a := newApp()
	a.link.mirror.state = contracts.Snapshot{
		Sessions:        []contracts.Session{{ID: "s1", Title: "Busy", UpdatedAt: time.Now()}},
		Messages:        map[string][]contracts.Message{"s1": {{ID: "m1", SessionID: "s1", Role: "assistant", Blocks: []contracts.Block{textBlock("t", "Working.")}}}},
		Queue:           []contracts.QueuedMessage{{ID: "q1", SessionID: "s1", Text: "and then this"}},
		BackgroundTasks: []contracts.BackgroundTask{{ID: "b1", SessionID: "s1", Title: "tests", Status: "running"}},
	}
	a.screen = screenTranscript
	a.openSession = "s1"
	tt := build(t, a)
	queued := a.t("%d queued", 1)
	background := a.t("%d background tasks", 1)
	for _, want := range []string{queued, background} {
		if !tt.HasText(want) {
			t.Fatalf("the composer lost %q: %v", want, tt.Texts())
		}
	}
	bar, ok := tt.Find(queued)
	if !ok {
		t.Fatal("no queue bar")
	}
	composer, ok := tt.Find(a.t("Message the host"))
	if !ok {
		t.Fatal("no composer")
	}
	if bar.Y > composer.Y {
		t.Fatalf("the queue sits below the composer: %g > %g", bar.Y, composer.Y)
	}
}

func TestRunningConversationRefreshesWaitingAndQuestionControls(t *testing.T) {
	for _, event := range []string{"queue", "background", "question"} {
		t.Run(event, func(t *testing.T) {
			a := newApp()
			a.language = i18n.English
			a.screen, a.openSession = screenTranscript, "s1"
			state := &a.link.mirror.state
			state.Sessions = []contracts.Session{{ID: "s1", Title: "Busy", Status: contracts.Working}}
			state.Runs = []contracts.Run{{ID: "run", SessionID: "s1", Status: contracts.RunStatusRunning, StartedAt: time.Now()}}
			state.Messages = map[string][]contracts.Message{"s1": {{ID: "m1", SessionID: "s1", Role: "user", Blocks: []contracts.Block{textBlock("b1", "go")}}}}
			draft := a.conversationNavigation("s1").draftSignal()
			draft.Set("Unsent text")
			tt := build(t, a)
			defer tt.Close()
			var label string
			switch event {
			case "queue":
				label = "1 queued"
				state.Queue = []contracts.QueuedMessage{{ID: "a", SessionID: "s1", Text: "Next"}, {ID: "b", SessionID: "s1", Source: "hook"}, {ID: "c", SessionID: "s1", Delivery: contracts.DeliverySteer}}
			case "background":
				label = "1 background tasks"
				state.BackgroundTasks = []contracts.BackgroundTask{{ID: "task", SessionID: "s1", Status: "running"}}
			case "question":
				label = "Answer question"
				state.Sessions[0].Status = contracts.AwaitingInput
				state.Messages["s1"] = append(state.Messages["s1"], contracts.Message{ID: "m2", SessionID: "s1", Role: "assistant", Blocks: []contracts.Block{{ID: "b2", Question: &contracts.Question{ID: "q", Pages: []contracts.QuestionPage{{Question: "Next step?"}}}}}})
			}
			a.hostProjectionChanged()
			tt.Frame()
			if !tt.HasText(label) {
				t.Fatalf("missing %q in active chat: %v", label, tt.Texts())
			}
			if _, visible := tt.Find("Message the host"); visible == (event == "question") {
				t.Fatalf("composer visible=%v for %s", visible, event)
			}
			state.Queue = nil
			state.BackgroundTasks = nil
			state.Sessions[0].Status = contracts.Working
			a.hostProjectionChanged()
			tt.Frame()
			if _, visible := tt.Find("Message the host"); !visible || tt.HasText(label) || draft.Peek() != "Unsent text" {
				t.Fatalf("outdated controls or lost draft: %v", tt.Texts())
			}
		})
	}
}

func ptr[T any](value T) *T { return &value }
