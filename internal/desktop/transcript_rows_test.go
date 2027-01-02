package desktop

import (
	"fmt"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestConversationRowsSplitAMessageIntoBlockRows(t *testing.T) {
	entries := []contracts.Message{
		{ID: "u1", Role: "user", Blocks: []contracts.Block{{ID: "u1b", Kind: "text", Text: "hello"}}},
		{ID: "a1", Role: "assistant", Blocks: []contracts.Block{
			{ID: "a1b1", Kind: "text", Text: "first"},
			{ID: "a1b2", Kind: "tool", Tool: &contracts.ToolCall{ID: "tool", Kind: contracts.ToolExec, Status: "completed"}},
			{ID: "a1b3", Kind: "text", Text: "last"},
		}},
		{ID: "a2", Role: "assistant"},
	}
	rows := conversationRows(entries, false, func(entry contracts.Message) []transcriptRow { return transcriptRows(entry, false) })
	if len(rows) != 5 {
		t.Fatalf("rows = %d, want 5", len(rows))
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if seen[row.Key] {
			t.Fatalf("row key %q repeats", row.Key)
		}
		seen[row.Key] = true
	}
	if !rows[0].User || !rows[0].Last || rows[0].TopGap != 0 {
		t.Fatalf("first row %+v", rows[0])
	}
	if rows[1].User || rows[1].Block != 0 || rows[1].TopGap != transcriptTurnGap || rows[1].Last {
		t.Fatalf("first block row %+v", rows[1])
	}
	if rows[2].TopGap != transcriptActivityGap || rows[3].TopGap != transcriptActivityGap {
		t.Fatalf("activity gaps %v/%v", rows[2].TopGap, rows[3].TopGap)
	}
	if !rows[3].Last {
		t.Fatal("the entry's footer is not on its last row")
	}
	if !rows[4].Bare || !rows[4].Last || rows[4].TopGap != transcriptTurnGap {
		t.Fatalf("an entry without rows %+v", rows[4])
	}
}

func TestConversationRowsLongTextHistory(t *testing.T) {
	entries := transcriptTurns("chat", 100)
	var cache transcriptCache
	var rows []conversationRow
	project := func(entry contracts.Message) []transcriptRow { return cache.rowsFor(entry, false) }
	allocs := testing.AllocsPerRun(5, func() {
		rows = conversationRows(entries, false, project)
	})
	if allocs > 2 {
		t.Fatalf("rebuilding the list from cached paragraphs took %.0f allocations", allocs)
	}
	ticks := messageRailTicks(entries, rows)
	if len(rows) != 1300 || len(ticks) != 100 {
		t.Fatalf("projected %d rows and %d prompts", len(rows), len(ticks))
	}
	for i, tick := range ticks {
		user, assistant := entries[2*i], entries[2*i+1]
		if rows[tick.Row].Key != user.ID || tick.Prompt != user.Blocks[0].Text || tick.Reply != assistant.Blocks[0].Text {
			t.Fatalf("incorrect outline at turn %d: %+v", i, tick)
		}
	}
}

// A virtualized transcript builds the rows in view, not every block of every
// reply: that is what keeps a long conversation's frames cheap.
func TestTranscriptListBuildsOnlyTheRowsInView(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.selectSession(firstID)
	blocks := make([]contracts.Block, 0, 60)
	for i := range 60 {
		blocks = append(blocks, contracts.Block{ID: fmt.Sprintf("b%02d", i), Kind: "text", Text: fmt.Sprintf("Paragraph %02d of the reply", i)})
	}
	a.state.Messages[a.sessionID] = []contracts.Message{{ID: "long", SessionID: a.sessionID, Role: "assistant", Blocks: blocks}}
	a.palette = design.Palette("gcode", false)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.DisableAnimations()
		c.SetTheme(a.palette.UI())
		a.chatView(chatPaneFrame(a, 900))
	}, 900, 600)
	// The conversation follows its end, so the tail's rows are the built ones.
	if !tt.HasText("Paragraph 59 of the reply") {
		t.Fatal("the last block is missing")
	}
	if tt.HasText("Paragraph 00 of the reply") {
		t.Fatal("a block far above the view was built")
	}
	a.activePaneScroll().jump(0, s.Start, false)
	tt.Frame()
	if !tt.HasText("Paragraph 00 of the reply") {
		t.Fatal("scrolling to the start did not build the first block")
	}
	if tt.HasText("Paragraph 59 of the reply") {
		t.Fatal("the list kept building rows it scrolled away")
	}
}

// MyGo can keep selected rows mounted after they scroll out of view.
func TestTranscriptSelectionCopiesAfterItsRowsScrollOut(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.selectSession(firstID)
	blocks := make([]contracts.Block, 0, 60)
	for i := range 60 {
		blocks = append(blocks, contracts.Block{ID: fmt.Sprintf("b%02d", i), Kind: "text", Text: fmt.Sprintf("Paragraph %02d of the reply", i)})
	}
	a.state.Messages[a.sessionID] = []contracts.Message{{ID: "long", SessionID: a.sessionID, Role: "assistant", Blocks: blocks}}
	a.palette = design.Palette("gcode", false)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.DisableAnimations()
		c.SetTheme(a.palette.UI())
		a.chatView(chatPaneFrame(a, 900))
	}, 900, 600)
	a.activePaneScroll().jump(0, s.Start, false)
	tt.Frame()
	first, ok := tt.Find("Paragraph 00 of the reply")
	if !ok {
		t.Fatal("the first block is missing")
	}
	last, ok := tt.Find("Paragraph 02 of the reply")
	if !ok {
		t.Fatal("the third block is missing")
	}
	tt.Press(ui.Point{X: first.X + 1, Y: first.Y + first.H/2}, 0)
	tt.MoveTo(ui.Point{X: last.X + last.W - 1, Y: last.Y + last.H/2})
	tt.Release(ui.Point{X: last.X + last.W - 1, Y: last.Y + last.H/2})
	want := "Paragraph 00 of the reply\nParagraph 01 of the reply\nParagraph 02 of the reply"
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); got != want {
		t.Fatalf("copy while rows were visible = %q, want %q", got, want)
	}
	tt.SetClipboard("")
	a.activePaneScroll().jump(0, 0, true)
	tt.Frame()
	if tail, found := tt.Find("Paragraph 59 of the reply"); !found || tail.Y < 0 || tail.Y+tail.H > 600 {
		t.Fatalf("last paragraph not in view: %+v", tail)
	}
	if selected, found := tt.Find("Paragraph 02 of the reply"); found && selected.Y+selected.H > 0 {
		t.Fatalf("selection did not scroll above the viewport: %+v", selected)
	}
	if tt.HasText("Paragraph 20 of the reply") {
		t.Fatal("the list retained unrelated rows outside the viewport")
	}
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); got != want {
		t.Fatalf("copied %q, want %q", got, want)
	}
	tt.Key(0, ui.KeyEscape)
	tt.SetClipboard("")
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); got != "" {
		t.Fatalf("copy after cancel restored a stale selection: %q", got)
	}
}

// The message's footer rides its last row, and the pointer being anywhere in
// the message's rows is what reveals it: rows are separate list items, so one
// row answering for the message would hide it while the pointer is above.
func TestTranscriptFooterFollowsTheMessageRows(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.selectSession(firstID)
	a.state.Messages[a.sessionID] = []contracts.Message{{ID: "reply", SessionID: a.sessionID, Role: "assistant", Blocks: []contracts.Block{
		{ID: "b1", Kind: "text", Text: "First block of the reply"},
		{ID: "b2", Kind: "text", Text: "Second block of the reply"},
		{ID: "b3", Kind: "text", Text: "Third block of the reply"},
	}}}
	a.palette = design.Palette("gcode", false)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.DisableAnimations()
		c.SetTheme(a.palette.UI())
		a.chatView(chatPaneFrame(a, 900))
	}, 900, 600)
	first, ok := tt.Find("First block of the reply")
	if !ok {
		t.Fatal("the first block is missing")
	}
	tt.MoveTo(ui.Point{X: first.X + 2, Y: first.Y + first.H/2})
	tt.Frame()
	if !a.transcriptEntryHovered(a.sessionID, "reply") {
		t.Fatal("hovering the first row did not reach the message's footer")
	}
	tt.MoveTo(ui.Point{X: 4, Y: 4})
	tt.Frame()
	if a.transcriptEntryHovered(a.sessionID, "reply") {
		t.Fatal("the footer stayed revealed after the pointer left")
	}
}

// Find moves to the row holding the match, not to the message around it.
func TestConversationMatchesNameTheRowOfTheMatch(t *testing.T) {
	a := testApp(t)
	entries := transcriptTurns(a.state.Sessions[0].ID, 1)
	entries[1].Blocks[2].Text = "needle here"
	rows := conversationRows(entries, false, func(entry contracts.Message) []transcriptRow { return transcriptRows(entry, false) })
	var cache transcriptCache
	matches := a.conversationMatches(&cache, entries, rows, "needle")
	if len(matches) != 1 || matches[0] != 3 {
		t.Fatalf("matches = %v, want the third block row", matches)
	}
}
