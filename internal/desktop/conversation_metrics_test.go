package desktop

import (
	"fmt"
	"testing"
	"time"

	"gcode/internal/accounting"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/i18n"
	"gcode/internal/model"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func metricRequest(session, turn, provider, id string, input, output int, duration time.Duration) contracts.ModelRequest {
	return contracts.ModelRequest{ID: id, SessionID: session, TurnID: turn,
		ProviderID: provider, ProviderName: provider, ModelID: "family/model",
		Usage:          model.Usage{Known: true, OutputKnown: true, CacheKnown: true, Input: input, Output: output, Cached: input / 2},
		DecodeDuration: duration}
}

func TestConversationMetricsIncludeOnlyOwnedWork(t *testing.T) {
	t0 := time.Date(2026, 11, 12, 10, 0, 0, 0, time.UTC)
	at := func(seconds int) *time.Time {
		end := t0.Add(time.Duration(seconds) * time.Second)
		return &end
	}
	a := &App{state: contracts.Snapshot{
		Sessions: []contracts.Session{
			{ID: "main"}, {ID: "child", ParentSessionID: "main", ParentRunID: "first", SubagentType: "general"},
			{ID: "nested", ParentSessionID: "child", ParentRunID: "child-turn", SubagentType: "general"},
			{ID: "other-child", ParentSessionID: "main", ParentRunID: "second", SubagentType: "general"},
			{ID: "side", ParentSessionID: "main", SideChat: true}, {ID: "fork", ParentSessionID: "main"},
		},
		Messages: map[string][]contracts.Message{"child": nil, "main": {{TurnID: "first", Blocks: []contracts.Block{{Subagent: &contracts.Subagent{SessionID: "child"}}}}}},
		Runs: []contracts.Run{
			{ID: "first", SessionID: "main", StartedAt: t0, FinishedAt: at(10)},
			{ID: "child-turn", SessionID: "child", StartedAt: t0.Add(2 * time.Second), FinishedAt: at(5)},
			{ID: "nested-turn", SessionID: "nested", StartedAt: t0.Add(3 * time.Second), FinishedAt: at(4)},
			{ID: "other-turn", SessionID: "other-child", StartedAt: t0.Add(6 * time.Second), FinishedAt: at(8)},
			{ID: "second", SessionID: "main", StartedAt: t0.Add(20 * time.Second), FinishedAt: at(35)},
			{ID: "side-turn", SessionID: "side", StartedAt: t0, FinishedAt: at(60)},
			{ID: "fork-turn", SessionID: "fork", StartedAt: t0, FinishedAt: at(90)},
		},
		ModelRequests: []contracts.ModelRequest{
			metricRequest("main", "first", "A", "a", 100, 100, time.Second),
			metricRequest("main", "first", "A", "retry", 20, 10, time.Second),
			metricRequest("main", "second", "B", "b", 200, 90, 9*time.Second),
			metricRequest("main", "", "Naming", "name", 1, 1, time.Second),
			metricRequest("child", "child-turn", "C", "c", 10, 10, time.Second),
			metricRequest("nested", "nested-turn", "D", "d", 10, 10, time.Second),
			metricRequest("other-child", "other-turn", "C", "e", 5, 5, time.Second),
			metricRequest("side", "side-turn", "S", "s", 999, 999, time.Second),
			metricRequest("fork", "fork-turn", "F", "f", 999, 999, time.Second),
		},
	}}
	accounting.Refresh(&a.state, []string{"main", "child"})
	reply := a.metricsFor("main", "first")
	if reply.totals.Requests != 2 || reply.totals.Input+reply.totals.Output != 230 ||
		len(reply.models) != 1 || reply.generationDuration != 2*time.Second {
		t.Fatalf("reply scope or multi-model totals: %+v", reply)
	}
	if reply.wallDuration != 10*time.Second {
		t.Fatalf("reply wall time counted overlapping subagent runs: %v", reply.wallDuration)
	}
	total := a.metricsFor("main", "")
	if total.totals.Requests != 4 || total.totals.Input+total.totals.Output != 522 || total.generationDuration != 12*time.Second {
		t.Fatalf("conversation counted another session or omitted maintenance: %+v", total)
	}
	if total.wallDuration != 25*time.Second {
		t.Fatalf("conversation wall time counted a side chat/fork or double counted parallel runs: %v", total.wallDuration)
	}
	child := a.metricsFor("child", "")
	if child.totals.Requests != 1 || child.totals.Input+child.totals.Output != 20 || child.wallDuration != 3*time.Second {
		t.Fatalf("child footer should show its own work, excluding nested agents: %+v", child)
	}
}

func TestConversationMetricsUnknownAndZero(t *testing.T) {
	for _, tc := range []struct {
		name   string
		totals contracts.ModelRequestTotals
		want   string
	}{
		{"unrecorded", contracts.ModelRequestTotals{}, "—"},
		{"reported zero", contracts.ModelRequestTotals{Requests: 1}, "0 Token"},
		{"unknown", contracts.ModelRequestTotals{Requests: 1, UnknownUsage: 1}, "—"},
		{"partial", contracts.ModelRequestTotals{Requests: 2, UnknownUsage: 1, Input: 20, Output: 10}, "30 Token"},
		{"unrecorded earlier reply", contracts.ModelRequestTotals{Requests: 1, Unrecorded: true, Input: 20, Output: 10}, "30 Token"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			a := &App{}
			ui.NewTester(func() {
				got = a.metricTokens(tc.totals.Input+tc.totals.Output, tc.totals.Requests == 0 || tc.totals.UnknownUsage > 0 || tc.totals.Unrecorded)
			}, 1, 1)
			if got != tc.want {
				t.Fatalf("reading=%q want %q", got, tc.want)
			}
		})
	}
}

func TestConversationMetricsMarkUnrecordedRunsWithoutChargingForks(t *testing.T) {
	a := &App{state: contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "main"}, {ID: "fork", ParentSessionID: "main"}},
		Runs:     []contracts.Run{{ID: "old", SessionID: "main"}},
		Messages: map[string][]contracts.Message{
			"main": {{Role: "assistant", ModelID: "P/M", TurnID: "old"}},
			"fork": {{Role: "assistant", ModelID: "P/M", TurnID: "old"}},
		},
		ModelRequests: []contracts.ModelRequest{metricRequest("main", "new", "P", "r", 100, 20, time.Second)},
	}}
	accounting.Refresh(&a.state, []string{"main", "fork"})
	if stats := a.metricsFor("main", ""); !stats.totals.Unrecorded || stats.totals.Input+stats.totals.Output != 120 {
		t.Fatal("missing earlier accounting was presented as a complete total")
	}

	if stats := a.metricsFor("fork", ""); stats.totals.Unrecorded || stats.totals.Requests != 0 {
		t.Fatal("inherited text was charged to its fork")
	}
}

func TestConversationMetricsVisibilityFollowsUsefulData(t *testing.T) {
	for _, tc := range []struct {
		name    string
		request contracts.ModelRequest
		run     time.Duration
		zeroRun bool
		want    []string
	}{
		{name: "unknown failed request"},
		{name: "reported zero", request: contracts.ModelRequest{Usage: model.Usage{Known: true}}, want: []string{"0 Token"}},
		{name: "partial usage", request: contracts.ModelRequest{Usage: model.Usage{Input: 12}}, want: []string{"12 Token"}},
		{name: "generation time only", request: contracts.ModelRequest{DecodeDuration: time.Second}, want: []string{"Time taken —"}},
		{name: "wall time", request: contracts.ModelRequest{Usage: model.Usage{Known: true}}, run: 2500 * time.Millisecond, want: []string{"Time taken 2s"}},
		{name: "known zero wall time", request: contracts.ModelRequest{Usage: model.Usage{Known: true}}, zeroRun: true, want: []string{"Time taken 0s"}},
		{name: "negative generation time", request: contracts.ModelRequest{DecodeDuration: -time.Second}},
		{name: "cache without usable denominator", request: contracts.ModelRequest{Usage: model.Usage{CacheKnown: true}}},
		{name: "cache", request: contracts.ModelRequest{Usage: model.Usage{CacheKnown: true, Input: 20, Cached: 10}}, want: []string{"20 Token", "Cache hit 50.0%"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			a.state.ModelRequests = nil
			a.state.Runs = nil
			sessionID := a.state.Sessions[0].ID
			selected := ui.NewSignal(sessionID)
			tt := ui.NewTester(func() {
				ui.Row().Style(s.Width(s.Fill)).Children(func() { ui.DynamicOn(selected.Get, a.conversationMetricsView) })
			}, 720, 80)
			if len(tt.Texts()) != 0 {
				t.Fatalf("empty conversation exposed metrics: %v", tt.Texts())
			}
			tc.request.SessionID = sessionID
			a.state.ModelRequests = []contracts.ModelRequest{tc.request}
			if tc.run > 0 || tc.zeroRun {
				started := a.now().Add(-tc.run)
				finished := a.now()
				a.state.Runs = []contracts.Run{{ID: "run", SessionID: sessionID, StartedAt: started, FinishedAt: &finished, DurationMS: tc.run.Milliseconds()}}
			}
			a.state.Revision++ // The core publishes new accounting with a new revision.
			a.state.Messages[sessionID] = nil
			accounting.Refresh(&a.state, []string{sessionID})
			a.publishConversationMetrics()
			tt.Frame()
			if len(tc.want) == 0 {
				if len(tt.Texts()) != 0 {
					t.Fatalf("unknown data exposed placeholder metrics: %v", tt.Texts())
				}
				return
			}
			for _, want := range tc.want {
				if !tt.HasText(want) {
					t.Fatalf("first useful data did not reveal %q: %v", want, tt.Texts())
				}
			}
			a.state.ModelRequests = append(a.state.ModelRequests, contracts.ModelRequest{SessionID: sessionID})
			a.state.Revision++
			accounting.Refresh(&a.state, []string{sessionID})
			a.publishConversationMetrics()
			tt.Frame()
			if len(tt.Texts()) == 0 {
				t.Fatal("subsequent unknown request hid existing metrics")
			}
			selected.Set("empty")
			tt.Frame()
			if len(tt.Texts()) != 0 {
				t.Fatalf("switching sessions retained another conversation's metrics: %v", tt.Texts())
			}
			selected.Set(sessionID)
			tt.Frame()
			if len(tt.Texts()) == 0 {
				t.Fatal("returning to the conversation lost its metrics")
			}
		})
	}
}

func TestMetricDurationUsesWholeSeconds(t *testing.T) {
	for _, test := range []struct {
		name     string
		duration time.Duration
		known    bool
		want     string
	}{
		{"unknown", time.Second, false, "—"},
		{"zero", 0, true, "0s"},
		{"negative", -time.Second, true, "0s"},
		{"subsecond", 900 * time.Millisecond, true, "0s"},
		{"fraction discarded", 2500 * time.Millisecond, true, "2s"},
		{"last second", time.Minute - time.Nanosecond, true, "59s"},
		{"minute rollover", time.Minute, true, "1m"},
		{"last minute", time.Hour - time.Nanosecond, true, "59m 59s"},
		{"hour rollover", time.Hour, true, "1h"},
		{"long running", 353*time.Minute + 48900*time.Millisecond, true, "5h 53m 48s"},
		{"last hour", 24*time.Hour - time.Nanosecond, true, "23h 59m 59s"},
		{"day rollover", 24 * time.Hour, true, "1d"},
		{"multiple days", 51*time.Hour + 4*time.Minute + 5900*time.Millisecond, true, "2d 03h 04m 05s"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := metricDuration(test.duration, test.known); got != test.want {
				t.Fatalf("elapsed = %q, want %q", got, test.want)
			}
		})
	}
}

func TestConversationMetricsElapsedSecondsAndStableDigits(t *testing.T) {
	for _, language := range []string{"en", "zh-CN"} {
		for _, dark := range []bool{false, true} {
			for _, reply := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/dark=%v/reply=%v", language, dark, reply), func(t *testing.T) {
					a := testApp(t)
					a.state.Settings.General.Language = language
					a.palette = design.Palette("gcode-dark", dark)
					stats := conversationMetrics{turns: 2, wallKnown: true, totals: contracts.ModelRequestTotals{Requests: 47, Input: 100}}
					reading := ui.NewSignalFunc(stats, func(a, b conversationMetrics) bool { return a.wallDuration == b.wallDuration })
					tt := ui.NewTester(func() {
						c := ui.Current()
						c.SetTheme(a.palette.UI())
						ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
							a.metricsGroup("elapsed", reading.Get, reply)
						})
					}, 900, 100)
					tt.SetLocale(i18n.Native(language))
					for _, format := range []struct {
						base   time.Duration
						prefix string
					}{
						{0, ""},
						{42 * time.Minute, "42m "},
						{5*time.Hour + 53*time.Minute, "5h 53m "},
						{51*time.Hour + 4*time.Minute, "2d 03h 04m "},
					} {
						var initial ui.Rect
						for i, seconds := range []int{11, 12, 18, 19, 20, 22, 28, 38, 48, 58, 59} {
							for _, fractional := range []time.Duration{100 * time.Millisecond, 900 * time.Millisecond} {
								stats.wallDuration = format.base + time.Duration(seconds)*time.Second + fractional
								reading.Set(stats)
								tt.Frame()
								duration := fmt.Sprintf("%ds", seconds)
								if format.prefix != "" {
									duration = fmt.Sprintf("%s%02ds", format.prefix, seconds)
								}
								reading := a.t("Time taken") + " " + duration
								bounds, ok := tt.Find(reading)
								if !ok {
									t.Fatalf("integer-second reading missing: %q; got %v", reading, tt.Texts())
								}
								if i == 0 && fractional == 100*time.Millisecond {
									initial = bounds
								}
								if bounds != initial {
									t.Fatalf("elapsed digits moved the footer: initial=%+v actual=%+v at %v", initial, bounds, stats.wallDuration)
								}
							}
						}
					}
				})
			}
		}
	}
}

func TestConversationMetricsFooterThemesAndNarrowWidth(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := testApp(t)
		sessionID := a.state.Sessions[0].ID
		a.palette = design.Palette("gcode-dark", dark)
		a.state.ModelRequests = []contracts.ModelRequest{metricRequest(sessionID, "turn", "Custom provider", "r", 100, 20, time.Second)}
		turnStarted, turnFinished := a.now().Add(-time.Second), a.now()
		a.state.Runs = []contracts.Run{{ID: "turn", SessionID: sessionID, StartedAt: turnStarted, FinishedAt: &turnFinished, DurationMS: 1000}}
		message := contracts.Message{ID: "reply", SessionID: sessionID, TurnID: "turn", CreatedAt: time.Now(),
			Blocks: []contracts.Block{{Kind: "text", Text: "copy only this reply"}}}
		a.state.Messages[sessionID] = []contracts.Message{message}
		accounting.Refresh(&a.state, []string{sessionID})
		for _, width := range []int{320, 720} {
			var dateLabel string
			showReply := ui.NewSignal(true)
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(a.palette.UI())
				dateLabel = date(message.CreatedAt.Local(), "Jan 2, 3:04 PM")
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					ui.Show(showReply, func() {
						a.transcriptFooter(message, func() bool { return true })
					})
					a.conversationMetricsView(sessionID)
				})
			}, float32(width), 700)
			tt.Advance(time.Second)
			timing, timingOK := tt.Find("Time taken 1s")
			usage, usageOK := tt.Find("Turn usage: Usage 120 Token")
			copyButton, copyOK := tt.Find("Copy message")
			dateText, dateOK := tt.Find(dateLabel)
			if !timingOK || !usageOK || !copyOK || !dateOK ||
				copyButton.X+copyButton.W > usage.X || usage.X+usage.W > timing.X || timing.X+timing.W > dateText.X {
				t.Fatalf("reply footer must show copy, usage, time, date: copy=%+v usage=%+v time=%+v date=%+v",
					copyButton, usage, timing, dateText)
			}
			if err := tt.Click("Copy message"); err != nil || tt.Clipboard() != "copy only this reply" {
				t.Fatalf("copy action copied accounting or broke: %q %v", tt.Clipboard(), err)
			}
			tt.MoveTo(ui.Point{X: usage.X + usage.W/2, Y: usage.Y + usage.H/2})
			tt.Advance(time.Second)
			if !tt.HasText("Custom provider") || !tt.HasText("family/model") || !tt.HasText("50.0%") {
				t.Fatalf("full reply panel missing fields: %v", tt.Texts())
			}
			if tt.HasText("Cache count coverage") || tt.HasText("1/1 requests") {
				t.Fatalf("usage panel still shows count coverage: %v", tt.Texts())
			}
			if panel, ok := tt.Find("Turn usage"); !ok || panel.X < 0 || panel.X+panel.W > float32(width+1) {
				t.Fatalf("panel outside narrow pane: %+v", panel)
			} else {
				tt.MoveTo(ui.Point{X: panel.X + 2, Y: panel.Y + 2})
				tt.Advance(time.Second)
				if !tt.HasText("Custom provider") || !tt.HasText("family/model") {
					t.Fatal("moving into the usage panel closed it")
				}
			}
			tt.Key(0, ui.KeyEscape)
			if _, ok := tt.Find("Turn usage"); ok {
				t.Fatalf("Escape left usage panel open: %v", tt.Texts())
			}
			tt.MoveTo(ui.Point{X: float32(width - 1), Y: 699})
			tt.Advance(time.Second)
			showReply.Set(false)
			tt.Frame()
			conversationTime, timeOK := tt.Find("Time taken 1s")
			conversationUsage, usageOK := tt.Find("Conversation usage: 120 Token, Cache hit 50.0%")
			if !timeOK || !usageOK || conversationTime.X+conversationTime.W > conversationUsage.X {
				t.Fatalf("composer footer must show time before usage: time=%+v usage=%+v", conversationTime, conversationUsage)
			}
			tt.MoveTo(ui.Point{X: conversationTime.X + conversationTime.W/2, Y: conversationTime.Y + conversationTime.H/2})
			tt.Advance(time.Second)
			if !tt.HasText("Time taken") || !tt.HasText("Output speed") || !tt.HasText("1s") || !tt.HasText("1 rounds 1 steps") {
				t.Fatalf("time panel did not open at %+v (width %d): %v", conversationTime, width, tt.Texts())
			}
			for _, removed := range []string{"Speed count coverage", "First-token count coverage", "Speed excludes first-token wait and tool execution."} {
				if tt.HasText(removed) {
					t.Fatalf("time panel still shows %q", removed)
				}
			}
			tt.MoveTo(ui.Point{X: float32(width - 1), Y: 699})
			tt.Advance(time.Second)
			if tt.HasText("Output speed") {
				t.Fatal("leaving the trigger and panel did not close the time panel")
			}
		}
	}
}

func TestConversationMetricsMultiModelPanelUpdatesAndMissingTiming(t *testing.T) {
	a := testApp(t)
	sessionID := a.state.Sessions[0].ID
	first := metricRequest(sessionID, "turn", "Provider A", "first", 100, 20, time.Second)
	second := metricRequest(sessionID, "turn", "Provider B", "second", 200, 40, 2*time.Second)
	second.Usage.CacheKnown = false
	a.state.ModelRequests = []contracts.ModelRequest{first, second}
	turnStarted, turnFinished := a.now().Add(-4*time.Second), a.now()
	a.state.Runs = []contracts.Run{{ID: "turn", SessionID: sessionID, StartedAt: turnStarted, FinishedAt: &turnFinished, DurationMS: 4000}}
	message := contracts.Message{ID: "reply", SessionID: sessionID, TurnID: "turn"}
	a.state.Messages[sessionID] = []contracts.Message{message}
	accounting.Refresh(&a.state, []string{sessionID})
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(a.palette.UI())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { a.replyMetricsView(message) })
	}, 700, 700)
	if err := tt.Click("Turn usage: Usage 360 Token"); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Provider A", "Provider B", "family/model", "50.0%", "—"} {
		if !tt.HasText(text) {
			t.Fatalf("multi-model or missing-cache detail omitted %q: %v", text, tt.Texts())
		}
	}
	a.state.ModelRequests = append(a.state.ModelRequests, metricRequest(sessionID, "turn", "Provider A", "third", 100, 20, time.Second))
	a.state.Revision++
	accounting.Refresh(&a.state, []string{sessionID})
	a.publishConversationMetrics()
	tt.Frame()
	if !tt.HasText("480 Token") || tt.HasText("Cache count coverage") || tt.HasText("2/3 requests") {
		t.Fatalf("open panel did not update with new accounting: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if err := tt.Click("Time taken 4s"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("0/3 requests") || !tt.HasText("—") || !tt.HasText("20 Token/s") || !tt.HasText("4s") {
		t.Fatalf("historical missing timing was inferred: %v", tt.Texts())
	}
}

func TestSubagentFooterWrapAndStop(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := testApp(t)
		a.palette = design.Palette("gcode-dark", dark)
		child := createSideSession(t, a)
		child.SubagentType = "general"
		child.Status = contracts.Working
		child.ModelID = "Magipe/group/deepseek-v4.1-flash"
		child.ReasoningLevel = "high"
		for i := range a.state.Sessions {
			if a.state.Sessions[i].ID == child.ID {
				a.state.Sessions[i] = child
			}
		}
		a.state.ModelRequests = []contracts.ModelRequest{metricRequest(child.ID, "turn", "Magipe", "r", 100, 20, time.Second)}
		finished := a.now()
		a.state.Runs = []contracts.Run{{ID: "turn", SessionID: child.ID, StartedAt: finished.Add(-time.Second), FinishedAt: &finished, Status: "completed"}}
		a.state.Messages[child.ID] = nil
		accounting.Refresh(&a.state, []string{child.ID})
		holdDesktopJobs(t, a)
		for _, width := range []int{720, int(design.RightMin)} {
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(a.palette.UI())
				a.subagentTranscriptFooter(child)
			}, float32(width), 240)
			modelLabel := child.ModelID + " " + a.t(child.ReasoningLevel)
			model, modelOK := tt.Find(modelLabel)
			timing, timingOK := tt.Find("Time taken 1s")
			usage, usageOK := tt.Find("Conversation usage: 120 Token, Cache hit 50.0%")
			stopLabel := "Stop response in " + child.Title
			stop, stopOK := tt.Find(stopLabel)
			if !modelOK || !timingOK || !usageOK || !stopOK {
				t.Fatalf("footer missing controls at %d: %v", width, tt.Texts())
			}
			for _, bounds := range []ui.Rect{model, timing, usage} {
				if bounds.X < 0 || bounds.X+bounds.W > stop.X {
					t.Fatalf("footer content exceeds its column at %d: content=%+v stop=%+v", width, bounds, stop)
				}
			}
			if width == 720 && (timing.Y >= model.Y+model.H || model.X+model.W > timing.X) {
				t.Fatalf("model and time should share a row: model=%+v time=%+v", model, timing)
			}
			if usage.Y != timing.Y || timing.X+timing.W > usage.X {
				t.Fatalf("time and usage should stay together: time=%+v usage=%+v", timing, usage)
			}
			if gap := stop.X - (usage.X + usage.W); gap < 5.5 || gap > 6.5 {
				t.Fatalf("metrics should align right beside stop at %d: usage=%+v stop=%+v", width, usage, stop)
			}
			if width < 720 && timing.Y < model.Y+model.H {
				t.Fatalf("time and usage should wrap below the model: model=%+v time=%+v", model, timing)
			}
			if err := tt.Click(stopLabel); err != nil {
				t.Fatal(err)
			}
		}
		if len(queuedOperations[contracts.StopMessage](a)) != 2 {
			t.Fatalf("expected two stop commands, got %+v", queuedOperations[contracts.StopMessage](a))
		}
		for _, command := range queuedOperations[contracts.StopMessage](a) {
			if command.SessionID != child.ID {
				t.Fatalf("wrong stop target: %+v", command)
			}
		}
	}
}
