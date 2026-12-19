package desktop

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestTranscriptHistoryTextDoesNotReplayDuringActiveTurn(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			a := testApp(t)
			firstID := a.state.Sessions[0].ID
			a.palette = design.Palette("gcode", dark)
			a.state.Settings.Appearance.MotionPreference = "full"
			const history = "Earlier completed narration must remain fully visible when scrolling back through a running task."
			messages := []contracts.Message{
				{ID: "earlier", SessionID: firstID, TurnID: "turn", Role: "assistant", Streaming: true,
					Blocks: []contracts.Block{{ID: "earlier-text", Kind: "text", Text: history}}},
				{ID: "current", SessionID: firstID, TurnID: "turn", Role: "assistant", Streaming: true,
					Blocks: []contracts.Block{{ID: "current-thought", Kind: "reasoning", Text: "Still working"}}},
			}
			var cache transcriptCache
			mounted := ui.NewSignal(true)
			var ctx *ui.Context
			tt := ui.NewTester(func() {
				c := ui.Current()
				ctx = c
				a.configureMotion()
				c.SetTheme(a.palette.UI())
				a.prepareTranscriptMarkdown()
				entries := cache.entriesFor(1, firstID, messages, false)
				rows := cache.conversationFor(entries, false)
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					ui.Show(mounted, func() {
						for i, row := range rows {
							if !row.Activity {
								a.transcriptRowView(transcriptPane{cache: &cache, scope: "main"}, entries, rows, i, transcriptRowLayout{})
							}
						}
					})
				})
			}, 720, 300)
			check := func(stage string) {
				t.Helper()
				if !tt.HasText(history) || tt.FrameRequested() {
					t.Fatalf("%s replayed historical text: pending=%t texts=%q", stage, tt.FrameRequested(), tt.Texts())
				}
			}
			check("initial mount")
			ctx.Post(func() { mounted.Set(false) })
			tt.Frame()
			tt.Advance(time.Second)
			if tt.HasText(history) {
				t.Fatal("history did not unmount")
			}
			ctx.Post(func() { mounted.Set(true) })
			tt.Frame()
			check("remount")
		})
	}
}

func TestTranscriptLiveTextRemountPrimesExistingContentAndRevealsOnlyNewText(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.state.Settings.Appearance.MotionPreference = "full"
	const prefix = "This text was already received before its row entered the viewport."
	source := prefix
	mounted := ui.NewSignal(true)
	message := contracts.Message{SessionID: firstID, Streaming: true}
	setSource := func(text string) {
		message.Blocks = []contracts.Block{{ID: "live-text", Kind: "text", Text: text}}
		a.state.Messages[message.SessionID] = []contracts.Message{message}
		a.publishTranscriptUpdates()
	}
	setSource(source)
	var ctx *ui.Context
	tt := ui.NewTester(func() {
		ctx = ui.Current()
		a.configureMotion()
		a.prepareTranscriptMarkdown()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Show(mounted, func() {
				a.transcriptBlock(message, message.Blocks[0])
			})
		})
	}, 720, 300)
	if !tt.HasText(prefix) || tt.FrameRequested() {
		t.Fatalf("initial content replayed: pending=%t text=%q", tt.FrameRequested(), tt.Texts())
	}
	source += " " + strings.Repeat("new words ", 50)
	ctx.Post(func() { setSource(source) })
	tt.Frame()
	if !tt.HasText(prefix) || len(strings.Join(tt.Texts(), "")) >= len(source)-1 {
		t.Fatal("new stream data lost its reveal animation")
	}
	tt.Advance(25 * time.Millisecond)
	if !tt.HasText("new words") {
		t.Fatal("new stream data did not start to reveal")
	}
	ctx.Post(func() { mounted.Set(false) })
	tt.Frame()
	tt.Advance(time.Second)
	if tt.HasText(prefix) {
		t.Fatal("live text did not unmount")
	}
	ctx.Post(func() { mounted.Set(true) })
	tt.Frame()
	if !tt.HasText(strings.TrimSpace(source)) || tt.FrameRequested() {
		t.Fatalf("returning to live text replayed its prefix: pending=%t text=%q", tt.FrameRequested(), tt.Texts())
	}
}
