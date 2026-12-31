package desktop

import (
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/linkui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// transcriptMessageForTest renders one message the way the transcript list
// does: as its projected rows inside one selection scope.
func (a *App) transcriptMessageForTest(message contracts.Message) {
	cache := &transcriptCache{}
	messages := cache.entriesFor(0, message.SessionID, []contracts.Message{message}, a.state.Settings.General.CompactMode)
	rows := cache.conversationFor(messages, a.state.Settings.General.CompactMode)
	pane := transcriptPane{cache: cache, scope: "test", session: message.SessionID}
	root := ui.Column().Style(s.Width(s.Fill)).Selectable()
	selection := linkui.BeginSelection(root)
	if a.transcriptSelections == nil {
		a.transcriptSelections = map[string]*linkui.Selection{}
	}
	a.transcriptSelections[pane.scope] = selection
	previous := a.linkSelection
	a.linkSelection = selection
	defer func() { a.linkSelection = previous }()
	root.Children(func() {
		for i := range rows {
			a.transcriptRowView(pane, messages, rows, i, transcriptRowLayout{})
		}
	})
	selection.Menu(root)
}

// Conversation code keeps its original tabs; the shared code-block view
// supplies the editor's tab stops without rewriting the source.
func TestTranscriptCodeBlockUsesNativeTabs(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.selectSession(firstID)
	a.state.Messages[a.sessionID] = []contracts.Message{
		{ID: "m", SessionID: a.sessionID, Role: "assistant", Blocks: []contracts.Block{
			{ID: "b", Kind: "text", Text: "```go\nfunc main() {\n\tif x {\n\t\tpanic(1)\n\t}\n}\n```"},
		}},
	}
	a.palette = design.Palette("gcode", false)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(a.palette.UI())
		a.transcriptMessageForTest(a.state.Messages[a.sessionID][0])
	}, 900, 600)
	if !tt.HasText("\tif x {") || !tt.HasText("\t\tpanic(1)") {
		t.Fatalf("code block no longer retains its source tabs: %q", tt.Texts())
	}
}

func TestTranscriptStreamingCodeReading(t *testing.T) {
	a := testApp(t)
	a.palette = design.Palette("gcode-dark", true)
	a.state.Settings.Appearance.ReduceMotion = true
	id := a.state.Sessions[0].ID
	code := "\t" + strings.Repeat("longIdentifier.", 15) + "value\n"
	b := contracts.Block{ID: "code-text", Kind: "text", Text: "## 混排测试\n\n查看 `render()`。\n\n```go\n"}
	m := contracts.Message{ID: "reply", SessionID: id, Role: "assistant", Streaming: true, Blocks: []contracts.Block{b}}
	a.state.Messages[id] = []contracts.Message{m}
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(a.palette.UI())
		a.prepareTranscriptMarkdown()
		ui.Column().Style(s.Width(s.Fill)).Children(func() { a.transcriptBlock(m, b) })
	}, 360, 600)
	tt.SetLocale("en")
	tt.Frame()
	a.state.Messages[id][0].Blocks[0].Text += code + "```\n\n最后一段。\n\n"
	a.publishTranscriptUpdates()
	tt.Advance(time.Second)
	before, ok := tt.Find("Code, go")
	if !ok || before.W > 360 {
		t.Fatalf("long code overflowed: %+v", before)
	}
	a.state.Messages[id][0].Streaming = false
	a.publishTranscriptUpdates()
	tt.Advance(time.Second)
	if after, ok := tt.Find("Code, go"); !ok || after != before {
		t.Fatalf("code moved on completion: %+v -> %+v", before, after)
	}
	if err := tt.Click("Copy code"); err != nil {
		t.Fatal(err)
	}
	if tt.Clipboard() != code {
		t.Fatalf("source changed on copy: %q", tt.Clipboard())
	}
}
