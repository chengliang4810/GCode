package desktop

import (
	"fmt"
	"strings"
	"unicode"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/worklayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// workspaceRegion is the workspace's own split tree (docs/workspace-split.md
// section 3): its leaves carry conversations, terminals or workspace surfaces,
// its ratios are relative, and it holds no rendering state. One leaf is today's
// single conversation; a split adds another leaf beside it.
type workspaceRegion struct {
	tree worklayout.Tree
	// sessions, terminals and leafWorkspaces hold what each leaf carries, by
	// kind: a conversation ID ("" is the new-conversation canvas), a host
	// terminal ID, or nothing for a workspace leaf, whose surfaces live in its
	// own workbench state (a.leafWorkspaces).
	sessions  map[worklayout.PaneID]string
	terminals map[worklayout.PaneID]string
	active    worklayout.PaneID
	next      int
}

const firstConversationPane worklayout.PaneID = "conversation-1"

func newPaneRegion(session string) *workspaceRegion {
	region := &workspaceRegion{sessions: map[worklayout.PaneID]string{}, terminals: map[worklayout.PaneID]string{}, next: 1}
	region.tree = &worklayout.Leaf{Kind: worklayout.PaneKindSession, ID: firstConversationPane}
	region.sessions[firstConversationPane], region.active = session, firstConversationPane
	return region
}

// leafOf finds one leaf of the tree by its pane ID.
func leafOf(tree worklayout.Tree, id worklayout.PaneID) (worklayout.Leaf, bool) {
	for _, leaf := range worklayout.Leaves(tree) {
		if leaf.ID == id {
			return leaf, true
		}
	}
	return worklayout.Leaf{}, false
}

// paneRegion returns the workspace's split region, opened on the selected
// session. Nothing is created until the region draws its first leaf.
func (a *App) paneRegion() *workspaceRegion {
	if a.panes == nil {
		a.panes = newPaneRegion(a.sessionID)
	}
	return a.panes
}

// paneRevision marks a layout or drop change: the region's reactive geometry
// and its painter follow it, so a preview never waits for a rebuilt view.
func (a *App) paneRevision() *ui.Signal[uint64] {
	if a.paneRevisionSignal == nil {
		a.paneRevisionSignal = ui.NewSignal(uint64(0))
	}
	return a.paneRevisionSignal
}

func (a *App) markPaneLayout() {
	revision := a.paneRevision()
	revision.Set(revision.Peek() + 1)
}

// paneSessionUpdates is the signal the leaves follow for their conversations'
// metadata (sections 5 and 9): rename, archive, deletion and activity changes
// wake it, while transcript deltas do not, so a busy conversation never
// rebuilds the headers of the others.
func (a *App) paneSessionUpdates() *ui.Signal[uint64] {
	if a.paneSessionRevision == nil {
		a.paneSessionRevision = ui.NewSignal(uint64(0))
	}
	return a.paneSessionRevision
}

// publishPaneSessionUpdates tells the leaves that a conversation's metadata
// changed.
func (a *App) publishPaneSessionUpdates() {
	if a.paneSessionRevision == nil {
		return
	}
	revision := a.paneSessionRevision
	revision.Set(revision.Peek() + 1)
}

// paneSession reports the session a leaf shows. The empty ID is the
// new-conversation canvas, which is a conversation too.
func (a *App) paneSession(pane worklayout.PaneID) string { return a.paneRegion().sessions[pane] }

// paneScroll is the scroll of one leaf (section 10): each leaf keeps its own
// position and whether it is following the tail, so switching back to a leaf
// finds it where it was left.
func (a *App) paneScroll(pane worklayout.PaneID) *transcriptScroll {
	if a.paneScrolls == nil {
		a.paneScrolls = map[worklayout.PaneID]*transcriptScroll{}
	}
	if scroll, ok := a.paneScrolls[pane]; ok {
		return scroll
	}
	scroll := newTranscriptScroll()
	a.paneScrolls[pane] = scroll
	return scroll
}

// activePaneScroll is the scroll the window's own readers move: the find bar
// addresses the leaf on screen.
func (a *App) activePaneScroll() *transcriptScroll { return a.paneScroll(a.paneRegion().active) }

// paneTranscript is the projection cache of one leaf. The rows belong to the
// leaf, not to the window: moving the focus between two conversations keeps
// both projections instead of evicting one to build the other (section 9).
func (a *App) paneTranscript(pane worklayout.PaneID) *transcriptCache {
	if a.paneTranscripts == nil {
		a.paneTranscripts = map[worklayout.PaneID]*transcriptCache{}
	}
	cache := a.paneTranscripts[pane]
	if cache == nil {
		cache = &transcriptCache{}
		a.paneTranscripts[pane] = cache
	}
	return cache
}

// activePaneTranscript is the cache of the leaf on screen, which the find bar
// and the delta patch address.
func (a *App) activePaneTranscript() *transcriptCache {
	return a.paneTranscript(a.paneRegion().active)
}

// paneFrame is what one leaf renders with: the conversation on screen, the
// projection cache and the scroll that belong to the leaf, and the width its
// own rect lays it out in. The view runs once per leaf activation, so its
// bindings capture the frame instead of reading the window's shared state: two
// leaves never measure each other's text nor scroll each other's transcript.
type paneFrame struct {
	session string
	cache   *transcriptCache
	scroll  *transcriptScroll
	width   float32
}

// livePaneFrame is the frame of the leaf that draws the live conversation: the
// window's selected conversation, the leaf's own cache and scroll, and the
// width of the leaf's rect.
func (a *App) livePaneFrame(pane worklayout.PaneID, width float32) paneFrame {
	return paneFrame{
		session: a.sessionID,
		cache:   a.paneTranscript(pane),
		scroll:  a.paneScroll(pane),
		width:   width,
	}
}

// paneShows makes a leaf show a conversation: the leaf takes the conversation's
// own remembered scroll instead of keeping the one it had, and the rows it
// projected for the last conversation go with it. The conversation it leaves
// keeps the reading position that leaf held (section 10).
func (a *App) paneShows(pane worklayout.PaneID, session string) {
	region := a.paneRegion()
	shown, ok := region.sessions[pane]
	if ok && shown == session {
		return
	}
	if ok {
		if scroll, exists := a.paneScrolls[pane]; exists {
			a.rememberSessionScroll(shown, scroll)
		}
	}
	region.sessions[pane] = session
	if a.paneScrolls == nil {
		a.paneScrolls = map[worklayout.PaneID]*transcriptScroll{}
	}
	a.paneScrolls[pane] = a.sessionScroll(session)
	delete(a.paneTranscripts, pane)
}

// rememberSessionScroll keeps the reading position a conversation was left at,
// merging it into whatever view state the conversation already carries, so
// closing, leaving or switching projects never loses where the user was
// reading (section 10).
func (a *App) rememberSessionScroll(session string, scroll *transcriptScroll) {
	if session == "" || scroll == nil {
		return
	}
	if a.sessionStates == nil {
		a.sessionStates = make(map[string]sessionViewState)
	}
	view := a.sessionStates[session]
	view.Messages = scroll
	a.sessionStates[session] = view
}

// sessionScroll is the position a conversation was left at, or a fresh scroll
// for one that has not been shown yet.
func (a *App) sessionScroll(session string) *transcriptScroll {
	if state, ok := a.sessionStates[session]; ok && state.Messages != nil {
		return state.Messages
	}
	return newTranscriptScroll()
}

// reconcilePaneProjections aligns the leaf-owned scrolls and projection caches
// with a region that was just installed (a project switch or an undo): a leaf
// that keeps its conversation keeps its own state, a leaf whose conversation
// changed takes that conversation's remembered scroll and drops the rows it
// projected for the old one, and a leaf the region no longer holds loses both.
// Every conversation that leaves a leaf takes its reading position into the
// session state, so coming back to it finds the same place (section 10).
func (a *App) reconcilePaneProjections(previous *workspaceRegion) {
	region := a.panes
	if region == nil {
		a.paneScrolls, a.paneTranscripts = nil, nil
		return
	}
	if previous != nil {
		for pane, was := range previous.sessions {
			if now, ok := region.sessions[pane]; ok && now == was {
				continue
			}
			if scroll, ok := a.paneScrolls[pane]; ok {
				a.rememberSessionScroll(was, scroll)
			}
		}
	}
	for pane := range a.paneScrolls {
		if _, ok := region.sessions[pane]; !ok {
			delete(a.paneScrolls, pane)
		}
	}
	for pane := range a.paneTranscripts {
		if _, ok := region.sessions[pane]; !ok {
			delete(a.paneTranscripts, pane)
		}
	}
	if a.paneScrolls == nil {
		a.paneScrolls = map[worklayout.PaneID]*transcriptScroll{}
	}
	for pane, session := range region.sessions {
		if previous != nil {
			if was, ok := previous.sessions[pane]; ok && was == session {
				continue
			}
		}
		a.paneScrolls[pane] = a.sessionScroll(session)
		delete(a.paneTranscripts, pane)
	}
}

// scrollOf is the scroll showing one conversation: the layout holds one leaf
// per conversation, so the conversation's scroll is that leaf's.
func (a *App) scrollOf(session string) *transcriptScroll {
	if pane, ok := a.paneSessionLeaf(session); ok {
		return a.paneScroll(pane)
	}
	return nil
}

// retainPaneMedia replaces the images one leaf shows, so the media cache
// knows who is still using them. An empty session is the new-conversation
// canvas and releases what the leaf showed before.
func (a *App) retainPaneMedia(pane worklayout.PaneID, session string) {
	retainMedia(string(pane), messageMediaRefs(a.state.Messages[session]))
}

// messageMediaRefs lists the images a conversation's entries show: the
// attachment a user sent and the artifact a tool produced.
func messageMediaRefs(messages []contracts.Message) []string {
	var refs []string
	for _, message := range messages {
		for _, block := range message.Blocks {
			if block.Attachment != nil && block.Attachment.AssetRef != "" {
				refs = append(refs, block.Attachment.AssetRef)
			}
			if block.Artifact != nil && block.Artifact.AssetRef != "" {
				refs = append(refs, block.Artifact.AssetRef)
			}
		}
	}
	return refs
}

// paneSessionLeafID is the pane ID of a conversation's leaf, empty when no leaf
// shows it.
func (a *App) paneSessionLeafID(session string) worklayout.PaneID {
	pane, _ := a.paneSessionLeaf(session)
	return pane
}

// paneSessionLeaf reports the leaf showing session, if any. One leaf per session
// is what makes an edge drop of an open conversation a move, not a second copy
// (section 1).
func (a *App) paneSessionLeaf(session string) (worklayout.PaneID, bool) {
	if a.panes == nil {
		return "", false
	}
	for pane, shown := range a.panes.sessions {
		if shown == session {
			return pane, true
		}
	}
	return "", false
}

// sessionInPane reports whether a sidebar row's session already sits in a split
// leaf, which is when its row carries the split marker (section 5).
func (a *App) sessionInPane(session string) bool {
	if a.panes == nil || len(worklayout.Leaves(a.panes.tree)) < 2 {
		return false
	}
	_, ok := a.paneSessionLeaf(session)
	return ok
}

// rememberPaneSelection follows a selection change: the leaf that already shows
// the session becomes the active one, and the active leaf takes any session no
// leaf shows yet, so two leaves never show one conversation. The region is
// written when the change ends elsewhere (commitPaneStructure, commitPaneLayout
// and switchPaneLayout), not here: selecting a conversation also runs outside a
// window's handler, where writing the settings store would wake the window's
// bindings without one. A save asked for inside an applied snapshot is held in
// paneSavePending and flushed once the apply returns (see savePaneLayout).
func (a *App) rememberPaneSelection(session string) {
	region := a.panes
	if region == nil {
		return
	}
	if pane, ok := a.paneSessionLeaf(session); ok {
		if region.active != pane {
			region.active = pane
			a.markPaneLayout()
		}
		return
	}
	if _, isSession := region.sessions[region.active]; isSession {
		if region.sessions[region.active] == session {
			return
		}
		a.paneShows(region.active, session)
		a.markPaneLayout()
		return
	}
	// The active leaf is a terminal or workspace leaf: a selected conversation
	// goes to a conversation leaf instead of replacing the active surface.
	for _, leaf := range worklayout.Leaves(region.tree) {
		if leaf.Kind != worklayout.PaneKindSession {
			continue
		}
		if region.sessions[leaf.ID] == session {
			region.active = leaf.ID
		} else {
			a.paneShows(leaf.ID, session)
			region.active = leaf.ID
		}
		a.markPaneLayout()
		return
	}
	// No conversation leaf is left (the user closed the last one): a selected
	// conversation opens its own leaf beside the active one. The canvas is not a
	// conversation, so selecting it never opens a leaf: a layout of terminal or
	// workspace leaves keeps them however the canvas was selected (section 9).
	if session == "" {
		return
	}
	// When the column cannot fit a split, the single conversation replaces the
	// region as one undone and saved layout change: the terminal and workspace
	// leaves it replaced come back with undo rather than disappearing silently.
	if _, ok := a.splitPane(region.active, worklayout.SideRight, session); ok {
		region.active = a.paneSessionLeafID(session)
		a.markPaneLayout()
		return
	}
	a.rememberPaneLayout(region.tree)
	a.openPaneLayout(newPaneRegion(session), nil, false)
	a.savePaneLayout()
}

// splitPane puts a new conversation leaf beside target. A session that already
// has a leaf is refused: the gesture that would create a second copy is a move
// instead (sections 1 and 7).
func (a *App) splitPane(target worklayout.PaneID, side worklayout.Side, session string) (worklayout.PaneID, bool) {
	region := a.paneRegion()
	if _, exists := a.paneSessionLeaf(session); exists {
		return "", false
	}
	id := worklayout.PaneID(fmt.Sprintf("conversation-%d", region.next+1))
	tree, ok := a.paneSplit(region.tree, target, side, worklayout.Leaf{Kind: worklayout.PaneKindSession, ID: id})
	if !ok {
		return "", false
	}
	a.rememberPaneLayout(region.tree)
	region.tree = tree
	a.paneShows(id, session)
	region.next++
	region.active = id
	a.commitPaneStructure()
	return id, true
}

// roomiestPane is the leaf with the most room this frame, which is the one a
// balanced split grows from.
func (a *App) roomiestPane() worklayout.PaneID {
	rects := worklayout.Layout(a.paneRegion().tree, a.conversationArea())
	best := a.paneRegion().active
	bestWidth := 0.0
	for _, leaf := range worklayout.Leaves(a.paneRegion().tree) {
		if width := rects[leaf.ID].W; width > bestWidth {
			best, bestWidth = leaf.ID, width
		}
	}
	return best
}

// paneSplit is the tree half of a split: the new leaf beside target, refused
// when the room would fall below either kind's minimum (section 3). The kind
// decides the floor: a conversation keeps its own, a terminal leaf also keeps
// its 60 columns.
func (a *App) paneSplit(tree worklayout.Tree, target worklayout.PaneID, side worklayout.Side, leaf worklayout.Leaf) (worklayout.Tree, bool) {
	next, _, ok := worklayout.SplitAt(tree, target, side, leaf, a.paneConstraints())
	if !ok {
		return tree, false
	}
	return next, true
}

// movePane moves the source leaf beside target (section 7): the source closes
// first, so the moved conversation never appears twice. The leaf keeps its
// payload and, for a terminal or workspace leaf, its own state keyed by its
// pane ID.
func (a *App) movePane(source, target worklayout.PaneID, side worklayout.Side) bool {
	region := a.paneRegion()
	if source == target || source == "" {
		return false
	}
	leaf, ok := leafOf(region.tree, source)
	if !ok {
		return false
	}
	closed := worklayout.Close(region.tree, source)
	tree, ok := a.paneSplit(closed, target, side, leaf)
	if !ok {
		return false
	}
	a.rememberPaneLayout(region.tree)
	region.tree = tree
	a.commitPaneStructure()
	return true
}

// closePane removes one leaf (section 3): its sibling takes the freed room and
// the remaining leaves keep their places. Closing the last leaf leaves the canvas
// rather than an empty column.
func (a *App) closePane(pane worklayout.PaneID) {
	region := a.paneRegion()
	if _, ok := leafOf(region.tree, pane); !ok {
		return
	}
	closedActive := region.active == pane
	closedSession, isSession := region.sessions[pane]
	if isSession {
		// The conversation keeps where the user was reading before its leaf goes
		// (section 10): the leaf drops its scroll, the conversation remembers it.
		if scroll, ok := a.paneScrolls[pane]; ok {
			a.rememberSessionScroll(closedSession, scroll)
		}
		// The leaf stops holding its images; a picture another leaf still shows
		// stays decoded.
		releaseMedia(string(pane))
		delete(a.paneScrolls, pane)
		delete(a.paneTranscripts, pane)
	}
	// The layout the close replaces is remembered while the leaf still holds
	// its tabs: undo brings the leaf back with what it showed.
	a.rememberPaneLayout(region.tree)
	// A terminal or workspace leaf gives up its own view and state; its host
	// terminal keeps running (section 9).
	a.releaseLeafWorkspace(pane)
	region.tree = worklayout.Close(region.tree, pane)
	delete(region.sessions, pane)
	delete(region.terminals, pane)
	if len(worklayout.Leaves(region.tree)) == 0 {
		// Closing the last leaf closes the subscription only: the host
		// keeps the task, the tools and the terminal running (section 9).
		a.panes = newPaneRegion("")
		a.commitPaneStructure()
		a.selectSession("")
		return
	}
	if !closedActive {
		a.commitPaneStructure()
		return
	}
	leaves := worklayout.Leaves(region.tree)
	region.active = leaves[0].ID
	a.commitPaneStructure()
	if !isSession {
		return
	}
	if session, ok := region.sessions[region.active]; ok && session != closedSession {
		a.selectSession(session)
	}
}

// openSessionBeside puts a conversation in a new leaf beside the active one, the
// keyboard and pointer path to "open on the right" (section 11). A conversation
// that already has a leaf is focused instead, never copied.
func (a *App) openSessionBeside(session string) {
	if _, exists := a.paneSessionLeaf(session); exists {
		a.selectSession(session)
		return
	}
	region := a.paneRegion()
	if _, ok := a.splitPane(region.active, worklayout.SideRight, session); ok {
		a.selectSession(session)
	}
}

// focusPaneBy moves the focus one leaf along the region: the keyboard path
// between split conversations, which needs no pointer at all. The tools
// workspace's terminal owns its own keys while it is on screen, so these never
// fire under it (section 11).
func (a *App) focusPaneBy(delta int) {
	if a.terminalOwnsKeys() {
		return
	}
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) < 2 {
		return
	}
	active := 0
	for i, leaf := range leaves {
		if leaf.ID == a.paneRegion().active {
			active = i
			break
		}
	}
	next := leaves[(active+delta+len(leaves))%len(leaves)]
	a.activatePane(next.ID)
}

// terminalOwnsKeys reports that a terminal is on screen and holds the keyboard,
// which means the shell running in it owns Ctrl+Alt+arrow: the window's own pane
// keys stand aside (section 11).
func (a *App) terminalOwnsKeys() bool {
	if a.panes != nil {
		if leaf, ok := leafOf(a.panes.tree, a.panes.active); ok && leaf.Kind == worklayout.PaneKindTerminal {
			return true
		}
	}
	return a.fit.Right && a.rightExpanded && a.workspace.ActiveKind() == "terminal"
}

// activateLeaf focuses a leaf by what it carries: a conversation leaf selects
// its conversation, any other leaf takes the focus itself.
func (a *App) activateLeaf(pane worklayout.PaneID) {
	if session, ok := a.paneRegion().sessions[pane]; ok {
		a.selectSession(session)
		return
	}
	a.activatePane(pane)
}

// activatePane focuses one leaf (section 3): a conversation leaf selects its
// conversation, a terminal or workspace leaf just takes the focus.
func (a *App) activatePane(pane worklayout.PaneID) {
	region := a.paneRegion()
	if session, ok := region.sessions[pane]; ok {
		a.selectSession(session)
		return
	}
	if _, ok := leafOf(region.tree, pane); !ok || region.active == pane {
		return
	}
	region.active = pane
	a.markPaneLayout()
	a.savePaneLayout()
}

// conversationArea is the region's own box this frame, in its local
// coordinates: the conversation column below the window's title bar.
func (a *App) conversationArea() worklayout.Rect {
	chat := a.liveFrame().Rects[columnChat]
	return worklayout.Rect{W: chat.W, H: max(chat.H-float64(a.shellBand), 0)}
}

// paneTooNarrow reports a conversation column that cannot hold two leaves side
// by side: the region draws the active leaf alone until the window widens
// again (section 12).
func (a *App) paneTooNarrow(tree worklayout.Tree) bool {
	return len(worklayout.Leaves(tree)) > 1 && a.conversationArea().W < 2*worklayout.SessionMinWidth
}

// paneShownTree is the tree the region draws for tree: the whole tree, or the
// active leaf alone when the column is too narrow for two leaves (section 12).
// The tree itself keeps every leaf, so widening the window brings the split
// back exactly where the user left it. The view, the settled geometry of a seam
// preview and a tab dragged in from another workspace all read this one rule.
func (a *App) paneShownTree(tree worklayout.Tree) worklayout.Tree {
	if tree == nil || !a.paneTooNarrow(tree) {
		return tree
	}
	region := a.paneRegion()
	kind := worklayout.PaneKindSession
	if leaf, ok := leafOf(tree, region.active); ok {
		kind = leaf.Kind
	}
	return &worklayout.Leaf{Kind: kind, ID: region.active}
}

// paneLeafArea is the box the region lays its leaves out in: a lone
// conversation leaf fills the conversation column edge to edge, under the
// window's title bar overlay, while any arrangement with headers starts below
// the title band (section 3). A narrow column's shown leaf counts as lone by
// the same rule (section 12).
func (a *App) paneLeafArea(tree worklayout.Tree) worklayout.Rect {
	leaves := worklayout.Leaves(tree)
	if len(leaves) == 1 && leaves[0].Kind == worklayout.PaneKindSession {
		chat := a.liveFrame().Rects[columnChat]
		return worklayout.Rect{W: chat.W, H: chat.H}
	}
	return a.conversationArea()
}

// paneDropRects is where one split box puts every leaf, in window coordinates:
// the conversation column below the window's title band, which is where the
// region's leaves draw once there are two. The drop zone, the split minimum
// check and the preview all measure in this box, so a top or bottom preview on
// a lone leaf lands on the seam the split will draw (sections 3 and 6). While
// a lone leaf is still drawn edge to edge, its drop box is this split box.
func (a *App) paneDropRects(tree worklayout.Tree) map[worklayout.PaneID]worklayout.Rect {
	chat := a.liveFrame().Rects[columnChat]
	local := worklayout.Layout(tree, a.conversationArea())
	rects := make(map[worklayout.PaneID]worklayout.Rect, len(local))
	for id, rect := range local {
		rects[id] = worklayout.Rect{
			X: chat.X + rect.X, Y: chat.Y + float64(a.shellBand) + rect.Y, W: rect.W, H: rect.H,
		}
	}
	return rects
}

// paneConstraints are the split rules the region resolves against: the documented
// minimums inside its own area, and the measured terminal cell width so a
// terminal leaf keeps its 60 columns (section 3). The cell width stays 0 until a
// view has measured it; then the terminal's own 360 point floor applies.
func (a *App) paneConstraints() worklayout.Constraints {
	constraints := worklayout.DefaultConstraints()
	constraints.Area = a.conversationArea()
	constraints.CellWidth = a.terminalCellWidth
	return constraints
}

// paneOrigin is where a leaf's own box starts: below the window's title bar when
// the region draws a header per leaf, at the top edge when it is a lone
// conversation that keeps today's single-pane frame (section 3).
func (a *App) paneOrigin(header bool) float32 {
	if header {
		return a.shellBand
	}
	return 0
}

// workspaceRegionView draws the region's leaves (docs/workspace-split.md
// sections 2, 3 and 5): conversations, terminals and workspace leaves. A lone
// conversation leaf keeps today's conversation, edge to edge below the window's
// title bar, which is the section 3 regression baseline; two leaves get a
// header each and one seam between them.
func (a *App) workspaceRegionView(band float32) {
	region := a.paneRegion()
	a.measureTerminalCell()
	tree := region.tree
	// A column too narrow for two leaves shows the active one alone (section
	// 12). The tree keeps both, so widening the window brings the split back
	// exactly where the user left it.
	degraded := a.paneTooNarrow(tree)
	if degraded {
		tree = a.paneShownTree(tree)
	}
	leaves := worklayout.Leaves(tree)
	// One conversation leaf keeps today's conversation, edge to edge below the
	// title bar, with no header and no seam (section 3 regression baseline); two
	// leaves get a header each and one seam. A lone terminal or workspace leaf
	// keeps its header: it has no conversation to show without one.
	lone := len(leaves) == 1 && leaves[0].Kind == worklayout.PaneKindSession
	revision := a.paneRevision()
	origin := a.paneOrigin(!lone)
	// The region paints and lays out from the live tree: a conversation seam
	// drag previews a new ratio every frame (section 4), so the geometry the
	// leaves and the painter read is the region's current tree, not the tree
	// this view was made with. A degraded single leaf stays the only leaf.
	liveTree := func() worklayout.Tree {
		revision.Get()
		if degraded || a.panes == nil || a.panes.tree == nil {
			return tree
		}
		return a.panes.tree
	}
	area := func() worklayout.Rect {
		revision.Get()
		a.shellRevisionSignal().Get()
		return a.paneLeafArea(liveTree())
	}
	// The region lays its leaves out once per revision this view sees: the
	// leaf styles and the preview painter ask for their rects several times a
	// frame, and laying the whole tree out each time grows with the square of
	// the leaves. The cache lives as long as this view, which is remade when
	// the shell or the region's revision changes.
	var cachedRects map[worklayout.PaneID]worklayout.Rect
	var cachedRevision, cachedShellRevision uint64
	rects := func() map[worklayout.PaneID]worklayout.Rect {
		rev, shell := revision.Get(), a.shellRevisionSignal().Get()
		if cachedRects == nil || rev != cachedRevision || shell != cachedShellRevision {
			cachedRects, cachedRevision, cachedShellRevision = worklayout.Layout(liveTree(), area()), rev, shell
		}
		return cachedRects
	}
	// dropRects is where the leaves sit once the region is split: the
	// conversation column below the window's title band, in window
	// coordinates. Zone boundaries, the split minimum check and the preview
	// all measure in this box, so a top or bottom preview on a lone leaf lands
	// on the seam the split will draw (sections 3 and 6).
	var cachedDropRects map[worklayout.PaneID]worklayout.Rect
	var cachedDropRevision, cachedDropShellRevision uint64
	dropRects := func() map[worklayout.PaneID]worklayout.Rect {
		rev, shell := revision.Get(), a.shellRevisionSignal().Get()
		if cachedDropRects == nil || rev != cachedDropRevision || shell != cachedDropShellRevision {
			cachedDropRects, cachedDropRevision, cachedDropShellRevision = a.paneDropRects(liveTree()), rev, shell
		}
		return cachedDropRects
	}
	box := ui.Box().Key("conversation-panes").Style(
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
	)
	hovered := a.paneSeamHover()
	box.DrawOver(func(p *ui.Painter, bounds ui.Rect) {
		// One rule for the region's coordinates (docs/workspace-split.md
		// section 2): the leaves, seams, anchors and hit targets are laid out
		// in the box's own coordinates, while the painter draws in window
		// coordinates. Every mark the painter draws from local geometry is
		// shifted once by the box's window origin, here; the drop preview is
		// the exception, because paneDropRects already returns window boxes.
		at := ui.Point{X: bounds.X, Y: bounds.Y}
		if !lone {
			current := liveTree()
			a.paintPaneSeams(p, area(), current, origin, at)
			a.paintPaneSeamHandles(p, area(), current, origin, hovered.Peek(), at)
		}
		a.paintPaneDrop(p, dropRects())
	})
	box.Children(func() {
		for _, leaf := range leaves {
			a.paneLeafView(leaf, rects, dropRects, band, origin, !lone)
		}
		if !lone {
			for _, seam := range worklayout.Seams(tree, area()) {
				a.sessionPaneSeamHandle(seam.Path, area, origin, hovered)
			}
		}
	})
	ui.Effect(func() {
		revision.Get()
		hovered.Get()
		box.Repaint()
	})
}

// paneLeafState is what decides how one leaf draws: whether it holds the focus,
// which conversation it shows, and whether that conversation is still there. It
// is comparable, so the leaf only builds its content again when one of these
// actually changed. The conversation's metadata is followed by its header and
// its summary instead (section 5), so renaming a conversation or changing its
// activity never rebuilds the conversation below them.
type paneLeafState struct {
	live    bool
	session string
	present bool
}

// paneLeafStateOf reads one leaf's state. A leaf whose conversation was deleted
// or archived (present false) keeps its place in the layout and draws the
// placeholder instead (section 9). A leaf that holds the focus keeps drawing
// the conversation for a deleted conversation, because the view already handles
// one that is no longer in the snapshot and a canvas must keep its composer;
// an archived one does not, because there is nothing left to talk to.
func (a *App) paneLeafStateOf(pane worklayout.PaneID) paneLeafState {
	region := a.paneRegion()
	shown := region.sessions[pane]
	session, found := a.sessionByID(shown)
	archived := found && session.Archived
	return paneLeafState{
		live:    region.active == pane && !archived,
		session: shown,
		present: shown == "" || (found && !archived),
	}
}

// paneLeafView places one leaf of the region, whichever kind it carries: a
// conversation, a terminal or a workspace leaf (section 3). Only a lone
// conversation leaf drops its header (the regression baseline); a terminal or
// workspace leaf always has one.
func (a *App) paneLeafView(leaf worklayout.Leaf, rects, dropRects func() map[worklayout.PaneID]worklayout.Rect, band, origin float32, header bool) {
	switch leaf.Kind {
	case worklayout.PaneKindTerminal:
		a.terminalPaneLeaf(leaf, rects, dropRects, origin)
	case worklayout.PaneKindWorkspace:
		a.workspacePaneLeaf(leaf, rects, dropRects, origin)
	default:
		a.sessionPaneLeaf(leaf, rects, dropRects, band, origin, header)
	}
}

// paneLeafBox is one leaf's own box: the rectangle its pane was laid out in,
// clipped to the leaf, and a drop target for every payload a leaf accepts. Its
// content lays out at the settled size while a seam preview moves the box, so
// a terminal or workspace surface reflows once on release (section 4).
func (a *App) paneLeafBox(key string, leaf worklayout.Leaf, rects, dropRects func() map[worklayout.PaneID]worklayout.Rect, origin float32) (ui.Element, ui.Element, func() float32) {
	id := leaf.ID
	settled := func() worklayout.Rect { return a.settledLeafContent(id, rects()[id]) }
	width := func() float32 { return float32(settled().W) }
	box := ui.Box().Key(key+string(id)).Style(
		s.Position(s.Absolute),
		s.Left(func() float32 { return float32(rects()[id].X) }),
		s.Top(func() float32 { return origin + float32(rects()[id].Y) }),
		s.Width(func() float32 { return float32(rects()[id].W) }),
		s.Height(func() float32 { return float32(rects()[id].H) }),
		s.MinWidth(0), s.MinHeight(0), s.Overflow(s.Clip),
	)
	a.bindPaneDrop(box, leaf, dropRects)
	var content ui.Element
	box.Children(func() {
		content = ui.Box().Style(
			s.Width(width),
			s.Height(func() float32 { return float32(settled().H) }),
			s.MinWidth(0), s.MinHeight(0), s.NoShrink(true),
		)
	})
	return box, content, width
}

// sessionPaneLeaf places one conversation leaf: its header, then the conversation
// it holds. The active leaf draws the live conversation in its own rect; every
// other one draws the summary section 10 asks for instead of a second full
// transcript, so one busy leaf never costs the others their frame.
func (a *App) sessionPaneLeaf(leaf worklayout.Leaf, rects, dropRects func() map[worklayout.PaneID]worklayout.Rect, band, origin float32, header bool) {
	id := leaf.ID
	_, content, width := a.paneLeafBox("conversation-leaf:", leaf, rects, dropRects, origin)
	content.Children(func() {
		ui.DynamicOn(func() paneLeafState {
			// The focus decides which leaf draws the conversation, a
			// selection change decides which conversation the leaf holds, and
			// a metadata change can archive or delete it, which turns the leaf
			// into its placeholder.
			a.activeSessionSignal().Get()
			a.paneSessionUpdates().Get()
			return a.paneLeafStateOf(id)
		}, func(state paneLeafState) {
			session, _ := a.sessionByID(state.session)
			// A leaf holds its conversation's images for as long as it exists
			// (section 9): closing one releases only what no other leaf still
			// shows.
			shown := state.session
			if state.live {
				shown = a.sessionID
			}
			a.retainPaneMedia(id, shown)
			if header {
				a.sessionPaneHeader(leaf, state.session, state.present, width)
			}
			padding := float32(0)
			if !header {
				// A lone leaf keeps the band the window's title bar draws over.
				padding = band
			}
			ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Padding(padding, 0, 0, 0), s.MinWidth(0), s.MinHeight(0)).Children(func() {
				if state.live {
					// The active leaf draws its conversation in its own rect,
					// with its own cache and scroll: position, tail-following
					// and projected rows are the leaf's state, not the window's
					// (section 10).
					a.selectedChatView(a.livePaneFrame(id, width()))
					return
				}
				a.sessionPaneSummary(leaf, session, state.present)
			})
		})
	})
}

// paneHeaderState is what one leaf's header draws for its conversation: the
// name, branch and activity, and whether the conversation is still there. It is
// comparable, so only the header is rebuilt when a conversation is renamed,
// archived or deleted, or its activity changes (sections 5 and 9).
type paneHeaderState struct {
	title   string
	branch  string
	status  contracts.SessionStatus
	unread  bool
	present bool
}

// paneHeaderStateOf reads the header state of one conversation.
func (a *App) paneHeaderStateOf(session string, present bool) paneHeaderState {
	state := paneHeaderState{present: present}
	if row, found := a.sessionByID(session); found {
		state.title, state.branch, state.status, state.unread = row.Title, row.Branch, row.Status, row.Unread
	}
	return state
}

// paneHeaderTitle names a header's conversation from its header state.
func (a *App) paneHeaderTitle(session string, state paneHeaderState) string {
	if !state.present {
		return tr("Missing conversation")
	}
	if session == "" {
		return tr("New conversation")
	}
	return state.title
}

// sessionPaneHeader draws one leaf's header (section 5): its activity, the
// conversation's name, and the close control and drag grip that act on the leaf.
// A narrow leaf drops the branch before the name, and never drops the grip.
// The header follows its conversation's metadata on its own, so an activity
// change redraws the glyph without rebuilding the conversation below it.
func (a *App) sessionPaneHeader(leaf worklayout.Leaf, session string, present bool, width func() float32) {
	hovered := ui.NewSignal(false)
	ui.DynamicOn(func() paneHeaderState {
		a.paneSessionUpdates().Get()
		return a.paneHeaderStateOf(session, present)
	}, func(state paneHeaderState) {
		title := a.paneHeaderTitle(session, state)
		row := ui.Row().Key("pane-header:"+string(leaf.ID)).Style(
			s.Height(design.WorkspacePaneHeaderHeight), s.Width(s.Fill), s.MinWidth(0), s.NoShrink(true),
			s.Padding(0, design.WorkspacePaneHeaderPadding), s.Gap(6), s.Align(s.Center),
		)
		row.OnHover(func(in bool) { hovered.Set(in) })
		row.Children(func() {
			if state.present {
				a.sidebarStatusGlyph(contracts.Session{ID: session, Title: state.title, Branch: state.branch, Status: state.status, Unread: state.unread})
			}
			ui.Text(title).Style(
				s.Grow(1), s.MinWidth(0), s.SingleLine(true),
				s.FontSize(design.TextSize(design.TextBase)), s.FontWeight(500),
			)
			a.paneActiveMark(leaf)
			if state.present && state.branch != "" {
				ui.Row().Key("pane-branch:"+string(leaf.ID)).Style(s.MinWidth(0), s.Shrink(1), s.Gap(4), s.Align(s.Center)).Hidden(func() bool {
					return width() < design.WorkspacePaneNarrowWidth
				}).Children(func() {
					icon("git-branch", 12)
					ui.Text(state.branch).Style(s.MinWidth(0), s.SingleLine(true), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
				})
			}
			close := inlineIconButton("close", paneCloseLabel(title)).Style(s.NoShrink(true)).OnClick(func() { a.closePane(leaf.ID) })
			close.Key("pane-close:" + string(leaf.ID))
			a.paneGrip(leaf, hovered)
		})
	})
}

// paneGrip is a leaf's 6-dot drag grip: its pointer target is the documented 24pt
// minimum, and it shows for hover, a focus inside the header, a touch screen and
// while a drag is in flight, so a keyboard or a finger sees it too (section 5).
func (a *App) paneGrip(leaf worklayout.Leaf, hovered *ui.Signal[bool]) {
	hit := design.WorkspacePaneGripHit
	grip := ui.Box().Key("pane-grip:"+string(leaf.ID)).Label(paneKindGripLabel(leaf.Kind, a.paneLeafTitle(leaf))).
		Role(ui.RoleButton).Focusable().Style(
		s.Width(hit), s.Height(hit), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
		s.TextColor(a.palette.Muted), s.Radius(hit/2), s.Cursor(s.CursorGrab),
	)
	grip.Hidden(func() bool {
		if a.touchPointer() || a.paneDrop().Header {
			return false
		}
		return !hovered.Get() && !grip.FocusWithin()
	})
	grip.DragFrom(func() any {
		session := a.paneSession(leaf.ID)
		return paneDrag{kind: worklayout.PayloadPaneHeader, pane: leaf.ID, session: session}
	})
	grip.OnDragging(func(held bool) { a.paneDragHeld(held, true) })
	grip.OnDragMissed(func(ui.Point) { a.clearPaneDrop() })
	grip.Children(func() { icon("drag-handle", design.WorkspacePaneGripSize) })
}

// sessionPaneSummary is what a leaf that does not hold the active conversation
// draws (section 10): the header keeps naming it and its activity, while the
// body carries the conversation's newest words instead of a second full
// transcript. Pressing it makes the leaf active.
//
// paneSummaryState is the comparable part of a leaf's summary: which
// conversation it names and the title it currently carries. The selector reads
// only values, so a rename reaches the summary without a window context.
type paneSummaryState struct {
	session string
	title   string
}

// paneSummaryStateOf reads the summary state of one leaf.
func (a *App) paneSummaryStateOf(pane worklayout.PaneID) paneSummaryState {
	session := a.paneSession(pane)
	row, _ := a.sessionByID(session)
	return paneSummaryState{session: session, title: row.Title}
}

// A leaf whose conversation was deleted or archived (present false) draws the
// placeholder section 9 asks for: a shape that says "gone", one line of text
// naming why, and the close control that takes the leaf out of the layout.
// Its header and its naming follow the conversation's metadata on their own.
func (a *App) sessionPaneSummary(leaf worklayout.Leaf, session contracts.Session, present bool) {
	// The summary names its conversation on its own, so a rename reaches it
	// without rebuilding the rows the leaf projects.
	ui.DynamicOn(func() paneSummaryState {
		a.paneSessionUpdates().Get()
		return a.paneSummaryStateOf(leaf.ID)
	}, func(state paneSummaryState) {
		title := a.paneTitle(contracts.Session{ID: state.session, Title: state.title}, present)
		label := tr("Open conversation")
		if title != "" {
			label += " " + title
		}
		button := ui.Box().Key("pane-summary:"+string(leaf.ID)).Label(label).Role(ui.RoleButton).Focusable().
			Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center))
		button.OnClick(func() {
			if present {
				a.activatePane(leaf.ID)
			}
		})
		button.Children(func() {
			if !present {
				ui.Column().Style(s.Gap(8), s.Align(s.Center), s.Justify(s.Center), s.Padding(12, 0)).Children(func() {
					ui.Box().Style(s.TextColor(a.palette.Faint)).Children(func() {
						icon("dismiss-circle", design.WorkspacePanePlaceholderIcon)
					})
					ui.Text(tr("This conversation is gone")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
					close := inlineIconButton("close", paneCloseLabel(title)).OnClick(func() { a.closePane(leaf.ID) })
					close.Key("pane-gone-close:" + string(leaf.ID))
				})
				return
			}
			a.sessionPaneDigest(session)
			a.sessionPaneFlash(leaf.ID)
		})
	})
}

// sessionPaneFlash answers a repeated reference dropped on an inactive leaf
// (section 8): the chip is already in that leaf's draft, so the highlight
// lands on the leaf itself while its composer is out of sight. The highlight
// floats over the summary (and lets the pointer through), so appearing and
// fading never moves the words or steals the summary's press.
func (a *App) sessionPaneFlash(pane worklayout.PaneID) {
	ui.DynamicOn(func() promptReferenceFlash {
		a.promptFlashSignal().Get()
		if !a.promptFlash.onPane(pane) {
			return promptReferenceFlash{}
		}
		return a.promptFlash
	}, func(flash promptReferenceFlash) {
		if flash.markdown == "" {
			return
		}
		label := tr("Reference already added") + ": " + a.promptReferenceLabel(flash.ref)
		ui.Row().Key("pane-flash:"+string(pane)).Label(label).PassThrough(true).Style(
			s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(12), s.Justify(s.Center), s.Align(s.Center),
		).Children(func() {
			ui.Row().Style(
				s.Padding(4, 8), s.Radius(design.WorkspaceDropRadius), s.Gap(5), s.Align(s.Center),
				s.Background(design.WorkspaceDropTint(a.palette, true)),
				s.BorderWidth(design.WorkspaceShellBorder), s.BorderColor(a.palette.Accent),
			).Children(func() {
				icon(promptGlyph(flash.ref), 14)
				ui.Text(a.promptReferenceLabel(flash.ref)).Style(
					s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Accent), s.SingleLine(true),
				)
			})
		})
	})
}

// paneDigestLimit bounds the summary a leaf reads of a conversation: enough to
// tell one conversation from another, little enough to project on every frame.
const paneDigestLimit = 240

// paneDigest is the newest words of a conversation: the last entry that has
// text, which is the reply while one arrives and the prompt while none has yet.
func paneDigest(messages []contracts.Message) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if text := boundedMessagePreview(messages[i], paneDigestLimit); text != "" {
			return text
		}
	}
	return ""
}

// boundedMessagePreview folds one message's text into a preview of at most
// limit runes the way railPreviewText folds a whole string, without joining a
// large reply first: a streaming conversation only ever has its prefix read.
func boundedMessagePreview(message contracts.Message, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := make([]rune, 0, limit+1)
	space, started := false, false
	for _, block := range message.Blocks {
		if block.Kind != "text" || block.Text == "" {
			continue
		}
		// MessageText puts a blank line between the text blocks; whitespace
		// folds to one space either way.
		if started && !space {
			space = true
		}
		for _, r := range block.Text {
			if unicode.IsSpace(r) {
				space = len(runes) > 0
				continue
			}
			if space {
				runes = append(runes, ' ')
				space = false
			}
			runes = append(runes, r)
			started = true
			if len(runes) > limit {
				return strings.TrimSpace(string(runes[:limit-1])) + "…"
			}
		}
	}
	return string(runes)
}

// sessionPaneDigest draws the body of an inactive leaf: the conversation's
// newest words, and while it works, the same status line its transcript would
// show. The header above already names the conversation and draws its activity
// glyph, so the body never repeats either.
func (a *App) sessionPaneDigest(session contracts.Session) {
	column := ui.Column().Style(
		s.Width(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0),
		s.Justify(s.Center), s.Padding(0, 16), s.Gap(8),
	)
	column.Children(func() {
		ui.DynamicOn(a.workingDisplayReader(session.ID), func(status workingDisplay) {
			if !status.visible {
				return
			}
			ui.Text(status.caption).Style(
				s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted), s.SingleLine(true),
			)
		})
		ui.DynamicOn(func() string {
			a.transcriptUpdates().Get()
			return paneDigest(a.state.Messages[session.ID])
		}, func(text string) {
			if text == "" {
				ui.Text(tr("No messages yet")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Faint))
				return
			}
			ui.Text(text).Style(
				s.MaxLines(3), s.FontSize(design.TextSize(design.TextBase)),
				s.TextColor(a.palette.Muted),
			)
		})
	})
}

// paneGripLabel and paneCloseLabel name a header's controls after the
// conversation they act on, so assistive technology reads which pane's grip it
// is, and two panes never answer to one name.
func paneGripLabel(title string) string  { return tr("Move conversation") + " " + title }
func paneCloseLabel(title string) string { return tr("Close conversation") + " " + title }

// sessionOfLeaf reports the session a leaf shows, as a value the header can name.
func (a *App) sessionOfLeaf(pane worklayout.PaneID) contracts.Session {
	session, _ := a.sessionByID(a.paneSession(pane))
	return session
}

// sessionByID finds one session of the published snapshot.
func (a *App) sessionByID(id string) (contracts.Session, bool) {
	for _, session := range a.state.Sessions {
		if session.ID == id {
			return session, true
		}
	}
	return contracts.Session{}, false
}

// paneTitle names a leaf's conversation: its title, or the canvas' own name when
// the leaf holds no session yet.
func (a *App) paneTitle(session contracts.Session, present bool) string {
	if !present {
		return tr("Missing conversation")
	}
	if session.ID == "" {
		return tr("New conversation")
	}
	return session.Title
}

// activeSessionSignal is the selection the region's leaves follow; reading it
// makes a leaf rebuild when another conversation takes the focus.
func (a *App) activeSessionSignal() *ui.Signal[string] {
	if a.selectedSession == nil {
		a.selectedSession = ui.NewSignal(a.sessionID)
	}
	return a.selectedSession
}

// touchPointer reports a pointing device that cannot hover, where a hover-only
// affordance would never appear. The shell captures the preferences when it is
// made, so a grip's hidden binding never needs a window context to read them.
func (a *App) touchPointer() bool {
	return a.touchInput
}

// shiftMark moves one mark from the region's own coordinates into window
// coordinates, where the painter draws, by the box's window origin.
func shiftMark(mark ui.Rect, at ui.Point) ui.Rect {
	mark.X, mark.Y = mark.X+at.X, mark.Y+at.Y
	return mark
}

// paneSeamMarks lists the straight fills paintPaneSeams draws, in the region's
// own coordinates (the same box the region's leaves and hit targets use):
// every seam line, and the two short bars of the cross anchor at every
// crossing of two dividers (section 4). The anchor is always drawn and never
// hit - the handles come from durable capsules (worklayout.Seams) and keep
// clear of the crossing. paintPaneSeams shifts these marks into window
// coordinates before painting; the list stays pure so the geometry can be
// checked without a window.
func paneSeamMarks(tree worklayout.Tree, area worklayout.Rect, origin float32) []ui.Rect {
	width := design.WorkspaceShellBorder
	anchor := design.WorkspaceAnchorLength / 2
	top := origin
	var marks []ui.Rect
	for _, seam := range worklayout.Seams(tree, area) {
		line := seam.Line
		if line.From.X == line.To.X {
			y0, y1 := top+float32(line.From.Y), top+float32(line.To.Y)
			marks = append(marks, ui.Rect{X: float32(line.From.X) - width/2, Y: min(y0, y1), W: width, H: max(y0, y1) - min(y0, y1)})
			for _, crossing := range seam.Crossings {
				cy := top + float32(crossing)
				marks = append(marks,
					ui.Rect{X: float32(line.From.X) - anchor, Y: cy - width/2, W: 2 * anchor, H: width},
					ui.Rect{X: float32(line.From.X) - width/2, Y: cy - anchor, W: width, H: 2 * anchor},
				)
			}
			continue
		}
		x0, x1 := float32(line.From.X), float32(line.To.X)
		marks = append(marks, ui.Rect{X: min(x0, x1), Y: top + float32(line.From.Y) - width/2, W: max(x0, x1) - min(x0, x1), H: width})
		for _, crossing := range seam.Crossings {
			cx := float32(crossing)
			marks = append(marks,
				ui.Rect{X: cx - anchor, Y: top + float32(line.From.Y) - width/2, W: 2 * anchor, H: width},
				ui.Rect{X: cx - width/2, Y: top + float32(line.From.Y) - anchor, W: width, H: 2 * anchor},
			)
		}
	}
	return marks
}

// paintPaneSeams draws the seams between the region's leaves in the same
// colour and width as the shell's own (section 2), with the small cross anchor
// where two of them meet (section 4). at is the region box's window origin:
// paneSeamMarks counts from the box, the painter draws in the window.
func (a *App) paintPaneSeams(p *ui.Painter, area worklayout.Rect, tree worklayout.Tree, origin float32, at ui.Point) {
	color := design.WorkspaceSeam(a.palette)
	for _, mark := range paneSeamMarks(tree, area, origin) {
		p.Fill(shiftMark(mark, at), color, 0)
	}
}
