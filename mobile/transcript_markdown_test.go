package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

func TestAssistantReplyShowsNativeMarkdownAndCopiesItsSource(t *testing.T) {
	a := twoMessages(t)
	messages := a.link.mirror.state.Messages["s1"]
	messages[0].Blocks[0].Text = "## Keep my prompt literal"
	messages[1].Blocks[0].Text = "## Result\n\n**Build:** passing"
	messages[1].Streaming = true
	tt := ui.NewTester(func() { a.view() }, 360, 800)
	tt.Frame()

	heading, ok := tt.AccessByRole(ui.RoleHeading, "Result")
	// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	if !ok || heading.Bounds.X != phoneTokens().TranscriptInset {
		t.Fatalf("the streamed heading should begin at the reply's left edge, got %+v", heading)
	}
	if !tt.HasText("## Keep my prompt literal") {
		t.Fatalf("the prompt changed its source formatting: %v", tt.Texts())
	}
	if tt.HasText("## Result") {
		t.Fatalf("the reply still shows raw heading syntax: %v", tt.Texts())
	}

	messages[1].Blocks[0].Text += "\n\n- All tests passed."
	messages[1].Streaming = false
	tt.Frame()
	if !tt.HasText("All tests passed.") {
		t.Fatalf("the finished reply lost its last paragraph: %v", tt.Texts())
	}
	holdMessage(tt, copyMessageEntry(t, tt, a, "GCode"))
	chooseMessageCopy(t, tt, a)
	if got, want := tt.Clipboard(), messages[1].Blocks[0].Text; got != want {
		t.Fatalf("the reply copied %q, want its Markdown source %q", got, want)
	}
}

func TestCompletedReplyFooterCanCopyOrSelectItsOwnSource(t *testing.T) {
	a := twoMessages(t)
	a.language = i18n.English
	messages := a.link.mirror.state.Messages["s1"]
	const source = "## Result\n\n**Build:** passing"
	const joined = "Earlier model round.\n\n" + source
	messages[1].Blocks[0].Text = source
	messages[1].DurationMS = 65700
	messages[1].Streaming = true
	messages[1].TurnID = "shared-turn"
	tt := build(t, a)
	if _, ok := tt.AccessByRole(ui.RoleButton, a.t("Select text")); ok {
		t.Fatal("a streaming reply exposes completed actions")
	}
	messages[1].Streaming = false
	a.link.mirror.state.Messages["s1"] = append(messages[:1:1], contracts.Message{
		ID: "earlier-round", Role: "assistant", TurnID: "shared-turn", DurationMS: 65700,
		Blocks: []contracts.Block{textBlock("earlier-text", "Earlier model round.")},
	}, messages[1])
	tt.Frame()
	if got, want := strings.Count(strings.Join(tt.Texts(), "|"), "Time taken 1m 05s"), 1; got != want {
		t.Fatalf("got %d readings, want %d: %v", got, want, tt.Texts())
	}
	copyButton := buttonBox(t, tt, a.t("Copy message"))
	tt.ClickAt(copyButton.X+copyButton.W/2, copyButton.Y+copyButton.H/2)
	if got := tt.Clipboard(); got != joined {
		t.Fatalf("the reply footer copied %q", got)
	}
	selectButton := buttonBox(t, tt, a.t("Select text"))
	tt.ClickAt(selectButton.X+selectButton.W/2, selectButton.Y+selectButton.H/2)
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	raw, ok := tt.Find(joined)
	if !ok {
		t.Fatalf("the text sheet did not expose literal Markdown: %v", tt.Texts())
	}
	tt.ClickAt(raw.X+25, raw.Y+12)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.SetClipboard("")
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); !strings.Contains(got, "**Build:** passing") {
		t.Fatalf("native selection copied %q", got)
	}
	tt.SetClipboard("")
	if err := tt.Click(a.t("Copy all")); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != joined {
		t.Fatalf("Copy all copied %q", got)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Advance(500 * time.Millisecond)
	if a.replySourceOpen.Get() {
		t.Fatalf("Back did not close the raw text sheet: %v", tt.Texts())
	}
	if a.openSession != "s1" || !tt.HasText("Result") {
		t.Fatal("Back did not preserve the open conversation")
	}
}
