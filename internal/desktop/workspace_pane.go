package desktop

import (
	"fmt"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/worklayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// workspaceRegion is the workspace's own split tree (docs/workspace-split.md
// section 3): its leaves carry conversations, terminals or workspace surfaces,
// its ratios are relative, and it holds no rendering state. One leaf is today's
// single conversation; a split adds another leaf beside it.
type workspaceRegion struct {
	tree     worklayout.Tree
	viewport paneViewport
	// sessions, terminals and leafWorkspaces hold what each leaf carries, by
	// kind: a conversation ID (empty for a fresh region), a host
	// terminal ID, or nothing for a workspace leaf, whose surfaces live in its
	// own workbench state (a.leafWorkspaces).
	sessions  map[worklayout.PaneID]string
	terminals map[worklayout.PaneID]string
	active    worklayout.PaneID
	next      int
}

const (
	firstConversationPane worklayout.PaneID = "conversation-1"
	canvasPane            worklayout.PaneID = "new-conversation"
)

// The canvas is a standalone drop target. It never occupies a saved project pane.
func (a *App) visibleChatPane() worklayout.PaneID {
	if a.sessionID == "" {
		return canvasPane
	}
	return a.paneRegion().active
}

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

// paneSession returns the saved conversation ID, or an empty ID for the canvas.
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
func (a *App) activePaneScroll() *transcriptScroll { return a.paneScroll(a.visibleChatPane()) }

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
	return a.paneTranscript(a.visibleChatPane())
}

// A mounted leaf keeps its list, reading position and projection when
// selection moves. Only a split view needs a separate inactive editor.
type paneFrame struct {
	split   *worklayout.Leaf
	session string
	cache   *transcriptCache
	scroll  *transcriptScroll
	width   func() float32
}

// The title, media and transcript all belong to the same leaf.
func (a *App) livePaneFrame(pane worklayout.PaneID, width func() float32) paneFrame {
	return paneFrame{
		session: a.paneSession(pane),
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

func messageMediaRefs(messages []contracts.Message) []string {
	var refs []string
	for _, message := range messages {
		for _, block := range message.Blocks {
			if block.Attachment != nil && block.Attachment.AssetRef != "" {
				refs = append(refs, block.Attachment.AssetRef)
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

func (a *App) splitPanesVisible() bool {
	if a.sessionID == "" || a.panes == nil {
		return false
	}
	_, split := a.paneShownTree(a.panes.tree).(*worklayout.Split)
	return split
}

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
	if session == "" {
		a.clearPaneDrop()
		return
	}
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
	if _, exists := a.paneSessionLeaf(session); session == "" || exists {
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
	shown := a.visiblePanes()
	rects := worklayout.Layout(shown, a.conversationArea())
	best := a.paneRegion().active
	bestWidth := 0.0
	for _, leaf := range worklayout.Leaves(shown) {
		if width := rects[leaf.ID].W; width > bestWidth {
			best, bestWidth = leaf.ID, width
		}
	}
	return best
}

func (a *App) paneEditConstraints(tree worklayout.Tree) worklayout.Constraints {
	c := a.paneConstraints()
	if tree == a.paneRegion().tree && a.sessionID != "" {
		c.Visible = a.visiblePanes()
	}
	return c
}

// paneSplit is the tree half of a split: the new leaf beside target, refused
// when the room would fall below either kind's minimum (section 3). The kind
// decides the floor: a conversation keeps its own, a terminal leaf also keeps
// its 60 columns.
func (a *App) paneSplit(tree worklayout.Tree, target worklayout.PaneID, side worklayout.Side, leaf worklayout.Leaf) (worklayout.Tree, bool) {
	if a.sessionID == "" {
		return tree, false
	}
	next, _, ok := worklayout.SplitAt(tree, target, side, leaf, a.paneEditConstraints(tree))
	if !ok {
		return tree, false
	}
	return next, true
}

// movePane retains the source's editor, terminal or workspace by pane ID.
func (a *App) movePane(source, target worklayout.PaneID, side worklayout.Side) bool {
	region := a.paneRegion()
	tree, ok := worklayout.Move(region.tree, source, target, side, a.paneEditConstraints(region.tree))
	return ok && a.commitPaneMove(tree, worklayout.IntentMove)
}

func (a *App) commitPaneMove(tree worklayout.Tree, kind worklayout.IntentKind) bool {
	region := a.paneRegion()
	if tree == region.tree {
		return false
	}
	a.rememberPaneLayout(region.tree)
	region.tree = tree
	if kind == worklayout.IntentReorder {
		// The same split paths remain mounted, including the focused editor.
		a.markPaneLayout()
		a.savePaneLayout()
	} else {
		a.commitPaneStructure()
	}
	return true
}

// closePane removes one leaf (section 3): its sibling takes the freed room and
// the remaining leaves keep their places. Closing the last leaf leaves the canvas
// rather than an empty column.
func (a *App) closePane(pane worklayout.PaneID) {
	if state := a.leafWorkspaces[pane]; state != nil && state.HasPinnedBrowser() {
		a.notification(toastWarning, "Unpin the tabs before closing this workspace")
		return
	}
	region := a.paneRegion()
	if _, ok := leafOf(region.tree, pane); !ok {
		return
	}
	if state := a.leafWorkspaces[pane]; state != nil {
		if dirty := state.ModifiedFiles(); len(dirty) > 0 {
			state.ResolveFileClose(dirty[0], func() {
				if a.leafWorkspaces[pane] == state {
					a.closePane(pane)
				}
			})
			return
		}
	}
	if closedSession, isSession := region.sessions[pane]; isSession {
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
	leaves := worklayout.Leaves(region.tree)
	if len(leaves) == 0 {
		a.panes = newPaneRegion("")
	} else if region.active == pane {
		region.active = leaves[0].ID
	}
	a.selectPaneSession(a.sessionID)
	a.commitPaneStructure()
}

// A conversation owns the composer and send target. When a tool has focus,
// restore the selection behind it without navigating to another leaf.
func (a *App) selectPaneSession(selected string) {
	region := a.paneRegion()
	if session, ok := region.sessions[region.active]; ok {
		if session != a.sessionID && a.sessionInProject(session, a.projectID) {
			a.selectSession(session)
		}
		return
	}
	if selected != a.sessionID && a.paneSessionLeafID(selected) != "" && a.sessionInProject(selected, a.projectID) {
		active := region.active
		a.setSelectedSession(selected, false)
		region.active = active
	}
}

// openSessionBeside puts a conversation in a new leaf beside the active one, the
// keyboard and pointer path to "open on the right" (section 11). A conversation
// that already has a leaf is focused instead, never copied.
func (a *App) openSessionBeside(session string) {
	if a.sessionID == "" {
		return
	}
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
	if a.sessionID == "" || a.terminalOwnsKeys() {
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

// Each slot owns half the gutter on each side and a title above its card.
// Extending the tree at the outside keeps the first card flush with the
// column and makes equal splits produce equal content, including nested ones.
func (a *App) paneGrid(r worklayout.Rect) worklayout.Rect {
	const gap = float64(design.WorkspaceGap)
	r.X -= gap / 2
	r.Y -= gap/2 + float64(a.shellBand)
	r.W += gap
	r.H += gap + float64(a.shellBand)
	return r
}

func (a *App) conversationArea() worklayout.Rect {
	chat := a.liveFrame().Rects[columnChat]
	return a.paneGrid(worklayout.Rect{W: chat.W, H: chat.H})
}

type paneViewport struct {
	source, shown worklayout.Tree
	active        worklayout.PaneID
	limits        worklayout.Constraints
}

func (a *App) paneShownTree(tree worklayout.Tree) worklayout.Tree {
	if a.sessionID == "" {
		return &worklayout.Leaf{ID: canvasPane, Kind: worklayout.PaneKindSession}
	}
	if _, split := tree.(*worklayout.Split); !split {
		return tree
	}
	region := a.paneRegion()
	v := &region.viewport
	limits := a.paneConstraints()
	if v.source == tree && v.active == region.active && v.limits == limits {
		return v.shown
	}
	shown := worklayout.Visible(tree, region.active, v.shown, limits)
	if tree == region.tree {
		*v = paneViewport{tree, shown, region.active, limits}
	}
	return shown
}

func (a *App) visiblePanes() worklayout.Tree { return a.paneShownTree(a.paneRegion().tree) }

// Keep the tree and its handles on the centerlines of the gutters. The
// top row uses the window title bar, later rows use their own header band.
func (a *App) paneCards(tree worklayout.Tree, area worklayout.Rect) map[worklayout.PaneID]worklayout.Rect {
	rects := worklayout.Layout(tree, area)
	const gap = float64(design.WorkspaceGap)
	for id, r := range rects {
		r.X += gap / 2
		r.Y += gap/2 + float64(a.shellBand)
		r.W = max(0, r.W-gap)
		r.H = max(0, r.H-gap-float64(a.shellBand))
		rects[id] = r
	}
	return rects
}

// The drop target and the drawn leaf share the same card bounds.
func (a *App) paneDropRects(tree worklayout.Tree) map[worklayout.PaneID]worklayout.Rect {
	return a.paneCards(tree, a.paneGrid(a.liveFrame().Rects[columnChat]))
}

// paneConstraints are the split rules the region resolves against: the documented
// minimums inside its own area, and the measured terminal cell width so a
// terminal leaf keeps its 60 columns (section 3). The cell width stays 0 until a
// view has measured it; then the terminal's own 360 point floor applies.
func (a *App) paneConstraints() worklayout.Constraints {
	constraints := worklayout.DefaultConstraints()
	constraints.Area = a.conversationArea()
	constraints.CellWidth = a.terminalCellWidth
	constraints.TerminalMin = constraints.MinSize(worklayout.PaneKindTerminal)
	for _, size := range []*worklayout.Size{&constraints.SessionMin, &constraints.TerminalMin, &constraints.WorkspaceMin} {
		size.W += float64(design.WorkspaceGap)
		size.H += float64(design.WorkspaceGap) + float64(a.shellBand)
	}
	return constraints
}

func (a *App) workspaceRegionView() {
	a.measureTerminalCell()
	// Moving a seam or reordering the same slots keeps mounted editors.
	ui.DynamicOn(func() string {
		a.activeSessionSignal().Get()
		a.shellRevisionSignal().Get()
		a.paneRevision().Get()
		shown := a.visiblePanes()
		ids := []string{}
		for _, leaf := range worklayout.Leaves(shown) {
			ids = append(ids, string(leaf.ID))
		}
		slices.Sort(ids)
		for _, seam := range worklayout.Seams(shown, a.conversationArea()) {
			ids = append(ids, paneSeamKey(seam.Path))
		}
		return strings.Join(ids, "\x00")
	}, func(string) { a.paneTreeView(a.visiblePanes()) })
}

func (a *App) paneTreeView(tree worklayout.Tree) {
	leaves := worklayout.Leaves(tree)
	lone := len(leaves) == 1 && leaves[0].Kind == worklayout.PaneKindSession
	revision := a.paneRevision()
	liveTree := func() worklayout.Tree {
		revision.Get()
		a.shellRevisionSignal().Get()
		return a.visiblePanes()
	}
	area := func() worklayout.Rect {
		revision.Get()
		a.shellRevisionSignal().Get()
		return a.conversationArea()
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
			cachedRects, cachedRevision, cachedShellRevision = a.paneCards(liveTree(), area()), rev, shell
		}
		return cachedRects
	}
	// Hit testing and drop previews use window coordinates, including the first split.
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
			a.paintPaneSeamHandles(p, area(), current, hovered.Peek(), at)
		}
		a.paintPaneDrop(p, dropRects())
	})
	box.Children(func() {
		for _, leaf := range leaves {
			a.paneLeafView(leaf, rects, dropRects, !lone)
		}
		if !lone {
			for _, seam := range worklayout.Seams(tree, area()) {
				a.sessionPaneSeamHandle(seam.Path, area, hovered)
			}
		}
		a.sidebarConversationTarget()
		ui.Show(func() bool { return a.paneDropSignal().Get().Header }, func() {
			ui.Box().Style(s.Position(s.Absolute), s.Width(0), s.Height(0)).OverlayShortcut(0, ui.KeyEscape, func() { a.cancelCardDrag() })
		})
	})
	ui.Effect(func() {
		revision.Get()
		a.shellRevisionSignal().Get()
		if g := a.cardGestureSignal().Peek(); g != nil && (a.panes == nil || a.panes.tree != g.origin || g.area != a.conversationArea()) {
			a.clearCardGesture()
		}
		hovered.Get()
		box.Repaint()
	})
}

// Each visible pane renders its own transcript and composer. The selected
// pane also owns the window shortcuts and active editor.
type paneLeafState struct {
	session string
	present bool
}

// Only the selected leaf can mount the shared composer. Its draft stays
// editable while the selected session is absent from the snapshot.
func (a *App) paneLeafStateOf(pane worklayout.PaneID) paneLeafState {
	if pane == canvasPane {
		return paneLeafState{present: true}
	}
	region := a.paneRegion()
	shown := region.sessions[pane]
	session, found := a.sessionByID(shown)
	archived := found && session.Archived
	return paneLeafState{
		session: shown,
		present: shown == "" || (!archived && (found || region.active == pane && shown == a.sessionID)),
	}
}

// paneLeafView places one leaf of the region, whichever kind it carries: a
// conversation, a terminal or a workspace leaf (section 3). Only a lone
// conversation leaf drops its header (the regression baseline); a terminal or
// workspace leaf always has one.
func (a *App) paneLeafView(leaf worklayout.Leaf, rects, dropRects func() map[worklayout.PaneID]worklayout.Rect, header bool) {
	switch leaf.Kind {
	case worklayout.PaneKindTerminal:
		a.terminalPaneLeaf(leaf, rects, dropRects)
	case worklayout.PaneKindWorkspace:
		a.workspacePaneLeaf(leaf, rects, dropRects)
	default:
		a.sessionPaneLeaf(leaf, rects, dropRects, header)
	}
}

// The transcript, editor and clipping boundary must agree during a move
// between slots of different sizes.
func (a *App) shownPaneRect(id worklayout.PaneID, rects paneRects) worklayout.Rect {
	if g := a.cardGestureSignal().Get(); g != nil && g.shown[id] != nil {
		return g.shown[id].Get().Rect
	}
	return rects()[id]
}

func (a *App) paneLeafBox(key string, leaf worklayout.Leaf, rects, dropRects func() map[worklayout.PaneID]worklayout.Rect, header bool) ui.Element {
	id := leaf.ID
	band := float32(0)
	if header {
		band = a.shellBand
	}
	box := ui.Box().Key(key+string(id)).Style(
		s.Position(s.Absolute),
		s.Left(func() float32 { return float32(rects()[id].X) }),
		s.Top(func() float32 { return float32(rects()[id].Y) - band }),
		s.Width(func() float32 { return float32(a.shownPaneRect(id, rects).W) }),
		s.Height(func() float32 { return float32(a.shownPaneRect(id, rects).H) + band }),
		s.MinWidth(0), s.MinHeight(0),
	)
	a.cardMotion(box, id, func() worklayout.Rect { return rects()[id] })
	a.bindPaneDrop(box, leaf, dropRects)
	// Extend the drop surface to the middle of each gutter. At rest the
	// splitters above it still own the resize gesture.
	box.Children(func() {
		const inset = -design.WorkspaceGap / 2
		ui.Box().Style(s.Position(s.Absolute), s.Top(inset), s.Bottom(inset), s.Left(inset), s.Right(inset))
	})
	return box
}

// Lower rows enclose their header without changing body or splitter geometry.
func (a *App) paneCard(id worklayout.PaneID, rects paneRects, header, body func()) {
	active := func() bool { return a.paneIsActive(id) && a.splitPanesVisible() }
	ui.DynamicOn(func() bool { return header != nil && rects()[id].Y > 0 }, func(below bool) {
		if !below && header != nil {
			header()
		}
		card := designsystem.WorkspaceCard("pane-card:"+string(id), a.palette, a.state.Settings.Appearance.Surface, active)
		card.Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			if below {
				header()
				ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Overflow(s.Clip)).Children(body)
			} else {
				body()
			}
		})
	})
}

func (a *App) sessionPaneLeaf(leaf worklayout.Leaf, rects, dropRects func() map[worklayout.PaneID]worklayout.Rect, header bool) {
	id := leaf.ID
	width := func() float32 { return float32(a.shownPaneRect(id, rects).W) }
	content := a.paneLeafBox("conversation-leaf:", leaf, rects, dropRects, header)
	content.Children(func() {
		ui.DynamicOn(func() paneLeafState {
			a.paneRevision().Get()
			a.activeSessionSignal().Get()
			a.paneSessionUpdates().Get()
			return a.paneLeafStateOf(id)
		}, func(state paneLeafState) {
			// A leaf holds its conversation's images for as long as it exists
			// (section 9): closing one releases only what no other leaf still
			// shows.
			a.retainPaneMedia(id, state.session)
			var heading func()
			if header {
				heading = func() { a.sessionPaneHeader(leaf, state.session, state.present, dropRects) }
			}
			a.paneCard(id, rects, heading, func() {
				if !state.present {
					a.missingConversationPane(leaf.ID)
					return
				}
				view := a.livePaneFrame(id, width)
				if header {
					view.split = &leaf
				}
				a.chatView(view)
			})
		})
	})
}

// paneHeaderState is what one leaf's header draws for its conversation: the
// name and activity, and whether the conversation is still there. It is
// comparable, so only the header is rebuilt when a conversation is renamed,
// archived or deleted, or its activity changes (sections 5 and 9).
type paneHeaderState struct {
	title   string
	status  contracts.SessionStatus
	unread  bool
	present bool
}

// paneHeaderStateOf reads the header state of one conversation.
func (a *App) paneHeaderStateOf(session string, present bool) paneHeaderState {
	state := paneHeaderState{present: present}
	if row, found := a.sessionByID(session); found {
		state.title, state.status, state.unread = row.Title, row.Status, row.Unread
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

func (a *App) focusConversation(pane worklayout.PaneID) {
	if a.panes.active != pane {
		a.focusComposer = true
		a.activatePane(pane)
	} else {
		a.composer.requestFocus()
	}
}

// Observe descendants without taking the press from text selection, buttons
// or the scrollbar. Only a completed primary click promotes the pane.
func (a *App) observePaneClick(root ui.Element, leaf worklayout.Leaf) {
	var down ui.Point
	var pressed bool
	root.ObserveInput(func(e ui.InputEvent) {
		if e.Button != 0 {
			return
		}
		switch e.Kind {
		case ui.InputPointerDown:
			down = ui.Point{X: e.X, Y: e.Y}
			active := a.paneIsActive(leaf.ID)
			pressed = e.Clicks <= 1 && !active
			if active {
				a.markSessionRead(a.sessionID)
			}
		case ui.InputPointerUp:
			dx, dy := e.X-down.X, e.Y-down.Y
			if pressed && !e.Canceled && dx*dx+dy*dy <= 16 && !a.paneIsActive(leaf.ID) {
				a.focusConversation(leaf.ID)
			}
			pressed = false
		}
	})
}

func (a *App) sessionPaneHeader(leaf worklayout.Leaf, session string, present bool, rects paneRects) {
	editing := newConversationTitleEdit()
	var state paneHeaderState
	ui.DynamicOn(func() paneHeaderState {
		if !editing.open.Get() {
			a.trackCardMetadata(leaf.ID)
			state = a.paneHeaderStateOf(session, present)
		}
		return state
	}, func(state paneHeaderState) {
		a.paneHeader(leaf, a.paneHeaderTitle(session, state), state.present, rects, editing, func() {
			item := contracts.Session{ID: session, Title: state.title, Status: state.status, Unread: state.unread}
			if foldedActivity(item) == sidebarActivityNone && !state.unread {
				icon("chat-round-line", design.Controls().IconSize)
			} else {
				a.sidebarStatusGlyph(item)
			}
		})
	})
}

type paneRects func() map[worklayout.PaneID]worklayout.Rect

func (a *App) paneHeader(leaf worklayout.Leaf, title string, present bool, rects paneRects, editing *conversationTitleEdit, status func()) {
	bar := ui.Current().TitleBar()
	row := ui.Row().Key("pane-header:"+string(leaf.ID)).Style(
		s.Height(a.shellBand), s.Width(s.Fill), s.MinWidth(0), s.NoShrink(true), s.Align(s.Center),
		s.Dynamic(func() s.Attr {
			b := bar.Get()
			var left, right float32
			if g := a.cardGestureSignal().Get(); g != nil && g.shown[leaf.ID] != nil {
				pos := g.shown[leaf.ID].Get()
				left, right = pos.left, pos.right
			} else {
				left, right = a.paneHeaderInsets(b, rects()[leaf.ID])
			}
			return s.Padding(titlebarTopPadding(b), right+design.WorkspacePaneHeaderPadding, 0, left+design.WorkspacePaneHeaderPadding)
		}),
	)
	row.Children(func() {
		label := paneKindGripLabel(leaf.Kind, title)
		if leaf.Kind == worklayout.PaneKindSession {
			label = tr("Open conversation") + " " + title
		}
		session := ""
		if leaf.Kind == worklayout.PaneKindSession && present {
			session = a.paneSession(leaf.ID)
		}
		a.editableConversationTitle(session, editing, func(restore bool) {
			ui.Row().Style(
				s.When(func() bool { return !a.paneIsActive(leaf.ID) }, s.TextColor(a.palette.Muted)),
				s.Hover(s.TextColor(a.palette.Text)), s.Shrink(1), s.MinWidth(0), s.Height(s.Fill),
				s.Align(s.Center), s.Gap(4), s.Overflow(s.Clip),
			).Children(func() {
				if present && status != nil {
					slot := ui.Box().Style(s.Width(design.WorkspacePaneGripHit), s.Height(design.WorkspacePaneGripHit), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
					if leaf.Kind == worklayout.PaneKindSession {
						slot.Label(paneKindGripLabel(leaf.Kind, title))
					}
					slot.Children(status)
				}
				ui.Text(title).Style(conversationTitleStyle(), s.Shrink(1)).TooltipTruncated()
				if present {
					button := ui.Box().Key("pane-title:"+string(leaf.ID)).Label(label).Role(ui.RoleButton).Focusable().Style(
						s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0), s.Cursor(s.CursorGrab))
					button.Checked(func() bool { return a.paneIsActive(leaf.ID) })
					if leaf.Kind == worklayout.PaneKindSession {
						button.Description(tr("Rename session"))
					}
					if restore {
						button.AutoFocus()
					}
					a.bindCardDrag(button, leaf, title, func(x float32) {
						if leaf.Kind != worklayout.PaneKindSession {
							a.activatePane(leaf.ID)
							return
						}
						if session == "" || x >= 0 && x < design.WorkspacePaneGripHit {
							a.focusConversation(leaf.ID)
							return
						}
						if !a.paneIsActive(leaf.ID) {
							a.activatePane(leaf.ID)
						}
						if x >= 0 {
							x = max(0, x-design.WorkspacePaneGripHit-4)
						}
						editing.start(x)
					})
				}
			})
		})
		ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
			ui.Show(func() bool { return rects()[leaf.ID].Y <= float64(a.shellBand) }, func() {
				ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).DragWindow()
			})
		})
		iconButton("close", paneKindCloseLabel(leaf.Kind, title)).Key("pane-close:" + string(leaf.ID)).Style(s.NoShrink(true)).OnClick(func() { a.closePane(leaf.ID) })
	})
}

func (a *App) missingConversationPane(id worklayout.PaneID) {
	title := tr("Missing conversation")
	ui.Column().Label(tr("Open conversation")+" "+title).Style(s.Grow(1), s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Justify(s.Center), s.Padding(12, 0)).Children(func() {
		ui.Box().Style(s.TextColor(a.palette.Faint)).Children(func() {
			icon("dismiss-circle", design.WorkspacePanePlaceholderIcon)
		})
		ui.Text(tr("This conversation is gone")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
		close := inlineIconButton("close", paneCloseLabel(title)).OnClick(func() { a.closePane(id) })
		close.Key("pane-gone-close:" + string(id))
	})
}

func (a *App) inactivePaneComposer(view paneFrame) {
	leaf := *view.split
	type composerMetadata struct{ title, model, reasoning string }
	ui.DynamicOn(func() composerMetadata {
		a.paneSessionUpdates().Get()
		current := a.sessionOfLeaf(leaf.ID)
		return composerMetadata{current.Title, current.ModelID, current.ReasoningLevel}
	}, func(composerMetadata) { a.splitComposer(leaf, view) })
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
