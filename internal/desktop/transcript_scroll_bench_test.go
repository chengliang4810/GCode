package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/accounting"
	"gcode/internal/contracts"
	sessionstore "gcode/internal/session/store"
	"gcode/internal/session/tree"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Measures the production view and wheel input without touching a user profile.
// Tester measures CPU layout/build work; it does not measure native GPU presentation.
func BenchmarkTranscriptWheel(b *testing.B) {
	for _, scene := range []struct {
		count int
		rich  bool
	}{{20, false}, {200, false}, {200, true}} {
		count := scene.count
		b.Run(fmt.Sprintf("messages=%d/rich=%v", count, scene.rich), func(b *testing.B) {
			app := testApp(b)
			app.selectSession(app.state.Sessions[0].ID)
			app.state.Settings.General.Language = "en"
			app.state.Settings.Appearance.ReduceMotion = true
			app.expanded["session-info-user"] = true
			app.expanded["session-info"] = false
			app.ensureComposerFooterRefs(false)
			messages := transcriptTurns(app.sessionID, count)
			if scene.rich {
				for i := range messages {
					if messages[i].Role != "assistant" {
						continue
					}
					for j := range messages[i].Blocks {
						messages[i].Blocks[j].Text = "### 滚动性能测量\n\n" + strings.Repeat("这是用于测试滚动布局的中文正文，包含 **强调内容**、`inline code` 和普通段落。", 8) + "\n\n```go\n" + strings.Repeat("func example() { println(123) }\n", 12) + "```\n"
					}
				}
			}
			app.state.Messages[app.sessionID] = messages
			app.state.Revision++
			accounting.Refresh(&app.state, nil, []string{app.sessionID})
			tt := ui.NewTester(app.View, 1320, 880)
			defer tt.Close()
			tt.Frame()
			scroll := app.activePaneScroll()
			scroll.jump(len(app.activePaneTranscript().flat)/2, s.Start, false)
			point := transcriptWheelPoint(b, tt, scroll)
			low, high := scroll.viewport().first, scroll.viewport().first
			b.ReportAllocs()
			n := 0
			for b.Loop() {
				delta := float32(-36)
				if n%40 >= 20 {
					delta = 36
				}
				tt.Wheel(point, 0, delta, true, 0)
				first := scroll.viewport().first
				low, high = min(low, first), max(high, first)
				n++
			}
			if b.N >= 20 && low == high {
				b.Fatal("wheel never changed the first visible row")
			}
			b.ReportMetric(float64(high-low), "scrolled-rows")
		})
	}
}

func transcriptWheelPoint(b *testing.B, tt *ui.Tester, scroll *transcriptScroll) ui.Point {
	b.Helper()
	// DrawOver publishes the laid-out viewport on the next frame.
	tt.Frame()
	tt.Frame()
	bounds := scroll.viewport().bounds
	if bounds.W <= 0 || bounds.H <= 0 {
		b.Fatal("missing transcript viewport")
	}
	return ui.Point{X: bounds.X + bounds.W/2, Y: bounds.Y + bounds.H/2}
}

func benchmarkStoredSession(b *testing.B) sessionstore.Record {
	b.Helper()
	path := os.Getenv("GCODE_SCROLL_SESSION_FILE")
	if path == "" {
		b.Skip("set GCODE_SCROLL_SESSION_FILE to a closed session.jsonl")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	var header tree.Header
	if err := json.NewDecoder(bytes.NewReader(raw)).Decode(&header); err != nil {
		b.Fatal(err)
	}
	journal, err := tree.Parse(raw, header.ID, header.RootID)
	if err != nil {
		b.Fatal(err)
	}
	record, _, err := sessionstore.RestoreJournal(journal, journal.Head())
	if err != nil {
		b.Fatal(err)
	}
	return record
}

func BenchmarkStoredTranscriptWheel(b *testing.B) {
	record := benchmarkStoredSession(b)
	for _, scene := range []struct {
		position string
		scale    float32
	}{{"start", 1}, {"middle", 1}, {"end", 1}, {"middle", 2}, {"sweep", 2}, {"sweep-open", 2}} {
		position := scene.position
		b.Run(fmt.Sprintf("%s/scale=%g", position, scene.scale), func(b *testing.B) {
			app := testApp(b)
			app.selectSession(app.state.Sessions[0].ID)
			app.ensureComposerFooterRefs(false)
			app.state.Settings.Appearance.ReduceMotion = true
			app.expanded["session-info-user"] = true
			app.expanded["session-info"] = false
			for i := range record.Messages {
				record.Messages[i].SessionID = app.sessionID
				record.Messages[i].Streaming = false
			}
			for i := range record.Runs {
				record.Runs[i].SessionID = app.sessionID
			}
			app.state.Messages[app.sessionID] = record.Messages
			app.state.Runs = record.Runs
			app.state.Revision++
			accounting.Refresh(&app.state, accounting.Attempts{app.sessionID: record.Attempts}, []string{app.sessionID})
			if position == "sweep-open" {
				for _, message := range transcriptEntries(record.Messages) {
					for _, row := range transcriptRows(message, false) {
						if len(row.Activity) > 0 {
							app.rememberActivityFold(row.ID, true)
						}
					}
				}
			}
			tt := ui.NewTester(app.View, 1320, 880)
			defer tt.Close()
			tt.SetScale(scene.scale)
			tt.Frame()
			row := 0
			if position == "middle" {
				row = len(app.activePaneTranscript().flat) / 2
			}
			if position == "end" {
				row = len(app.activePaneTranscript().flat) - 1
			}
			app.activePaneScroll().jump(row, s.Start, false)
			point := transcriptWheelPoint(b, tt, app.activePaneScroll())
			b.ReportAllocs()
			n := 0
			timings := make([]float64, 0, 4096)
			direction := float32(120)
			for b.Loop() {
				delta := float32(36)
				if n%80 >= 40 || position == "end" {
					delta = -36
				}
				if position == "end" && n%80 >= 40 {
					delta = 36
				}
				if strings.HasPrefix(position, "sweep") {
					if app.activePaneScroll().viewport().atEnd {
						direction = -120
					}
					first := app.activePaneScroll().viewport().first
					if first == 0 && direction < 0 {
						direction = 120
					}
					delta = direction
				}
				started := time.Now()
				tt.Wheel(point, 0, delta, true, 0)
				timings = append(timings, float64(time.Since(started))/float64(time.Millisecond))
				n++
			}
			b.ReportMetric(float64(len(app.activePaneTranscript().flat)), "rows")
			slices.Sort(timings)
			b.ReportMetric(timings[(len(timings)-1)*95/100], "p95-ms")
			b.ReportMetric(timings[len(timings)-1], "max-ms")
		})
	}
}

func BenchmarkStoredConversationMetrics(b *testing.B) {
	record := benchmarkStoredSession(b)
	a := &App{state: contracts.Snapshot{Revision: 1, Sessions: []contracts.Session{record.Session}, Messages: map[string][]contracts.Message{record.Session.ID: record.Messages}, Runs: record.Runs}}
	accounting.Refresh(&a.state, accounting.Attempts{record.Session.ID: record.Attempts}, []string{record.Session.ID})
	b.Run("recalculate", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			accounting.Measure(record.Session.ID, record.Messages, record.Attempts, record.Runs)
		}
	})
	b.Run("saved-projection", func(b *testing.B) {
		a.metricsFor(record.Session.ID, "")
		b.ReportAllocs()
		for b.Loop() {
			a.metricsFor(record.Session.ID, "")
		}
	})
}

func BenchmarkTranscriptLongSession(b *testing.B) {
	for _, count := range []int{100, 1000} {
		b.Run(fmt.Sprintf("turns=%d", count), func(b *testing.B) {
			messages := transcriptTurns("", count)
			last := &messages[len(messages)-1]
			last.Streaming = true
			last.Blocks[len(last.Blocks)-1].Text = strings.Repeat("A paragraph with **bold**, `code`, and words.\n\n", 64)

			b.Run("cold-open", func(b *testing.B) {
				app, tt := longTranscriptTester(b, messages)
				want := len(app.activePaneTranscript().flat)
				tt.Close()
				b.ReportAllocs()
				for b.Loop() {
					*app.activePaneTranscript() = transcriptCache{}
					app.paneScrolls[app.paneRegion().active] = newTranscriptScroll()
					tt := ui.NewTester(app.View, 1320, 880)
					tt.Frame()
					tt.Close()
					if got := len(app.activePaneTranscript().flat); got == 0 || got != want {
						b.Fatalf("cold-open projected %d rows, want %d", got, want)
					}
				}
				b.ReportMetric(float64(want), "rows")
			})
			b.Run("stream-while-reading-history", func(b *testing.B) {
				app, tt := longTranscriptTester(b, messages)
				defer tt.Close()
				app.activePaneScroll().jump(len(app.activePaneTranscript().flat)/2, s.Start, false)
				tt.Frame()
				b.ReportAllocs()
				for b.Loop() {
					app.applyEvent(contracts.Event{Kind: "message.delta", Revision: app.state.Revision + 1,
						SessionID: app.sessionID, MessageID: last.ID, BlockKind: "text", Text: " more"})
					tt.Frame()
				}
			})
		})
	}
}

func longTranscriptTester(tb testing.TB, messages []contracts.Message) (*App, *ui.Tester) {
	tb.Helper()
	app := testApp(tb)
	app.selectSession(app.state.Sessions[0].ID)
	app.state.Settings.General.Language = "en"
	app.state.Settings.Appearance.ReduceMotion = true
	app.expanded["session-info-user"] = true
	app.expanded["session-info"] = false
	app.ensureComposerFooterRefs(false)
	messages = slices.Clone(messages)
	for i := range messages {
		messages[i].SessionID = app.sessionID
	}
	app.state.Messages[app.sessionID] = messages
	app.state.Revision++
	accounting.Refresh(&app.state, nil, []string{app.sessionID})
	tt := ui.NewTester(app.View, 1320, 880)
	tt.Frame()
	return app, tt
}

// BenchmarkTranscriptMessageChanged includes event handling and a CPU frame
// while the reader remains in the middle of the conversation.
func BenchmarkTranscriptMessageChanged(b *testing.B) {
	for _, turns := range []int{100, 1000, 5000} {
		for _, kind := range []string{"text", "tool"} {
			b.Run(fmt.Sprintf("turns=%d/%s", turns, kind), func(b *testing.B) {
				messages := transcriptTurns("", turns)
				last := &messages[len(messages)-1]
				last.Streaming = true
				last.Blocks = last.Blocks[:1]
				if kind == "tool" {
					last.Blocks[0] = contracts.Block{ID: "call", Kind: "tool", Tool: &contracts.ToolCall{
						ID: "call", Kind: contracts.ToolExec, Name: "shell", Status: "running",
					}}
				}
				app, tt := longTranscriptTester(b, messages)
				defer tt.Close()
				cache, scroll := app.activePaneTranscript(), app.activePaneScroll()
				scroll.jump(len(cache.flat)/2, s.Start, false)
				tt.Frame()
				tt.Frame()
				first := scroll.viewport().first
				if first <= 0 || scroll.viewport().atEnd {
					b.Fatal("expected to be reading history")
				}
				message := app.state.Messages[app.sessionID][len(messages)-1].Clone()
				block := &message.Blocks[0]
				revision := app.state.Revision
				b.ReportAllocs()
				for b.Loop() {
					if kind == "tool" {
						block.Tool.Command += " more"
					} else {
						block.Text += " more"
					}
					app.applyEvent(contracts.Event{Kind: contracts.EventMessageChanged, SessionID: app.sessionID,
						Revision: app.state.Revision + 1, Message: &message})
					tt.Frame()
				}
				if cache.revision != revision+uint64(b.N) || scroll.viewport().first != first {
					b.Fatal("missing update or lost scroll position")
				}
				row := cache.tail.rows[0]
				if kind == "tool" {
					if row.Activity[0].Tool.Command != block.Tool.Command {
						b.Fatal("stale tool activity")
					}
				} else if row.Block.Text != block.Text {
					b.Fatal("stale reply text")
				}
				b.ReportMetric(float64(len(cache.flat)), "rows")
			})
		}
	}
}
