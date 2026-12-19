package desktop

import (
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/worklayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// scrollLeafToStart moves the leaf to the start of its transcript, leaving
// its tail, and returns its scroll. The fixture conversations are long enough
// to scroll without inventing history the host would not give back.
func scrollLeafToStart(t *testing.T, a *App, tt *ui.Tester, pane worklayout.PaneID) *transcriptScroll {
	t.Helper()
	if a.paneRegion().active != pane {
		a.activatePane(pane)
		tt.Frame()
	}
	scroll := a.paneScroll(pane)
	scroll.jump(0, s.Start, false)
	tt.Frame()
	tt.Frame()
	if scroll.viewport().atEnd {
		t.Fatalf("leaf %s stayed at its tail after being sent to its start", pane)
	}
	if first := scroll.viewport().first; first != 0 {
		t.Fatalf("leaf %s started at row %d, want the top of its transcript", pane, first)
	}
	return scroll
}

// leafAtTop reports that a leaf's scroll is showing its transcript from the
// first row, not following the tail from some later row. A conversation short
// enough to fit its leaf shows every row and reports atEnd too.
func leafAtTop(scroll *transcriptScroll) bool {
	return scroll != nil && scroll.viewport().first == 0
}

// editSessions publishes one local change to the snapshot's conversation
// metadata, the way a host snapshot carrying it arrives.
func editSessions(t *testing.T, a *App, edit func([]contracts.Session) []contracts.Session) {
	t.Helper()
	next := a.state
	next.Sessions = edit(slices.Clone(next.Sessions))
	next.Revision++
	a.apply(next)
}

// headerProgressCount counts the progress indicators inside a leaf's header
// band: the working activity glyph is the only progress role a header draws.
func headerProgressCount(tt *ui.Tester, box worklayout.Rect) int {
	count := 0
	for _, info := range tt.AccessAll() {
		if info.Role != ui.RoleProgress {
			continue
		}
		b := info.Bounds
		if b.W == 0 && b.H == 0 {
			continue
		}
		cx, cy := b.X+b.W/2, b.Y+b.H/2
		if cx >= float32(box.X) && cx <= float32(box.Right()) && cy >= float32(box.Y) && cy <= float32(box.Y)+design.WorkspacePaneHeaderHeight {
			count++
		}
	}
	return count
}

// Closing the focused leaf must not erase the conversation's reading position:
// the scroll stays with the conversation, so reopening it or undoing the close
// finds the same place (section 10).
func TestClosingActiveLeafKeepsTheConversationsScroll(t *testing.T) {
	t.Run("single leaf reopen", func(t *testing.T) {
		a := historyApp(t)
		a.sidebar = false
		tt := ui.NewTester(a.View, 1600, 880)
		tt.Frame()
		a.selectSession(a.state.Sessions[0].ID)
		tt.Frame()
		pane := a.paneRegion().active
		scroll := scrollLeafToStart(t, a, tt, pane)
		a.closePane(pane)
		tt.Frame()
		if got := a.sessionStates[a.state.Sessions[0].ID].Messages; got != scroll {
			t.Fatal("closing the active leaf erased the conversation's scroll")
		}
		a.selectSession(a.state.Sessions[0].ID)
		tt.Frame()
		tt.Frame()
		reopened := a.paneRegion().active
		if got := a.paneScroll(reopened); got != scroll {
			t.Fatal("reopening the conversation did not take its remembered scroll")
		}
		if !leafAtTop(scroll) {
			t.Fatalf("reopening the conversation lost its reading position: first=%d atEnd=%v", scroll.viewport().first, scroll.viewport().atEnd)
		}
	})

	t.Run("single leaf undo", func(t *testing.T) {
		a := historyApp(t)
		a.sidebar = false
		tt := ui.NewTester(a.View, 1600, 880)
		tt.Frame()
		a.selectSession(a.state.Sessions[0].ID)
		tt.Frame()
		pane := a.paneRegion().active
		scroll := scrollLeafToStart(t, a, tt, pane)
		a.closePane(pane)
		tt.Frame()
		if !a.undoPaneLayout(nil) {
			t.Fatal("closing the conversation left no layout step to undo")
		}
		tt.Frame()
		tt.Frame()
		restored := a.paneRegion().active
		if a.paneSession(restored) != a.state.Sessions[0].ID {
			t.Fatalf("undo restored %q, want chat-0", a.paneSession(restored))
		}
		if got := a.paneScroll(restored); got != scroll {
			t.Fatal("undo did not take the conversation's remembered scroll")
		}
		if !leafAtTop(scroll) {
			t.Fatalf("undo lost the conversation's reading position: first=%d atEnd=%v", scroll.viewport().first, scroll.viewport().atEnd)
		}
	})

	t.Run("split leaf undo and reopen", func(t *testing.T) {
		a, tt, _ := splitApp(t, historyApp(t))
		active := a.paneRegion().active
		activeSession := a.paneSession(active)
		scroll := scrollLeafToStart(t, a, tt, active)
		a.closePane(active)
		tt.Frame()
		if got := a.sessionStates[activeSession].Messages; got != scroll {
			t.Fatalf("closing the active leaf erased %q's scroll", activeSession)
		}
		if !a.undoPaneLayout(nil) {
			t.Fatal("closing a leaf left no layout step to undo")
		}
		tt.Frame()
		tt.Frame()
		if leaves := worklayout.Leaves(a.paneRegion().tree); len(leaves) != 2 {
			t.Fatalf("undo restored %d leaves, want 2", len(leaves))
		}
		if a.paneRegion().active != active {
			t.Fatalf("undo focused leaf %q, want the closed leaf %q", a.paneRegion().active, active)
		}
		if got := a.paneScroll(active); got != scroll {
			t.Fatal("undo did not take the conversation's remembered scroll")
		}
		if !leafAtTop(scroll) {
			t.Fatalf("undo lost the conversation's reading position: first=%d atEnd=%v", scroll.viewport().first, scroll.viewport().atEnd)
		}
		// Closing it again and reopening it from the sidebar finds the same
		// position in the leaf the region hands it.
		a.closePane(active)
		tt.Frame()
		a.selectSession(activeSession)
		tt.Frame()
		tt.Frame()
		target := a.paneRegion().active
		if a.paneSession(target) != activeSession {
			t.Fatalf("reopening shows %q, want %q", a.paneSession(target), activeSession)
		}
		if got := a.paneScroll(target); got != scroll {
			t.Fatal("reopening did not take the conversation's remembered scroll")
		}
		if !leafAtTop(scroll) {
			t.Fatalf("reopening lost the conversation's reading position: first=%d atEnd=%v", scroll.viewport().first, scroll.viewport().atEnd)
		}
	})
}

// A project switch installs another region: each leaf must take the scroll of
// the conversation it now shows, never the scroll another project's
// conversation was reading at in the same pane ID (sections 9 and 10).
func TestSwitchingProjectsKeepsEachLeavesScroll(t *testing.T) {
	a, tt, leaves := splitApp(t, historyApp(t))
	projectID := a.projectID
	firstID := a.state.Sessions[0].ID
	secondID := a.state.Sessions[1].ID
	secondProjectID := addDesktopProject(t, a)
	otherID := addDesktopSession(t, a, secondProjectID, "Other conversation")
	first, second := leaves[0].ID, leaves[1].ID
	if a.paneSession(first) != firstID || a.paneSession(second) != secondID {
		t.Fatalf("fixture leaves show %q and %q", a.paneSession(first), a.paneSession(second))
	}
	scrollA := scrollLeafToStart(t, a, tt, first)
	scrollB := scrollLeafToStart(t, a, tt, second)
	if scrollA == scrollB {
		t.Fatal("two leaves share one scroll")
	}

	// Switching to another project's conversation opens that project's layout:
	// the pane ID that used to show chat-0 now shows chat-6, with its own
	// fresh scroll at its own tail, not the one chat-0 was reading at.
	a.selectSession(otherID)
	tt.Frame()
	tt.Frame()
	if a.projectID != secondProjectID {
		t.Fatalf("selecting another project's conversation stayed on %q", a.projectID)
	}
	if got := a.paneSession(first); got != otherID {
		t.Fatalf("the other project's leaf shows %q, want chat-6", got)
	}
	if got := a.paneScroll(first); got == scrollA || got == scrollB {
		t.Fatal("the other project reused a leaf scroll from the project it left")
	}
	if !a.paneScroll(first).viewport().atEnd {
		t.Fatal("the other project's conversation did not start at its own tail")
	}
	if got := a.sessionStates[firstID].Messages; got != scrollA {
		t.Fatal("leaving the project dropped chat-0's reading position")
	}
	if got := a.sessionStates[secondID].Messages; got != scrollB {
		t.Fatal("leaving the project dropped chat-1's reading position")
	}

	// Coming back restores both leaves' own conversations and positions.
	a.selectSession(firstID)
	tt.Frame()
	tt.Frame()
	if a.projectID != projectID {
		t.Fatalf("returning stayed on %q", a.projectID)
	}
	if a.paneSession(first) != firstID || a.paneSession(second) != secondID {
		t.Fatalf("returning restored %q and %q", a.paneSession(first), a.paneSession(second))
	}
	if got := a.paneScroll(first); got != scrollA {
		t.Fatal("returning did not restore chat-0's scroll")
	}
	if got := a.paneScroll(second); got != scrollB {
		t.Fatal("returning did not restore chat-1's scroll")
	}
	if !leafAtTop(a.paneScroll(first)) || !leafAtTop(a.paneScroll(second)) {
		t.Fatalf("returning lost a reading position: first=%+v second=%+v", a.paneScroll(first).viewport(), a.paneScroll(second).viewport())
	}
	// The conversation the window left in the other project kept its own
	// scroll, not the one chat-0 had in that pane ID.
	if got := a.sessionStates[otherID].Messages; got == scrollA || got == scrollB {
		t.Fatal("chat-6 inherited the scroll of a conversation from another project")
	}
}

// Replacing the conversation of a leaf in place leaves the old conversation
// its reading position and starts the new one at its own tail.
func TestReplacingALeavesConversationKeepsTheOldScroll(t *testing.T) {
	a, tt, leaves := splitApp(t, historyApp(t))
	firstID := a.state.Sessions[0].ID
	thirdID := addDesktopSession(t, a, a.projectID, "Third conversation")
	first := leaves[0].ID
	if a.paneSession(first) != firstID {
		t.Fatalf("fixture leaf shows %q, want chat-0", a.paneSession(first))
	}
	scroll := scrollLeafToStart(t, a, tt, first)
	// Selecting a conversation no leaf shows replaces the focused leaf's
	// conversation in place.
	a.selectSession(thirdID)
	tt.Frame()
	if a.paneSession(first) != thirdID {
		t.Fatalf("the leaf shows %q, want chat-2", a.paneSession(first))
	}
	if got := a.sessionStates[firstID].Messages; got != scroll {
		t.Fatal("replacing the leaf's conversation dropped the old reading position")
	}
	if got := a.paneScroll(first); got == scroll {
		t.Fatal("the new conversation reused the old conversation's scroll")
	}
	if !a.paneScroll(first).viewport().atEnd {
		t.Fatal("the new conversation did not start at its own tail")
	}
}

// A leaf's header and placeholder follow its conversation's metadata: a
// rename, an archive, a deletion and an activity change all reach the leaf
// without the focus moving (sections 5 and 9).
func TestLeavesFollowConversationMetadata(t *testing.T) {
	t.Run("rename", func(t *testing.T) {
		a, tt, leaves := splitTestApp(t)
		_, inactive := activeAndInactive(a.paneRegion(), leaves)
		quiet := a.paneSession(inactive)
		oldTitle := a.paneTitle(a.sessionOfLeaf(inactive), true)
		const renamed = "Renamed quiet conversation"
		editSessions(t, a, func(sessions []contracts.Session) []contracts.Session {
			for i := range sessions {
				if sessions[i].ID == quiet {
					sessions[i].Title = renamed
				}
			}
			return sessions
		})
		tt.Frame()
		if _, ok := tt.Find(paneCloseName(renamed)); !ok {
			t.Fatalf("the header did not follow the rename to %q: %v", renamed, tt.Texts())
		}
		if !tt.HasText(renamed) {
			t.Fatalf("the renamed conversation is not on screen: %v", tt.Texts())
		}
		if tt.HasText(oldTitle) {
			t.Fatalf("the old title %q stayed on screen", oldTitle)
		}
	})

	t.Run("archive and delete", func(t *testing.T) {
		a, tt, leaves := splitTestApp(t)
		start, active := a.paneRegion().active, a.sessionID
		inactive := leaves[0].ID
		if inactive == start {
			inactive = leaves[1].ID
		}
		quiet := a.paneSession(inactive)
		quietTitle := a.paneTitle(a.sessionOfLeaf(inactive), true)
		if _, ok := tt.Find(paneCloseName(quietTitle)); !ok {
			t.Fatalf("fixture leaf %s has no header", inactive)
		}
		editSessions(t, a, func(sessions []contracts.Session) []contracts.Session {
			for i := range sessions {
				if sessions[i].ID == quiet {
					sessions[i].Archived = true
				}
			}
			return sessions
		})
		tt.Frame()
		if !tt.HasText("This conversation is gone") {
			t.Fatalf("the archived leaf kept its old body: %v", tt.Texts())
		}
		if _, ok := tt.Find(paneCloseName("Missing conversation")); !ok {
			t.Fatal("the archived leaf lost its header close control")
		}
		if _, ok := tt.Find("Open conversation " + quietTitle); ok {
			t.Fatal("the archived leaf still offers the old summary")
		}
		// Pressing the placeholder must not focus the archived conversation.
		if err := tt.Click("Open conversation Missing conversation"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.sessionID != active || a.paneRegion().active != start {
			t.Fatalf("pressing the archived placeholder selected %q (leaf %q)", a.sessionID, a.paneRegion().active)
		}

		// Removing the conversation from the snapshot leaves the same
		// placeholder, and pressing it must not turn the window into the
		// new-conversation canvas.
		editSessions(t, a, func(sessions []contracts.Session) []contracts.Session {
			return slices.DeleteFunc(sessions, func(session contracts.Session) bool { return session.ID == quiet })
		})
		tt.Frame()
		if !tt.HasText("This conversation is gone") {
			t.Fatalf("the deleted leaf kept its old body: %v", tt.Texts())
		}
		if _, ok := tt.Find(paneCloseName(quietTitle)); ok {
			t.Fatal("the deleted leaf still draws its old header")
		}
		if err := tt.Click("Open conversation Missing conversation"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.sessionID != active || a.paneRegion().active != start {
			t.Fatalf("pressing the deleted placeholder selected %q (leaf %q)", a.sessionID, a.paneRegion().active)
		}
	})

	t.Run("activity glyph", func(t *testing.T) {
		a, tt, leaves := splitTestApp(t)
		_, inactive := activeAndInactive(a.paneRegion(), leaves)
		quiet := a.paneSession(inactive)
		box := paneLeafBox(a, inactive)
		if got := headerProgressCount(tt, box); got != 0 {
			t.Fatalf("the idle leaf's header already shows %d progress glyphs", got)
		}
		editSessions(t, a, func(sessions []contracts.Session) []contracts.Session {
			for i := range sessions {
				if sessions[i].ID == quiet {
					sessions[i].Status = contracts.Working
				}
			}
			return sessions
		})
		tt.Frame()
		tt.Advance(50 * time.Millisecond)
		if got := headerProgressCount(tt, box); got != 1 {
			t.Fatalf("the working leaf's header shows %d progress glyphs, want 1", got)
		}
		editSessions(t, a, func(sessions []contracts.Session) []contracts.Session {
			for i := range sessions {
				if sessions[i].ID == quiet {
					sessions[i].Status = contracts.Idle
				}
			}
			return sessions
		})
		tt.Frame()
		tt.Advance(50 * time.Millisecond)
		if got := headerProgressCount(tt, box); got != 0 {
			t.Fatalf("the finished leaf's header kept %d progress glyphs", got)
		}
	})
}

// The session information card floats over the whole conversation column: in
// a split region it reserves nothing inside either leaf, so it stays out of
// the way instead of covering a leaf's body (section 10).
func TestInfoCardDoesNotCoverASplitLeaf(t *testing.T) {
	a := historyApp(t)
	secondID := a.state.Sessions[1].ID
	a.selectSession(a.state.Sessions[0].ID)
	a.expanded["session-info-user"], a.expanded["session-info"] = true, true
	tt := ui.NewTester(a.View, 1600, 880)
	tt.Frame()
	if !infoCardShown(tt) {
		t.Fatalf("the lone conversation did not show the information card: %v", tt.Texts())
	}
	if _, visible := a.infoVisibility(); !visible {
		t.Fatal("the lone conversation reports no information card")
	}
	a.openSessionBeside(secondID)
	tt.Frame()
	if _, visible := a.infoVisibility(); visible {
		t.Fatal("the split region still reports the window-level information card")
	}
	if infoCardShown(tt) {
		t.Fatal("the information card stayed over the split leaves")
	}
	for _, leaf := range worklayout.Leaves(a.paneRegion().tree) {
		if reserve := a.paneReserve(float32(paneLeafBox(a, leaf.ID).W)); reserve != 0 {
			t.Fatalf("split leaf %s reserved %g for a card that does not show", leaf.ID, reserve)
		}
	}
	active := a.paneRegion().active
	activeBox := paneLeafBox(a, active)
	if !insideLeaf(a.composerSurface, activeBox) {
		t.Fatalf("the active leaf's composer %+v crossed its leaf %+v", a.composerSurface, activeBox)
	}
	if !insideLeaf(a.conversationViewport, activeBox) {
		t.Fatalf("the active leaf's body %+v crossed its leaf %+v", a.conversationViewport, activeBox)
	}
	// The lone conversation keeps the card: hiding it belongs to the split,
	// not to the card.
	if !a.undoPaneLayout(nil) {
		t.Fatal("the split left no layout step to undo")
	}
	tt.Frame()
	if !infoCardShown(tt) {
		t.Fatal("returning to a lone conversation did not bring the card back")
	}
}

// infoCardShown reports the session information card by the branch-changes
// control only it carries.
func infoCardShown(tt *ui.Tester) bool {
	_, ok := tt.AccessNamed("Changes")
	return ok
}

// A leaf whose conversation was archived or deleted draws the placeholder, so
// its conversation leaves the detail scope and its projected messages are
// released (section 10).
func TestArchivedLeafLeavesTheSubscriptionScope(t *testing.T) {
	a, tt, leaves := splitApp(t, historyApp(t))
	_, inactive := activeAndInactive(a.paneRegion(), leaves)
	quiet := a.paneSession(inactive)
	active := a.sessionID
	if !slices.Contains(a.sessionScopeIDs(), quiet) {
		t.Fatalf("the split leaf's conversation %q is not in scope: %v", quiet, a.sessionScopeIDs())
	}
	if len(a.state.Messages[quiet]) == 0 {
		t.Fatalf("fixture conversation %q has no projected messages", quiet)
	}
	editSessions(t, a, func(sessions []contracts.Session) []contracts.Session {
		for i := range sessions {
			if sessions[i].ID == quiet {
				sessions[i].Archived = true
			}
		}
		return sessions
	})
	tt.Frame()
	if slices.Contains(a.sessionScopeIDs(), quiet) {
		t.Fatalf("the archived leaf's conversation %q stayed in scope: %v", quiet, a.sessionScopeIDs())
	}
	if _, ok := a.state.Messages[quiet]; ok {
		t.Fatalf("the archived leaf kept its projected messages for %q", quiet)
	}
	if !slices.Contains(a.sessionScopeIDs(), active) {
		t.Fatalf("the focused conversation %q left the scope: %v", active, a.sessionScopeIDs())
	}
}

// boundedMessagePreview reads the same preview as folding the whole message
// text, without joining a large reply first.
func TestBoundedMessagePreviewMatchesFullMessageText(t *testing.T) {
	messages := []contracts.Message{
		{},
		{Blocks: []contracts.Block{{Kind: "text", Text: "  hello   world  "}}},
		{Blocks: []contracts.Block{
			{Kind: "text", Text: "first line"},
			{Kind: "code", Text: "ignored code"},
			{Kind: "text", Text: ""},
			{Kind: "text", Text: "\n second\n\nblock\t"},
		}},
		{Blocks: []contracts.Block{{Kind: "text", Text: strings.Repeat("word ", 400)}}},
		{Blocks: []contracts.Block{
			{Kind: "text", Text: strings.Repeat("a", 200)},
			{Kind: "text", Text: strings.Repeat("b", 200)},
		}},
		{Blocks: []contracts.Block{{Kind: "text", Text: strings.Repeat("句子", 300)}}},
		{Blocks: []contracts.Block{{Kind: "text", Text: "a"}, {Kind: "text", Text: "b"}}},
	}
	for i, message := range messages {
		for _, limit := range []int{1, 2, 5, 30, paneDigestLimit} {
			want := railPreviewText(contracts.MessageText(message), limit)
			if got := boundedMessagePreview(message, limit); got != want {
				t.Fatalf("message %d limit %d: bounded preview = %q, want %q", i, limit, got, want)
			}
		}
	}
}
