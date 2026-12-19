package workbench

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gcode/internal/contracts"
)

// leafState is a second workbench on the same backend snapshot, the way a
// workspace leaf gets its own State.
func leafState(t *testing.T, backend contracts.Service, snapshot contracts.Snapshot, host string) *State {
	t.Helper()
	state := New(nil, backend)
	state.Host = host
	state.Update(snapshot)
	t.Cleanup(func() { _ = state.Close() })
	return state
}

func openableFile(snapshot contracts.Snapshot) contracts.File {
	for _, file := range snapshot.Files {
		if file.Kind == "file" && !file.ReadOnly {
			return file
		}
	}
	return contracts.File{}
}

// Two workspace leaves hold their own surfaces: opening a tab, choosing the
// active one and pulling a tab out of one leaf never reaches another.
func TestLeafWorkspacesKeepTheirOwnSurfaces(t *testing.T) {
	s, backend, snapshot := testWorkspace(t)
	other := leafState(t, backend, snapshot, "leaf-b")
	file := openableFile(snapshot)
	s.OpenFile(file.ID)
	s.OpenSurface("changes")
	other.OpenSurface("history")
	other.OpenSurface("files")

	tabs, active := s.Tabs()
	if len(tabs) != 2 || tabs[active].Kind != "changes" {
		t.Fatalf("first leaf tabs = %+v active %d, want its file and its changes tab", tabs, active)
	}
	otherTabs, otherActive := other.Tabs()
	if len(otherTabs) != 2 || otherTabs[otherActive].Kind != "files" {
		t.Fatalf("second leaf tabs = %+v active %d, want its own history and files tabs", otherTabs, otherActive)
	}
	// Pulling the file tab out of the first leaf leaves the second leaf alone.
	if !s.DetachTab("file", file.ID) {
		t.Fatal("the first leaf did not hold the file tab")
	}
	if again := s.DetachTab("file", file.ID); again {
		t.Fatal("a detached tab was still there")
	}
	if tabs, _ := other.Tabs(); len(tabs) != 2 || tabs[0].Kind != "history" {
		t.Fatalf("detaching from one leaf changed another leaf: %+v", tabs)
	}
	if left, _ := s.Tabs(); len(left) != 1 || left[0].Kind != "changes" {
		t.Fatalf("the first leaf kept its detached tab: %+v", left)
	}
}

// Pulling a terminal tab out of a workspace detaches the view and never the
// host process: ending a terminal is an explicit terminal.close, not a drag.
func TestDetachTerminalTabDoesNotCloseTheProcess(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	var sent []contracts.Operation
	s.Dispatch = func(command contracts.Operation, _ func(error) bool) { sent = append(sent, command) }
	terminal := snapshot.Terminals[0]
	s.openTerminal(terminal)
	if s.ActiveKind() != "terminal" {
		t.Fatalf("the terminal did not open: %s", s.ActiveKind())
	}
	if !s.DetachTab("terminal", terminal.ID) {
		t.Fatal("the terminal tab was not there to detach")
	}
	if s.TabCount() != 0 {
		t.Fatalf("the detached terminal left %d tabs", s.TabCount())
	}
	for _, command := range sent {
		if _, ok := command.(contracts.CloseTerminal); ok {
			t.Fatal("dragging a terminal out of the workspace ended its process")
		}
	}
}

// A saved leaf reopens its tabs in order and skips surfaces whose backing data
// is gone, so a restored layout never draws a tab for a deleted terminal.
func TestReopenRestoresTabsAndSkipsGoneSurfaces(t *testing.T) {
	_, backend, snapshot := testWorkspace(t)
	file := openableFile(snapshot)
	terminal := snapshot.Terminals[0]
	restored := leafState(t, backend, snapshot, "leaf-restored")
	restored.Reopen([]TabRef{
		{Kind: "terminal", ID: "gone-terminal"},
		{Kind: "terminal", ID: terminal.ID},
		{Kind: "file", ID: file.ID},
		{Kind: "files", ID: "files"},
	}, 1)
	tabs, active := restored.Tabs()
	want := []TabRef{{Kind: "terminal", ID: terminal.ID}, {Kind: "file", ID: file.ID}, {Kind: "files", ID: "files"}}
	if !slices.Equal(tabs, want) {
		t.Fatalf("reopened tabs = %+v, want %+v", tabs, want)
	}
	// The saved active index 1 named the surviving terminal, which moved to
	// index 0 when the gone surface at 0 was skipped: the active tab follows
	// that mapping instead of landing on whatever now sits at 1.
	if active != 0 {
		t.Fatalf("reopened active = %d, want the mapped surviving terminal at 0", active)
	}
}

// A saved active index of 0 selects the first tab, not the last: restoring a
// leaf on its first surface never jumps to the end of the tab list.
func TestReopenActiveZeroSelectsTheFirstTab(t *testing.T) {
	_, backend, snapshot := testWorkspace(t)
	file := openableFile(snapshot)
	terminal := snapshot.Terminals[0]
	restored := leafState(t, backend, snapshot, "leaf-first")
	restored.Reopen([]TabRef{
		{Kind: "terminal", ID: terminal.ID},
		{Kind: "file", ID: file.ID},
		{Kind: "files", ID: "files"},
	}, 0)
	tabs, active := restored.Tabs()
	if len(tabs) != 3 {
		t.Fatalf("reopened %d tabs, want 3", len(tabs))
	}
	if active != 0 {
		t.Fatalf("reopened active = %d, want the first saved tab", active)
	}
}

// Switching the active tab of a workspace leaf reports a tab change, so the
// leaf persists what it shows; restoring or suppressing a batch does not.
func TestSelectingATabReportsTheChangeOnce(t *testing.T) {
	s, backend, snapshot := testWorkspace(t)
	file := openableFile(snapshot)
	s.OpenSurface("files")
	s.OpenFile(file.ID)
	calls := 0
	s.OnTabsChanged = func() { calls++ }
	s.selectTab(0)
	if calls != 1 {
		t.Fatalf("selecting another tab reported %d changes, want 1", calls)
	}
	s.selectTab(0)
	if calls != 1 {
		t.Fatalf("reselecting the active tab reported another change: %d", calls)
	}
	restored := leafState(t, backend, snapshot, "leaf-quiet")
	calls = 0
	restored.OnTabsChanged = func() { calls++ }
	restored.Reopen([]TabRef{{Kind: "files", ID: "files"}}, 0)
	if calls != 0 {
		t.Fatalf("restoring tabs reported %d changes while reopening, want 0", calls)
	}
	next := snapshot
	next.Revision++
	restored.Update(next)
	if calls != 0 {
		t.Fatalf("an unchanged snapshot reported %d tab changes, want 0", calls)
	}
}

// Pulling a file tab out of one workspace into another moves its open
// document with the unsaved edits and its autosave, so the edit survives the
// move and the source stops owning it.
func TestTransferTabMovesAFileDocumentWithItsEdits(t *testing.T) {
	s, backend, snapshot := testWorkspace(t)
	dst := leafState(t, backend, snapshot, "leaf-dst")
	file := openableFile(snapshot)
	s.OpenFile(file.ID)
	doc := s.documents[file.ID]
	doc.editor.Buffer.Set("unsaved move")
	if !doc.editor.Buffer.Modified() {
		t.Fatal("fixture edit did not mark the buffer modified")
	}
	timer := time.AfterFunc(time.Hour, func() {})
	doc.autosave = timer
	moved, ok := s.TransferTab(dst, "file", file.ID)
	if !ok {
		t.Fatal("the file tab was not transferred")
	}
	if moved != (TabRef{Kind: "file", ID: file.ID}) {
		t.Fatalf("transferred tab = %+v, want the file tab", moved)
	}
	if tabs, _ := s.Tabs(); len(tabs) != 0 {
		t.Fatalf("source kept its tab after the transfer: %+v", tabs)
	}
	if s.documents[file.ID] != nil {
		t.Fatal("source kept the file document after the transfer")
	}
	if dst.documents[file.ID] != doc {
		t.Fatal("destination did not take the same open document")
	}
	if timer.Stop() {
		t.Fatal("the moved document's old autosave timer was still armed in the source")
	}
	if got := dst.documents[file.ID].editor.Buffer.String(); got != "unsaved move" {
		t.Fatalf("moved document buffer = %q, want the unsaved edit", got)
	}
	if tabs, active := dst.Tabs(); len(tabs) != 1 || tabs[0].Kind != "file" || tabs[0].ID != file.ID || active != 0 {
		t.Fatalf("destination tabs = %+v active %d, want the file selected", tabs, active)
	}
}

// Pulling a tab out of a workspace removes it from the source tab list and
// its host process keeps running.
func TestDetachTabRemovesEveryKind(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	file := openableFile(snapshot)
	s.OpenFile(file.ID)
	if !s.DetachTab("file", file.ID) {
		t.Fatal("the file tab was not detached")
	}
	if s.documents[file.ID] != nil || s.TabCount() != 0 {
		t.Fatalf("detaching a file kept its document or tab: tabs=%d", s.TabCount())
	}
}

// SetConversation keeps the conversation requests are attributed to apart
// from the leaf's surfaces: switching the conversation never swaps them.
func TestSetConversationKeepsLeafSurfaces(t *testing.T) {
	s, _, _ := testWorkspace(t)
	s.OpenSurface("files")
	s.scopeID = "chat-0"
	before, _ := s.Tabs()
	s.SetConversation("chat-1")
	after, _ := s.Tabs()
	if s.scopeID != "chat-1" {
		t.Fatalf("scopeID = %q, want the conversation it was given", s.scopeID)
	}
	if !slices.Equal(before, after) {
		t.Fatalf("a conversation change switched the leaf's surfaces: %+v -> %+v", before, after)
	}
	if len(s.scopes) != 0 {
		t.Fatalf("a leaf kept per-conversation buckets: %+v", s.scopes)
	}
}

// Pulling a reply diff tab out of one workspace into another carries its diff
// state along, and a surface no workspace can reopen from the snapshot keeps
// its tab in the source instead of vanishing from both (section 7).
func TestTransferTabMovesReplyDiffAndRefusesUnknownKinds(t *testing.T) {
	s, backend, snapshot := testWorkspace(t)
	dst := leafState(t, backend, snapshot, "leaf-dst")
	s.OpenReplyDiff("message-1", contracts.ReplyFileChange{Path: "internal/layout.go", Before: "old\n", After: "new\n", HasDiff: true})
	id := "reply:message-1:internal/layout.go"
	if !s.HoldsTab("reply-diff", id) {
		t.Fatalf("fixture tabs = %+v, want the reply diff", s.tabs)
	}
	diff := s.diffs[id]
	if diff == nil {
		t.Fatal("fixture reply diff has no diff state")
	}
	if moved, ok := s.TransferTab(dst, "reply-diff", id); !ok || moved != (TabRef{Kind: "reply-diff", ID: id}) {
		t.Fatalf("reply diff transfer = %+v, %v, want the reply diff tab", moved, ok)
	}
	if s.HoldsTab("reply-diff", id) || s.diffs[id] != nil {
		t.Fatal("the source kept the reply diff after the transfer")
	}
	if !dst.HoldsTab("reply-diff", id) || dst.diffs[id] != diff {
		t.Fatalf("destination did not take the reply diff: tabs=%+v diff=%v", dst.tabs, dst.diffs[id] != nil)
	}
	s.choose("session", "chat-9", "Side chat")
	if _, ok := s.TransferTab(dst, "session", "chat-9"); ok {
		t.Fatal("a surface no workspace can reopen was transferred")
	}
	if !s.HoldsTab("session", "chat-9") {
		t.Fatal("a refused transfer took the source's tab")
	}
}

// A file tab pulled into a workspace that already has the same file open keeps
// both buffers: the transfer is refused instead of overwriting the document the
// destination holds (section 7).
func TestTransferTabRefusesToOverwriteAnOpenDocument(t *testing.T) {
	s, backend, snapshot := testWorkspace(t)
	dst := leafState(t, backend, snapshot, "leaf-dst")
	file := openableFile(snapshot)
	s.OpenFile(file.ID)
	dst.OpenFile(file.ID)
	s.documents[file.ID].editor.Buffer.Set("source edit")
	dst.documents[file.ID].editor.Buffer.Set("destination edit")
	if _, ok := s.TransferTab(dst, "file", file.ID); ok {
		t.Fatal("the transfer overwrote a document the destination already held")
	}
	if !s.HoldsTab("file", file.ID) || s.documents[file.ID].editor.Buffer.String() != "source edit" {
		t.Fatal("a refused transfer changed the source's tab or document")
	}
	if got := dst.documents[file.ID].editor.Buffer.String(); got != "destination edit" {
		t.Fatalf("destination buffer = %q, want its own edit", got)
	}
}

// A browser tab whose preview the destination cannot open stays in its source
// workspace with its view: a refused transfer never detaches the source first
// (sections 7 and 9).
func TestTransferTabKeepsABrowserTabWhosePreviewIsRefused(t *testing.T) {
	s, backend, snapshot := testWorkspace(t)
	dst := leafState(t, backend, snapshot, "leaf-dst")
	s.nextBrowser++
	id := fmt.Sprintf("browser-%d", s.nextBrowser)
	b := &browser{data: contracts.BrowserTab{ID: id, URL: "report.html", Title: "report.html"}, file: "report.html"}
	s.browsers[id] = b
	s.choose("browser", id, "report.html")
	if !s.HoldsTab("browser", id) {
		t.Fatalf("fixture tabs = %+v, want the browser tab", s.tabs)
	}
	if _, ok := s.TransferTab(dst, "browser", id); ok {
		t.Fatal("a browser tab whose preview cannot open was transferred")
	}
	if !s.HoldsTab("browser", id) || s.browsers[id] != b {
		t.Fatalf("a refused transfer dropped the source's browser tab or view: tabs=%+v", s.tabs)
	}
	if dst.TabCount() != 0 {
		t.Fatalf("a refused transfer opened a tab in the destination: %+v", dst.tabs)
	}
}

// A browser preview the destination can open moves over: the source lets its
// view go and the destination shows the same file (sections 7 and 9).
func TestTransferTabMovesABrowserPreview(t *testing.T) {
	s, backend, snapshot := testWorkspace(t)
	dst := leafState(t, backend, snapshot, "leaf-dst")
	path := filepath.Join(t.TempDir(), "report.html")
	if err := s.OpenFilePreview(path, "report.html"); err != nil {
		t.Fatal(err)
	}
	tabs, _ := s.Tabs()
	if len(tabs) != 1 || tabs[0].Kind != "browser" {
		t.Fatalf("fixture tabs = %+v, want the browser preview", tabs)
	}
	id := tabs[0].ID
	moved, ok := s.TransferTab(dst, "browser", id)
	if !ok {
		t.Fatal("the browser preview was not transferred")
	}
	// The moved preview keeps its own browser-N ID, so a layout snapshot that
	// recorded the tab before the move still names it (undo restores order and
	// active selection).
	if moved != (TabRef{Kind: "browser", ID: id}) {
		t.Fatalf("moved preview = %+v, want the same ID %q", moved, id)
	}
	if s.HoldsTab("browser", id) || s.browsers[id] != nil {
		t.Fatal("the source kept the browser preview after the transfer")
	}
	if dst.ActiveKind() != "browser" || dst.TabCount() != 1 {
		t.Fatalf("destination tabs = %+v, want the browser preview", dst.tabs)
	}
	if !dst.HoldsTab("browser", id) || dst.browsers[id] == nil {
		t.Fatalf("destination did not hold the preview under its own ID %q: tabs=%+v", id, dst.tabs)
	}
}

// A diff tab whose change is gone stays in its source workspace: the
// destination cannot reopen it from its snapshot, so the transfer is refused
// instead of dropping the tab from both (sections 7 and 9).
func TestTransferTabKeepsAStaleDiffTabInTheSource(t *testing.T) {
	s, backend, snapshot := testWorkspace(t)
	dst := leafState(t, backend, snapshot, "leaf-dst")
	s.OpenChange("change-layout")
	if !s.HoldsTab("diff", "change-layout") {
		t.Fatalf("fixture tabs = %+v, want the diff tab", s.tabs)
	}
	next := snapshot
	next.Changes = nil
	s.Update(next)
	dst.Update(next)
	if _, ok := s.TransferTab(dst, "diff", "change-layout"); ok {
		t.Fatal("a diff the destination cannot reopen was transferred")
	}
	if !s.HoldsTab("diff", "change-layout") {
		t.Fatalf("a refused transfer dropped the source's diff tab: tabs=%+v", s.tabs)
	}
	if dst.TabCount() != 0 {
		t.Fatalf("a refused transfer opened a tab in the destination: %+v", dst.tabs)
	}
}

// Pulling the second of two browsers out of a workspace keeps its own browser-N
// ID in the destination: the destination holds that ID, the source no longer
// does, and a browser opened fresh there continues after the moved number
// instead of colliding with it (sections 7 and 9).
func TestTransferTabKeepsTheBrowserIDAndTheNextBrowserContinues(t *testing.T) {
	s, backend, snapshot := testWorkspace(t)
	dst := leafState(t, backend, snapshot, "leaf-dst")
	s.OpenBrowser("https://example.com/first")
	s.OpenBrowser("https://example.com/second")
	if !s.HoldsTab("browser", "browser-1") || !s.HoldsTab("browser", "browser-2") {
		t.Fatalf("fixture tabs = %+v, want browser-1 and browser-2", s.tabs)
	}
	if !s.DetachTab("browser", "browser-1") {
		t.Fatal("fixture did not close browser-1")
	}
	moved, ok := s.TransferTab(dst, "browser", "browser-2")
	if !ok {
		t.Fatal("the second browser was not transferred")
	}
	if moved != (TabRef{Kind: "browser", ID: "browser-2"}) {
		t.Fatalf("moved browser = %+v, want browser-2", moved)
	}
	if left, _ := s.Tabs(); len(left) != 0 {
		t.Fatalf("source kept tabs after moving its last browser: %+v", left)
	}
	if dst.browsers["browser-2"] == nil || !dst.HoldsTab("browser", "browser-2") || dst.TabCount() != 1 {
		t.Fatalf("destination tabs = %+v, want browser-2 with its view", dst.tabs)
	}
	dst.OpenSurface("browser")
	if !dst.HoldsTab("browser", "browser-3") || dst.TabCount() != 2 {
		t.Fatalf("a fresh browser in the destination = %+v, want browser-3 after the moved browser-2", dst.tabs)
	}
}

// A browser tab whose ID the destination already holds stays in its source: the
// destination never overwrites its own surface, and the refused move drops
// neither tab (sections 7 and 9).
func TestTransferTabRefusesABrowserIDAlreadyHeldByTheDestination(t *testing.T) {
	s, backend, snapshot := testWorkspace(t)
	dst := leafState(t, backend, snapshot, "leaf-dst")
	s.OpenBrowser("https://example.com/source")
	dst.OpenBrowser("https://example.com/destination")
	if _, ok := s.TransferTab(dst, "browser", "browser-1"); ok {
		t.Fatal("a browser tab overwrote the destination tab with the same ID")
	}
	if !s.HoldsTab("browser", "browser-1") || s.browsers["browser-1"] == nil {
		t.Fatalf("a refused transfer dropped the source browser: tabs=%+v", s.tabs)
	}
	if !dst.HoldsTab("browser", "browser-1") || dst.browsers["browser-1"].data.URL != "https://example.com/destination" {
		t.Fatalf("a refused transfer changed the destination browser: tabs=%+v", dst.tabs)
	}
}

// A browser preview the destination already shows is not duplicated: the move
// reports the tab the destination actually holds (sections 7 and 9).
func TestTransferTabReportsThePreviewTheDestinationAlreadyHolds(t *testing.T) {
	s, backend, snapshot := testWorkspace(t)
	dst := leafState(t, backend, snapshot, "leaf-dst")
	dir := t.TempDir()
	report := filepath.Join(dir, "report.html")
	notes := filepath.Join(dir, "notes.html")
	if err := s.OpenFilePreview(report, "report.html"); err != nil {
		t.Fatal(err)
	}
	if err := dst.OpenFilePreview(notes, "notes.html"); err != nil {
		t.Fatal(err)
	}
	if !dst.DetachTab("browser", "browser-1") {
		t.Fatal("fixture did not close the destination's first preview")
	}
	if err := dst.OpenFilePreview(report, "report.html"); err != nil {
		t.Fatal(err)
	}
	if !dst.HoldsTab("browser", "browser-2") {
		t.Fatalf("fixture destination tabs = %+v, want the report preview as browser-2", dst.tabs)
	}
	moved, ok := s.TransferTab(dst, "browser", "browser-1")
	if !ok {
		t.Fatal("a preview the destination already shows was not transferred")
	}
	if moved != (TabRef{Kind: "browser", ID: "browser-2"}) {
		t.Fatalf("moved preview = %+v, want the destination's existing browser-2", moved)
	}
	if s.HoldsTab("browser", "browser-1") || s.TabCount() != 0 {
		t.Fatalf("source kept the preview after the move: tabs=%+v", s.tabs)
	}
	if dst.TabCount() != 1 || !dst.HoldsTab("browser", "browser-2") {
		t.Fatalf("destination duplicated the preview: tabs=%+v", dst.tabs)
	}
}

// A terminal the destination refuses (another workspace or leaf already shows
// it) stays in its source with its view: the source is detached only once the
// destination actually holds the tab (sections 7 and 9).
func TestTransferTabKeepsTheSourceWhenTheDestinationRefusesTheTerminal(t *testing.T) {
	s, backend, snapshot := testWorkspace(t)
	dst := leafState(t, backend, snapshot, "leaf-dst")
	terminal := snapshot.Terminals[0]
	s.Dispatch = func(contracts.Operation, func(error) bool) {}
	s.OpenSurface("terminal")
	if !s.HoldsTab("terminal", terminal.ID) || s.terminals[terminal.ID] == nil {
		t.Fatalf("fixture tabs = %+v, want the terminal tab and its view", s.tabs)
	}
	dst.OnTerminalOpen = func(string) bool { return false }
	if moved, ok := s.TransferTab(dst, "terminal", terminal.ID); ok {
		t.Fatalf("a terminal the destination refused was transferred as %+v", moved)
	}
	if !s.HoldsTab("terminal", terminal.ID) || s.terminals[terminal.ID] == nil {
		t.Fatalf("a refused transfer dropped the source's terminal tab or view: tabs=%+v", s.tabs)
	}
	if dst.TabCount() != 0 || dst.terminals[terminal.ID] != nil {
		t.Fatalf("a refused transfer opened the terminal in the destination: tabs=%+v", dst.tabs)
	}
}
