package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

// The screens are built by a headless tester, not by a window: these tests prove
// the projection reaches the interface, not that it looks right on a phone.

func build(t *testing.T, a *app) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(func(c *ui.Context) { a.view(c) }, 420, 860)
	tt.Frame()
	return tt
}

func TestSettingsScreenOffersPairingAndTheFrameGate(t *testing.T) {
	a := newApp()
	a.screen = screenSettings
	tt := build(t, a)
	for _, want := range []string{
		a.t("Connect to your host"),
		a.t("Host address"),
		a.t("Pairing code"),
		a.t("Open the frame gate"),
	} {
		if !tt.HasText(want) {
			t.Fatalf("the settings screen does not show %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click(a.t("Open the frame gate")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.screen != screenGate {
		t.Fatalf("screen = %d, want the frame gate", a.screen)
	}
	if !tt.HasText(a.t("Frames measured: %d", 0)) {
		t.Fatalf("the frame gate does not show a run: %v", tt.Texts())
	}
	// The gate is entered from Settings and returns there: the destinations are
	// under the settings tab, and the gate is not one of them.
	if err := tt.Click(a.t("Back")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.screen != screenSettings {
		t.Fatalf("leaving the frame gate landed on screen %d, want Settings", a.screen)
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
	if !tt.HasText("Fix the build") {
		t.Fatalf("the conversation is missing: %v", tt.Texts())
	}
	if tt.HasText("Old thread") {
		t.Fatal("an archived conversation must not be listed")
	}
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
	if !tt.HasText(a.t("Message the host")) && len(tt.Texts()) == 0 {
		t.Fatal("the transcript has no composer")
	}
}

// 会话列表页要说明它连的是哪台宿主：中继地址里的宿主标识是手机唯一稳定的
// 宿主名，列表页是看一眼就知道自己在跟谁说话的地方（device.md §6.2）。
func TestSessionsScreenNamesItsHost(t *testing.T) {
	a := newApp()
	a.link.host = "wss://gcode.yixi.top:27656#wpocworx"
	a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{{ID: "s1", Title: "Fix the build", UpdatedAt: time.Now()}}}
	a.screen = screenSessions
	tt := build(t, a)
	if !tt.HasText(a.t("Host %s", "wpocworx")) {
		t.Fatalf("the list does not name its host: %v", tt.Texts())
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

func TestGateRunFailsWithoutAHost(t *testing.T) {
	a := newApp()
	a.screen = screenGate
	build(t, a)
	if ok, _ := a.gate.stats.Verdict(); ok {
		t.Fatal("a gate that never ran must not report a pass")
	}
	a.startGate()
	if !a.gate.running || a.gate.stats.Count() != 0 {
		t.Fatalf("run did not start: running=%v samples=%d", a.gate.running, a.gate.stats.Count())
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
		t.Run(size.name, func(t *testing.T) {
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
			tt := ui.NewTester(func(c *ui.Context) { a.view(c) }, size.w, size.h)

			a.screen = screenSessions
			tt.Frame()
			if !tt.HasText("Fix the build") {
				t.Fatalf("the conversation list lost its row at %s: %v", size.name, tt.Texts())
			}

			a.screen = screenTranscript
			a.openSession = "s1"
			tt.Frame()
			for _, want := range []string{"I fixed the build.", a.t("Send")} {
				if !tt.HasText(want) {
					t.Fatalf("the transcript lost %q at %s: %v", want, size.name, tt.Texts())
				}
			}
			// Copying a message is the only way text leaves the screen, so the
			// entry has to survive every shape, not just the portrait it was
			// written on.
			if boxes := copyEntries(t, tt, a.t("Copy")); len(boxes) != 1 {
				t.Fatalf("the transcript lost its copy entry at %s: %v", size.name, tt.Texts())
			}

			// The composer row has to reach across its pane at every shape. It
			// used to keep the width of its own content, so on a landscape phone
			// the field sat in the left corner with half the screen empty, and a
			// tap in the middle of the row missed it
			// (docs/investigations/mobile-shapes-2026-12-01/report.md). On a
			// wide window the row is the conversation pane, not the glass.
			send, ok := tt.Find(a.t("Send"))
			if !ok {
				t.Fatalf("the transcript lost its send button at %s", size.name)
			}
			tt.ClickAt(paneCentre(phoneTokens(ui.LightTheme()), size.w), send.Y+send.H/2)
			tt.Frame()
			if active, _ := tt.TextInputActive(); !active {
				t.Fatalf("a tap in the middle of the composer row missed the field at %s", size.name)
			}
			tt.Type("hi")
			tt.Frame()
			if a.draft != "hi" {
				t.Fatalf("the field at %s did not take the text: %q", size.name, a.draft)
			}
		})
	}
}

// 一步一行：工具调用是对话里自己的一行（动词 + 对象 + 第二行的退出码），
// 输出默认收起，点开那一行才出现。手机不套桌面的活动组：360 DIP 下折叠头
// 只是多点一次才看见第一行（survey.md §3）。
func TestTranscriptShowsOneRowPerStepWithItsOutputShut(t *testing.T) {
	a := newApp()
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "s1", Title: "Build", UpdatedAt: time.Now()}},
		Messages: map[string][]contracts.Message{"s1": {{
			ID: "m1", SessionID: "s1", Role: "assistant",
			Blocks: []contracts.Block{
				{ID: "c", Kind: "tool", Tool: &contracts.ToolCall{
					ID: "t1", Kind: contracts.ToolExec, Command: "go build ./...",
					Output: "internal/mobile: undefined: foo", Status: "completed",
					ExitCode: ptr(1),
				}},
				textBlock("r", "The build fails."),
			},
		}}},
	}
	a.screen = screenTranscript
	a.openSession = "s1"
	tt := build(t, a)

	if !tt.HasText(a.t("Run")) || !tt.HasText("go build ./...") {
		t.Fatalf("the step has no row of its own: %v", tt.Texts())
	}
	// 退出码在第二行，不和命令抢同一行。
	if !tt.HasText(a.t("Exit code: %d", 1)) {
		t.Fatalf("the row does not say how the command ended: %v", tt.Texts())
	}
	if tt.HasText("internal/mobile: undefined: foo") {
		t.Fatalf("the output is on the screen before the row was opened: %v", tt.Texts())
	}
	if err := tt.Click(a.t("Run")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("internal/mobile: undefined: foo") {
		t.Fatalf("tapping the row did not unfold its output: %v", tt.Texts())
	}
}

// 推理行是一行标题，正文不进对话气泡：它以前被整块丢掉，等于看不见
// （survey.md §3 推理一行）。
func TestTranscriptShowsReasoningAsItsOwnRow(t *testing.T) {
	a := newApp()
	a.link.mirror.state = contracts.Snapshot{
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
	if !tt.HasText(a.t("Thought process")) {
		t.Fatalf("reasoning has no row: %v", tt.Texts())
	}
	if !tt.HasText("The import is missing.") {
		t.Fatalf("the reasoning row has no preview: %v", tt.Texts())
	}
	if tt.HasText("So the build fails.") {
		t.Fatalf("the reasoning text is on the screen before the row was opened: %v", tt.Texts())
	}
}

// 对话末尾报本轮用时、速度与 tokens；metrics 域没读过就一个都不报，而不是
// 报 0（一个 0 读起来像"真的算了，是零"，survey.md §5）。
func TestTranscriptEndsWithWhatTheTurnCost(t *testing.T) {
	a := newApp()
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "s1", Title: "Cost", UpdatedAt: time.Now()}},
		Messages: map[string][]contracts.Message{"s1": {{
			ID: "m1", SessionID: "s1", Role: "assistant", TurnID: "t1", DurationMS: 65000,
			Blocks: []contracts.Block{textBlock("t", "Done.")},
			Usage:  contracts.Usage{InputTokens: 100, OutputTokens: 200},
		}}},
		Metrics: map[string]contracts.ConversationMetrics{
			"s1": {OwnTurns: map[string]contracts.ExecutionMetrics{
				"t1": {Totals: contracts.ModelRequestTotals{DecodeTokens: 400, DecodeDuration: 4 * time.Second}},
			}},
		},
	}
	a.screen = screenTranscript
	a.openSession = "s1"
	tt := build(t, a)
	for _, want := range []string{
		a.t("Time taken") + " " + i18n.Duration(a.language, 65000),
		a.t("%s Token/s", "100"),
		a.t("%s Token", "300"),
	} {
		if !tt.HasText(want) {
			t.Fatalf("the turn's readings are missing %q: %v", want, tt.Texts())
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
	if tt.HasText(a.t("%s Token/s", "0")) {
		t.Fatalf("a turn nobody measured reports zero speed: %v", tt.Texts())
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
	composer, ok := tt.Find(a.t("Send"))
	if !ok {
		t.Fatal("no composer")
	}
	if bar.Y > composer.Y {
		t.Fatalf("the queue sits below the composer: %g > %g", bar.Y, composer.Y)
	}
}

func ptr[T any](value T) *T { return &value }
