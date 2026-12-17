package desktop

import (
	"fmt"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/worklayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// sessionPaneRegion is the conversation column's own split tree
// (docs/workspace-split.md section 3): its leaves carry the sessions, its ratios
// are relative, and it holds no rendering state. One leaf is today's single
// conversation; a split adds a second one beside it.
type sessionPaneRegion struct {
	tree     worklayout.Tree
	sessions map[worklayout.PaneID]string
	active   worklayout.PaneID
	next     int
}

const firstConversationPane worklayout.PaneID = "conversation-1"

func newPaneRegion(session string) *sessionPaneRegion {
	region := &sessionPaneRegion{sessions: map[worklayout.PaneID]string{}, next: 1}
	region.tree = &worklayout.Leaf{Kind: worklayout.PaneKindSession, ID: firstConversationPane}
	region.sessions[firstConversationPane], region.active = session, firstConversationPane
	return region
}

// paneRegion returns the conversation region, opened on the selected session.
// Nothing is created until the conversation column draws a split leaf.
func (a *App) paneRegion() *sessionPaneRegion {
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
// leaf shows yet, so two leaves never show one conversation.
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
	if region.sessions[region.active] == session {
		return
	}
	region.sessions[region.active] = session
	a.markPaneLayout()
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
	tree, ok := a.paneSplit(region.tree, target, side, id)
	if !ok {
		return "", false
	}
	a.rememberPaneLayout(region.tree)
	region.tree, region.sessions[id] = tree, session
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

// paneSplit is the tree half of a split: the new leaf beside target, refused when
// the room would fall below a conversation leaf's minimum (section 3).
func (a *App) paneSplit(tree worklayout.Tree, target worklayout.PaneID, side worklayout.Side, id worklayout.PaneID) (worklayout.Tree, bool) {
	next, _, ok := worklayout.SplitAt(tree, target, side, worklayout.Leaf{Kind: worklayout.PaneKindSession, ID: id}, a.paneConstraints())
	if !ok {
		return tree, false
	}
	return next, true
}

// movePane moves the source leaf's conversation beside target (section 7): the
// source closes first, so the moved conversation never appears twice.
func (a *App) movePane(source, target worklayout.PaneID, side worklayout.Side) bool {
	region := a.paneRegion()
	if source == target || source == "" {
		return false
	}
	if _, ok := region.sessions[source]; !ok {
		return false
	}
	closed := worklayout.Close(region.tree, source)
	tree, ok := a.paneSplit(closed, target, side, source)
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
	if _, ok := region.sessions[pane]; !ok {
		return
	}
	closedActive := region.active == pane
	closedSession := region.sessions[pane]
	// The leaf stops holding its images; a picture another leaf still shows
	// stays decoded, and the conversation's own scroll state goes with it.
	releaseMedia(string(pane))
	delete(a.paneScrolls, pane)
	a.rememberPaneLayout(region.tree)
	region.tree = worklayout.Close(region.tree, pane)
	delete(region.sessions, pane)
	if len(region.sessions) == 0 {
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
	if session := region.sessions[region.active]; session != closedSession {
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

// terminalOwnsKeys reports that the tools workspace is showing a terminal,
// which means the keyboard belongs to the shell running in it: Ctrl+Alt+arrow
// would be swallowed before the leaf could switch, so the window's own pane
// keys stand aside.
func (a *App) terminalOwnsKeys() bool {
	return a.fit.Right && a.rightExpanded && a.workspace.ActiveKind() == "terminal"
}

// activatePane focuses one leaf's conversation, which is what makes it the active
// leaf (section 3).
func (a *App) activatePane(pane worklayout.PaneID) {
	session, ok := a.paneRegion().sessions[pane]
	if !ok {
		return
	}
	a.selectSession(session)
}

// conversationArea is the region's own box this frame, in its local
// coordinates: the conversation column below the window's title bar.
func (a *App) conversationArea() worklayout.Rect {
	chat := a.liveFrame().Rects[columnChat]
	return worklayout.Rect{W: chat.W, H: max(chat.H-float64(a.shellBand), 0)}
}

// paneConstraints are the split rules the region resolves against: the documented
// conversation minimum inside its own area.
func (a *App) paneConstraints() worklayout.Constraints {
	constraints := worklayout.DefaultConstraints()
	constraints.Area = a.conversationArea()
	return constraints
}

// paneWindowRect is a leaf's box in window coordinates, where the drop resolver
// reads the pointer: the region lays leaves out locally, below the title bar when
// it draws headers.
func (a *App) paneWindowRect(rect worklayout.Rect, origin float32) worklayout.Rect {
	chat := a.liveFrame().Rects[columnChat]
	return worklayout.Rect{X: chat.X + rect.X, Y: chat.Y + float64(origin) + rect.Y, W: rect.W, H: rect.H}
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

// sessionPaneRegionView draws the conversation column (docs/workspace-split.md
// sections 2, 3 and 5). A lone leaf keeps today's conversation, edge to edge
// below the window's title bar, which is the section 3 regression baseline;
// two leaves get a header each and one seam between them.
func (a *App) sessionPaneRegionView(band float32) {
	region := a.paneRegion()
	tree := region.tree
	// A conversation column too narrow for two leaves shows the active one
	// alone (section 12). The tree keeps both, so widening the window brings
	// the split back exactly where the user left it.
	if len(worklayout.Leaves(tree)) > 1 && a.conversationArea().W < 2*worklayout.SessionMinWidth {
		tree = &worklayout.Leaf{Kind: worklayout.PaneKindSession, ID: region.active}
	}
	leaves := worklayout.Leaves(tree)
	// One leaf keeps today's conversation, edge to edge below the title bar,
	// with no header and no seam; two leaves get a header each and one seam.
	lone := len(leaves) < 2
	revision := a.paneRevision()
	origin := a.paneOrigin(!lone)
	area := func() worklayout.Rect {
		revision.Get()
		chat := a.liveFrame().Rects[columnChat]
		height := chat.H
		if !lone {
			height = max(chat.H-float64(origin), 0)
		}
		return worklayout.Rect{W: chat.W, H: height}
	}
	rects := func() map[worklayout.PaneID]worklayout.Rect {
		return worklayout.Layout(tree, area())
	}
	box := ui.Box().Key("conversation-panes").Style(
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
	)
	hovered := a.paneSeamHover()
	box.DrawOver(func(p *ui.Painter, _ ui.Rect) {
		if !lone {
			a.paintPaneSeams(p, area(), tree, origin)
			a.paintPaneSeamHandles(p, area(), tree, origin, hovered.Peek())
		}
		a.paintPaneDrop(p, rects(), origin)
	})
	box.Children(func() {
		for _, leaf := range leaves {
			a.sessionPaneLeaf(leaf, rects, band, origin, !lone)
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

// sessionPaneLeaf places one conversation leaf: its header, then the conversation
// it holds. The active leaf draws the live conversation; every other one draws
// the summary section 10 asks for instead of a second full transcript.
func (a *App) sessionPaneLeaf(leaf worklayout.Leaf, rects func() map[worklayout.PaneID]worklayout.Rect, band, origin float32, header bool) {
	shown := a.paneSession(leaf.ID)
	session, found := a.sessionByID(shown)
	// A leaf holds either a conversation or the new-conversation canvas, which
	// is a conversation too. A conversation that was deleted or archived
	// leaves its leaf in place (section 9): the leaf shows a placeholder and a
	// close control instead of reflowing the layout around an empty hole.
	//
	// The active leaf keeps drawing the conversation view for a deleted
	// conversation: the view already handles a conversation that is no longer
	// in the snapshot, and a canvas must keep its composer. An archived one
	// does not: its leaf is the placeholder, because there is nothing left to
	// talk to.
	canvas := shown == ""
	archived := found && session.Archived
	present := canvas || (found && !archived)
	id := leaf.ID
	box := ui.Box().Key("conversation-leaf:"+string(id)).Style(
		s.Position(s.Absolute),
		s.Left(func() float32 { return float32(rects()[id].X) }),
		s.Top(func() float32 { return origin + float32(rects()[id].Y) }),
		s.Width(func() float32 { return float32(rects()[id].W) }),
		s.Height(func() float32 { return float32(rects()[id].H) }),
		s.MinWidth(0), s.MinHeight(0), s.Overflow(s.Clip),
	)
	a.bindPaneDrop(box, leaf, rects, origin)
	// A leaf holds its conversation's images for as long as it exists
	// (section 9): closing one releases only what no other leaf still shows.
	a.retainPaneMedia(id, a.paneSession(id))
	box.Children(func() {
		if header {
			a.sessionPaneHeader(leaf, session, present, func() float32 { return float32(rects()[id].W) })
		}
		padding := float32(0)
		if !header {
			// A lone leaf keeps the band the window's title bar draws over.
			padding = band
		}
		ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Padding(padding, 0, 0, 0), s.MinWidth(0), s.MinHeight(0)).Children(func() {
			ui.DynamicOn(func() string {
				a.activeSessionSignal().Get()
				return a.sessionID
			}, func(active string) {
				if active == shown && !archived {
					// The active leaf draws its conversation with its own
					// scroll: position and tail-following are the leaf's
					// state, not the window's (section 10).
					a.messages = a.paneScroll(id)
					a.selectedChatView()
					return
				}
				a.sessionPaneSummary(leaf, session, present)
			})
		})
	})
}

// sessionPaneHeader draws one leaf's header (section 5): its activity, the
// conversation's name, and the close control and drag grip that act on the leaf.
// A narrow leaf drops the branch before the name, and never drops the grip.
func (a *App) sessionPaneHeader(leaf worklayout.Leaf, session contracts.Session, present bool, width func() float32) {
	hovered := ui.NewSignal(false)
	row := ui.Row().Key("pane-header:"+string(leaf.ID)).Style(
		s.Height(design.WorkspacePaneHeaderHeight), s.Width(s.Fill), s.MinWidth(0), s.NoShrink(true),
		s.Padding(0, design.WorkspacePaneHeaderPadding), s.Gap(6), s.Align(s.Center),
	)
	row.OnHover(func(in bool) { hovered.Set(in) })
	row.Children(func() {
		if present {
			a.sidebarStatusGlyph(session)
		}
		ui.Text(a.paneTitle(session, present)).Style(
			s.Grow(1), s.MinWidth(0), s.SingleLine(true),
			s.FontSize(design.TextSize(design.TextBase)), s.FontWeight(500),
		)
		if present && session.Branch != "" {
			ui.Row().Key("pane-branch:"+string(leaf.ID)).Style(s.MinWidth(0), s.Shrink(1), s.Gap(4), s.Align(s.Center)).Hidden(func() bool {
				return width() < design.WorkspacePaneNarrowWidth
			}).Children(func() {
				icon("git-branch", 12)
				ui.Text(session.Branch).Style(s.MinWidth(0), s.SingleLine(true), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			})
		}
		close := inlineIconButton("close", paneCloseLabel(a.paneTitle(session, present))).Style(s.NoShrink(true)).OnClick(func() { a.closePane(leaf.ID) })
		close.Key("pane-close:" + string(leaf.ID))
		a.paneGrip(leaf, hovered)
	})
}

// paneGrip is a leaf's 6-dot drag grip: its pointer target is the documented 24pt
// minimum, and it shows for hover, a focus inside the header, a touch screen and
// while a drag is in flight, so a keyboard or a finger sees it too (section 5).
func (a *App) paneGrip(leaf worklayout.Leaf, hovered *ui.Signal[bool]) {
	hit := design.WorkspacePaneGripHit
	grip := ui.Box().Key("pane-grip:"+string(leaf.ID)).Label(paneGripLabel(a.paneTitle(a.sessionOfLeaf(leaf.ID), true))).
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
// body stays a summary instead of a second full transcript. Pressing it makes
// the leaf active.
//
// A leaf whose conversation was deleted or archived (present false) draws the
// placeholder section 9 asks for: a shape that says "gone", one line of text
// naming why, and the close control that takes the leaf out of the layout.
func (a *App) sessionPaneSummary(leaf worklayout.Leaf, session contracts.Session, present bool) {
	title := a.paneTitle(session, present)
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
		ui.Column().Style(s.Gap(8), s.Align(s.Center), s.Justify(s.Center), s.Padding(12, 0)).Children(func() {
			if present {
				ui.Box().Style(s.TextColor(a.palette.Faint)).Children(func() {
					icon("chat-round-line", design.WorkspacePanePlaceholderIcon)
				})
				return
			}
			ui.Box().Style(s.TextColor(a.palette.Faint)).Children(func() {
				icon("dismiss-circle", design.WorkspacePanePlaceholderIcon)
			})
			ui.Text(tr("This conversation is gone")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			close := inlineIconButton("close", paneCloseLabel(title)).OnClick(func() { a.closePane(leaf.ID) })
			close.Key("pane-gone-close:" + string(leaf.ID))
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
// affordance would never appear.
func (a *App) touchPointer() bool {
	preferences := ui.Current().Preferences()
	return preferences.Pointer == ui.PointerCoarse || preferences.NoHover
}

// paintPaneSeams draws the seam between the region's leaves in the same colour
// and width as the shell's own (section 2).
func (a *App) paintPaneSeams(p *ui.Painter, area worklayout.Rect, tree worklayout.Tree, origin float32) {
	color := design.WorkspaceSeam(a.palette)
	width := design.WorkspaceShellBorder
	top := origin
	for _, seam := range worklayout.Seams(tree, area) {
		line := seam.Line
		if line.From.X == line.To.X {
			y0, y1 := top+float32(line.From.Y), top+float32(line.To.Y)
			p.Fill(ui.Rect{X: float32(line.From.X) - width/2, Y: min(y0, y1), W: width, H: max(y0, y1) - min(y0, y1)}, color, 0)
			continue
		}
		x0, x1 := float32(line.From.X), float32(line.To.X)
		p.Fill(ui.Rect{X: min(x0, x1), Y: top + float32(line.From.Y) - width/2, W: max(x0, x1) - min(x0, x1), H: width}, color, 0)
	}
}
