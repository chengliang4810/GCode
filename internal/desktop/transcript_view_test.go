package desktop

import (
	"testing"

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
