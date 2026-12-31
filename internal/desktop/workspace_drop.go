package desktop

import (
	"strings"
	"time"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/workbench"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// Card gestures and external drags resolve the same payload and drop zones.
type paneDrag struct {
	kind    worklayout.PayloadKind
	pane    worklayout.PaneID
	session string
	path    string
	others  []string
	quote   workbench.QuoteDrag
	label   string
	// terminal is the host terminal a PayloadTerminal carries: the drop makes
	// (or moves) the leaf showing it.
	terminal string
	// tab is the workspace surface a PayloadWorkspace carries: the new leaf's
	// own workbench moves it out of the workspace named by tabHost.
	tab workbench.TabRef
	// tabHost names the workspace state the dragged tab came from ("" is the
	// right-column workspace).
	tabHost string
}

// payload is the resolver's view of the drag: an opened conversation reports the
// leaf it already sits in, which is what turns an edge drop into a move.
func (d paneDrag) payload() worklayout.Payload {
	return worklayout.Payload{Kind: d.kind, Pane: d.pane, Open: d.pane != ""}
}

// reference is the chip a center drop would insert. Message entries wait for a
// message kind in contracts, so they answer false and their center drop is
// disabled rather than inserted as something else.
func (d paneDrag) reference() (contracts.PromptReference, bool) {
	switch d.kind {
	case worklayout.PayloadSession, worklayout.PayloadPaneHeader:
		if d.session == "" {
			return contracts.PromptReference{}, false
		}
		return contracts.PromptReference{Kind: "session", ID: d.session, Label: d.label}, true
	case worklayout.PayloadFile:
		if d.path == "" {
			return contracts.PromptReference{}, false
		}
		return contracts.PromptReference{Kind: "file", ID: d.path, Label: d.label}, true
	}
	return contracts.PromptReference{}, false
}

// filePaneDrag is a workspace file row, which the workbench already drags as a
// value of its own type: the conversation leaf takes it as the same file
// reference the center zone names.
func filePaneDrag(file workbench.FileDrag) paneDrag {
	label := file.Path
	if label == "" {
		label = file.ID
	}
	return paneDrag{kind: worklayout.PayloadFile, path: file.Path, label: label, others: file.Others}
}

// terminalPaneDrag is a workspace terminal tab or its entry point: it can only
// become a terminal leaf, never a reference.
func terminalPaneDrag(terminal, label string) paneDrag {
	return paneDrag{kind: worklayout.PayloadTerminal, terminal: terminal, label: label}
}

// workspacePaneDrag is a workspace tab that is not a terminal: an edge drop
// pulls that surface out into its own workspace leaf.
func workspacePaneDrag(tab workbench.TabRef, label string) paneDrag {
	return paneDrag{kind: worklayout.PayloadWorkspace, tab: tab, label: label}
}

// tabPaneDrag is the payload one workspace tab chip carries: a terminal tab
// becomes a terminal leaf, every other surface a workspace leaf.
func tabPaneDrag(drag workbench.TabDrag) paneDrag {
	if drag.Kind == "terminal" {
		return terminalPaneDrag(drag.ID, drag.Title)
	}
	payload := workspacePaneDrag(workbench.TabRef{Kind: drag.Kind, ID: drag.ID}, drag.Title)
	payload.tabHost = drag.Host
	return payload
}

// paneDrop is the drop state every reader follows: what is in flight, the leaf
// and zone under the pointer, and the intent that would follow. It is comparable,
// so one signal carries it and the preview repaints when any part changes.
type paneDrop struct {
	Active bool
	// Header distinguishes a leaf move from an external drop.
	Header  bool
	Payload worklayout.PayloadKind
	Target  worklayout.PaneID
	Zone    worklayout.Zone
	Intent  worklayout.Intent
	// A move uses the same tree for the live preview and the committed layout.
	Layout worklayout.Tree
	// Disabled is a shape the pointer sees but the leaf will not honour: the
	// band that cannot fit, the payload the leaf does not take.
	Disabled bool
	// Cards preview immediately. External payloads wait for a short hover.
	Visible bool
}

// paneDropTiming is the waiting a preview needs, which is not part of what a
// reader observes.
type paneDropTiming struct {
	cancel func()
}

// paneDropDelay is the pause before a preview shows (section 6): a pointer
// crossing a leaf on its way elsewhere never flashes one.
const paneDropDelay = 200 * time.Millisecond

// paneRevision marks a layout or drop change, so the region's painter follows it
// without a rebuilt view.
func (a *App) paneDropSignal() *ui.Signal[paneDrop] {
	if a.paneDropState == nil {
		a.paneDropState = ui.NewSignal(paneDrop{})
	}
	return a.paneDropState
}

// paneDrop is an untracked snapshot for event handlers and painting.
func (a *App) paneDrop() paneDrop { return a.paneDropSignal().Peek() }

func (a *App) setPaneDrop(state paneDrop) {
	a.paneDropSignal().Set(state)
	a.markPaneLayout()
}

// paneDragActive reports whether a pane drag is in flight, which is what makes a
// drop target win over a seam handle (section 4). Reading the signal tracked
// lets a handle hide itself while a payload travels.
func (a *App) paneDragActive() bool { return a.paneDropSignal().Get().Active }

// fileDragActiveSignal carries whether a workbench file drag is in flight. A
// file drag has no paneDrop of its own until it reaches a leaf, so the shell's
// seam handles follow this signal to step aside while a file travels over them.
func (a *App) fileDragActiveSignal() *ui.Signal[bool] {
	if a.fileDragState == nil {
		a.fileDragState = ui.NewSignal(false)
	}
	return a.fileDragState
}

// setFileDragActive records a workbench file drag starting or ending. The
// workbench calls it from its OnFileDrag hook on the UI thread, the same path
// paneDragHeld follows.
func (a *App) setFileDragActive(held bool) {
	a.fileDragActiveSignal().Set(held)
}

// fileDragActive reports whether a workbench file drag is in flight. Reading
// the signal tracked lets a handle hide itself while a file travels.
func (a *App) fileDragActive() bool { return a.fileDragActiveSignal().Get() }

// tabDragActiveSignal carries whether a workbench tab drag is in flight: a tab
// chip has no paneDrop of its own until it reaches a leaf, so the shell's seam
// handles follow this signal too.
func (a *App) tabDragActiveSignal() *ui.Signal[bool] {
	if a.tabDragState == nil {
		a.tabDragState = ui.NewSignal(false)
	}
	return a.tabDragState
}

// setTabDragActive records a workbench tab drag starting or ending, the same
// way setFileDragActive does for file rows.
func (a *App) setTabDragActive(held bool) {
	a.tabDragActiveSignal().Set(held)
}

// tabDragActive reports whether a workbench tab drag is in flight.
func (a *App) tabDragActive() bool { return a.tabDragActiveSignal().Get() }

// workbenchDragFocusLost settles a workbench drag (a file row or a tab chip)
// when the window loses the focus: the pointer release happens in another
// window and its end callback never reaches this one, so the drag would stay in
// flight and keep the shell's seam handles hidden. The window's blur hook calls
// it on the UI thread.
func (a *App) workbenchDragFocusLost() {
	a.clearCardGesture()
	a.setFileDragActive(false)
	a.setTabDragActive(false)
}

func (a *App) registerFileDragBlurHook(win *mygo.Window) func() {
	return win.OnBlur(func() { win.Update(func() { a.workbenchDragFocusLost() }) })
}

// settleWorkbenchDrag clears a file or tab drag whose end never reached
// OnDragging: the frame gives up a drag whose source left the tree without
// telling the source's callback (third_party/mygo/ui/dragdrop.go end looks the
// source up and finds none). Left true, the shell's seam handles would stay
// hidden for good (section 4). A pointer release ends the gesture, a new press
// cannot belong to a drag that is no longer held, and Escape cancels it; any of
// them reaching the window settles both signals.
func (a *App) settleWorkbenchDrag(event ui.InputEvent) {
	file := a.fileDragState != nil && a.fileDragState.Peek()
	tab := a.tabDragState != nil && a.tabDragState.Peek()
	if !file && !tab {
		return
	}
	switch {
	case event.Kind == ui.InputPointerUp, event.Kind == ui.InputPointerDown:
	case event.Kind == ui.InputKeyDown && event.Key == ui.KeyEscape && event.Mods == 0:
	default:
		return
	}
	a.setFileDragActive(false)
	a.setTabDragActive(false)
}

func (a *App) endSidebarDrag() {
	a.sidebarUI.conversationDrag().Set("")
	a.clearPaneDrop()
}

func (a *App) paneDragHeld(held bool) {
	if !held {
		a.clearPaneDrop()
		return
	}
	drop := a.paneDrop()
	drop.Active = true
	a.setPaneDrop(drop)
}

// cancelPaneDropTimer stops the pause an earlier zone began.
func (a *App) cancelPaneDropTimer() {
	if a.dropTiming.cancel != nil {
		a.dropTiming.cancel()
	}
	a.dropTiming = paneDropTiming{}
}

// paneDragLeft forgets a preview that belonged to the leaf the pointer left.
func (a *App) paneDragLeft(pane worklayout.PaneID) {
	drop := a.paneDrop()
	// The pointer's next leaf may already have answered, which is what keeps a
	// leave event that arrives late from wiping another leaf's preview.
	if drop.Target != pane {
		return
	}
	a.clearPaneDrop()
}

// clearPaneDrop ends the preview: a drop that was let go over nothing, or a drag
// given up with Escape, leaves the layout alone.
func (a *App) clearPaneDrop() {
	a.cancelPaneDropTimer()
	drop := a.paneDrop()
	if !drop.Active && drop.Target == "" && !drop.Visible {
		return
	}
	a.setPaneDrop(paneDrop{})
}

// paneDropMoved records the pointer over a leaf. A new leaf, zone or meaning
// starts the pause again, so the preview only shows where the pointer settles.
func (a *App) paneDropMoved(c *ui.Context, drag paneDrag, leaf worklayout.Leaf, zone worklayout.Zone) {
	drop := a.resolvePaneDrop(drag, leaf, zone)
	if a.sessionID == "" && drop.Disabled {
		a.clearPaneDrop()
		return
	}
	current := a.paneDrop()
	same := current.Active && !current.Header &&
		current.Payload == drag.kind && current.Target == leaf.ID && current.Zone == zone && current.Disabled == drop.Disabled
	if same {
		return
	}
	a.cancelPaneDropTimer()
	a.setPaneDrop(drop)
	target, settled := leaf.ID, zone
	a.dropTiming.cancel = c.After(paneDropDelay, func() {
		drop := a.paneDrop()
		if !drop.Active || drop.Target != target || drop.Zone != settled {
			return
		}
		drop.Visible = true
		a.setPaneDrop(drop)
	})
}

// Resolve both native drag payloads and card gestures before drawing or
// committing the drop. A disabled drop still has a shape for the preview.
func (a *App) resolvePaneDrop(drag paneDrag, leaf worklayout.Leaf, zone worklayout.Zone) paneDrop {
	drop := paneDrop{Active: true, Payload: drag.kind, Target: leaf.ID, Zone: zone, Disabled: true}
	if a.sessionID == "" && (leaf.ID != canvasPane || zone != worklayout.ZoneCenter && drag.kind != worklayout.PayloadFile) {
		return drop
	}
	intent := worklayout.Resolve(drag.payload(), zone, worklayout.Target{Pane: leaf.ID, Kind: leaf.Kind})
	drop.Intent = intent
	if !a.paneAcceptsPayload(drag.kind) {
		return drop
	}
	switch intent.Kind {
	case worklayout.IntentSplit:
		switch intent.Pane {
		case worklayout.PaneKindTerminal:
			drop.Disabled = !a.terminalSplitFits(drag.terminal, leaf.ID, intent.Side)
		case worklayout.PaneKindWorkspace:
			drop.Disabled = drag.tab.Kind == "" || !a.paneSplitFits(leaf.ID, intent.Side, worklayout.PaneKindWorkspace)
		default:
			drop.Disabled = !a.paneSplitFits(leaf.ID, intent.Side, worklayout.PaneKindSession)
		}
	case worklayout.IntentReorder, worklayout.IntentMove:
		tree := a.paneRegion().tree
		constraints := a.paneEditConstraints(tree)
		var ok bool
		if intent.Kind == worklayout.IntentReorder {
			drop.Layout, ok = worklayout.Reorder(tree, intent.Source, leaf.ID, constraints)
		} else {
			drop.Layout, ok = worklayout.Move(tree, intent.Source, leaf.ID, intent.Side, constraints)
		}
		drop.Disabled = !ok
	case worklayout.IntentReference:
		target := a.paneLeafStateOf(leaf.ID)
		if drag.kind == worklayout.PayloadQuote {
			drop.Disabled = !target.present
		} else {
			ref, ok := drag.reference()
			drop.Disabled = !ok || ref.ID == "" || !target.present || (ref.Kind == "session" && ref.ID == target.session)
		}
	}
	return drop
}

// File tabs over a chat center have already been resolved as file references.
func (a *App) paneAcceptsPayload(kind worklayout.PayloadKind) bool {
	switch kind {
	case worklayout.PayloadSession, worklayout.PayloadFile, worklayout.PayloadQuote, worklayout.PayloadPaneHeader,
		worklayout.PayloadTerminal, worklayout.PayloadWorkspace:
		return true
	}
	return false
}

// probePaneID is the pane ID a feasibility check lays a hypothetical leaf out
// with: it never reaches the tree, so it only has to be unused.
const probePaneID worklayout.PaneID = "conversation-probe"

// paneSplitFits reports whether a drop on side would leave both leaves at their
// kind's minimum (section 3), which is what greys a band near the floor.
func (a *App) paneSplitFits(target worklayout.PaneID, side worklayout.Side, kind worklayout.PaneKind) bool {
	_, ok := a.paneSplit(a.paneRegion().tree, target, side, worklayout.Leaf{Kind: kind, ID: probePaneID})
	return ok
}

// applyPaneDrop runs one drop the leaf accepted. Nothing happens for a disabled
// shape: the pointer's "no" was already on screen.
func (a *App) applyPaneDrop(c *ui.Context, drag paneDrag, leaf worklayout.Leaf, zone worklayout.Zone) {
	drop := a.resolvePaneDrop(drag, leaf, zone)
	a.clearPaneDrop()
	if drop.Disabled {
		return
	}
	intent := drop.Intent
	switch intent.Kind {
	case worklayout.IntentReference:
		target := a.paneLeafStateOf(leaf.ID).session
		if drag.kind == worklayout.PayloadQuote {
			a.deliverQuote(target, nil, drag.quote)
		} else if ref, ok := drag.reference(); ok {
			a.insertDropReferences(c, target, nil, ref, drag.others)
		}
	case worklayout.IntentSplit:
		switch intent.Pane {
		case worklayout.PaneKindTerminal:
			a.openTerminalPane(leaf.ID, intent.Side, drag.terminal)
		case worklayout.PaneKindWorkspace:
			a.openWorkspacePaneFrom(leaf.ID, intent.Side, drag.tab, drag.tabHost)
		default:
			if _, ok := a.splitPane(leaf.ID, intent.Side, drag.session); ok {
				a.selectSession(drag.session)
			}
		}
	case worklayout.IntentMove, worklayout.IntentReorder:
		if a.commitPaneMove(drop.Layout, intent.Kind) {
			a.activateLeaf(intent.Source)
		}
	}
}

// dropForeignWorkspaceTab routes a tab dragged from another workspace over a
// tab chip to the leaf under the pointer: a chip only reorders its own tab
// list, so the leaf's own drop zone decides the split (section 7).
func (a *App) dropForeignWorkspaceTab(drag workbench.TabDrag, at ui.Point) {
	if a.panes == nil || a.panes.tree == nil {
		return
	}
	point := worklayout.Point{X: float64(at.X), Y: float64(at.Y)}
	leaf, rect, ok := a.paneDropLeafAt(point)
	if !ok {
		return
	}
	a.applyPaneDrop(ui.Current(), tabPaneDrag(drag), leaf, a.paneConstraints().Zone(rect, point))
}

func paneDropContains(rect worklayout.Rect, point worklayout.Point, header float32) bool {
	const half = float64(design.WorkspaceGap) / 2
	return point.X >= rect.X-half && point.X < rect.Right()+half && point.Y >= rect.Y-float64(header)-half && point.Y < rect.Bottom()+half
}

// Only the visible leaf can receive a drop in a narrow window.
func (a *App) paneDropLeafAt(point worklayout.Point) (worklayout.Leaf, worklayout.Rect, bool) {
	tree := a.paneShownTree(a.paneRegion().tree)
	rects := a.paneDropRects(tree)
	for _, leaf := range worklayout.Leaves(tree) {
		rect, ok := rects[leaf.ID]
		if !ok || !paneDropContains(rect, point, 0) {
			continue
		}
		return leaf, rect, true
	}
	return worklayout.Leaf{}, worklayout.Rect{}, false
}

// External drops target the same card bounds as the preview.
func (a *App) bindPaneDrop(box ui.Element, leaf worklayout.Leaf, rects func() map[worklayout.PaneID]worklayout.Rect) {
	c := ui.Current()
	id := leaf.ID
	zone := func(point ui.Point) worklayout.Zone {
		rect := rects()[id]
		return a.paneConstraints().Zone(rect, worklayout.Point{X: float64(point.X), Y: float64(point.Y)})
	}
	a.bindConversationDrop(box, leaf, zone)
	box.OnDragMove(func(file workbench.FileDrag, _ ui.Point) {
		a.paneDropMoved(c, filePaneDrag(file), leaf, worklayout.ZoneCenter)
	})
	tabTarget := func(tab workbench.TabDrag, point ui.Point) (paneDrag, worklayout.Zone) {
		z := zone(point)
		if file, ok := tab.File(); ok && leaf.Kind == worklayout.PaneKindSession {
			bounds := a.paneComposerBounds(leaf.ID)
			if z == worklayout.ZoneCenter || bounds.Contains(point) || leaf.ID == canvasPane {
				return filePaneDrag(file), worklayout.ZoneCenter
			}
		}
		return tabPaneDrag(tab), z
	}
	box.OnDragMove(func(q workbench.QuoteDrag, _ ui.Point) {
		a.paneDropMoved(c, paneDrag{kind: worklayout.PayloadQuote, quote: q}, leaf, worklayout.ZoneCenter)
	})
	box.OnDragOver(func(_ workbench.QuoteDrag, over bool) {
		if !over {
			a.paneDragLeft(id)
		}
	})
	box.OnDrop(func(q workbench.QuoteDrag, _ ui.Point) {
		a.applyPaneDrop(c, paneDrag{kind: worklayout.PayloadQuote, quote: q}, leaf, worklayout.ZoneCenter)
	})
	box.OnDragMove(func(drag workbench.TabDrag, point ui.Point) {
		payload, z := tabTarget(drag, point)
		a.paneDropMoved(c, payload, leaf, z)
	})
	box.OnDragOver(func(_ workbench.FileDrag, over bool) {
		if !over {
			a.paneDragLeft(id)
		}
	})
	box.OnDragOver(func(_ workbench.TabDrag, over bool) {
		if !over {
			a.paneDragLeft(id)
		}
	})
	box.OnDrop(func(file workbench.FileDrag, _ ui.Point) {
		a.applyPaneDrop(c, filePaneDrag(file), leaf, worklayout.ZoneCenter)
	})
	box.OnDrop(func(drag workbench.TabDrag, point ui.Point) {
		payload, z := tabTarget(drag, point)
		a.applyPaneDrop(c, payload, leaf, z)
	})
}

func (a *App) bindConversationDrop(box ui.Element, leaf worklayout.Leaf, zone func(ui.Point) worklayout.Zone) {
	c := ui.Current()
	targetZone := func(point ui.Point) worklayout.Zone {
		if leaf.Kind == worklayout.PaneKindSession && composerHit(a.paneComposerBounds(leaf.ID), point) {
			return worklayout.ZoneCenter
		}
		return zone(point)
	}
	box.OnDragMove(func(drag paneDrag, point ui.Point) { a.paneDropMoved(c, drag, leaf, targetZone(point)) })
	box.OnDragOver(func(_ paneDrag, over bool) {
		if !over {
			a.paneDragLeft(leaf.ID)
		}
	})
	box.OnDrop(func(drag paneDrag, point ui.Point) { a.applyPaneDrop(c, drag, leaf, targetZone(point)) })
}

func (a *App) sidebarConversationDrag(session contracts.Session) paneDrag {
	return paneDrag{kind: worklayout.PayloadSession, pane: a.paneSessionLeafID(session.ID), session: session.ID, label: session.Title}
}

// Reorder uses a private MyGo payload. Mount this receiver only while a
// conversation row is being reordered, leaving all other drag types untouched.
func (a *App) sidebarConversationTarget() {
	ui.DynamicOn(a.sidebarUI.conversationDrag().Get, func(id string) {
		if id == "" {
			return
		}
		session, ok := a.sessionByID(id)
		if !ok || session.Archived {
			return
		}
		target := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0))
		target.OnDragMove(func(_ any, at ui.Point) { a.sidebarConversationAt(session, at, false) })
		target.OnDragOver(func(_ any, in bool) {
			if !in {
				a.clearPaneDrop()
			}
		})
		target.OnDrop(func(_ any, at ui.Point) { a.sidebarConversationAt(session, at, true) })
	})
}

func (a *App) paneComposerBounds(id worklayout.PaneID) ui.Rect {
	if id == a.visibleChatPane() {
		return a.composerSurface
	}
	return a.paneTranscript(id).composerBounds
}

func (a *App) sidebarConversationAt(session contracts.Session, at ui.Point, release bool) {
	if a.route != "chat" || a.panes == nil {
		return
	}
	point := worklayout.Point{X: float64(at.X), Y: float64(at.Y)}
	leaf, rect, ok := a.paneDropLeafAt(point)
	if !ok {
		a.clearPaneDrop()
		return
	}
	zone := a.paneConstraints().Zone(rect, point)
	if leaf.Kind == worklayout.PaneKindSession {
		bounds := a.paneComposerBounds(leaf.ID)
		if composerHit(bounds, at) {
			zone = worklayout.ZoneCenter
		}
	}
	drag := a.sidebarConversationDrag(session)
	if release {
		a.applyPaneDrop(ui.Current(), drag, leaf, zone)
	} else {
		a.paneDropMoved(ui.Current(), drag, leaf, zone)
	}
}

// insertPaneReference puts a reference chip in the leaf's draft (section 8).
// The chip lands in the conversation the drop named, not in the one that
// happens to hold the focus: a center drop on another leaf fills that leaf's
// draft and leaves the keyboard where it was, so a reference never moves the
// user out of what they were writing. The active leaf's composer is brought to
// the new draft at once, so the chip is on screen before the next keystroke and
// a keystroke never writes the old document back over it. The same reference
// already in the draft flashes on the leaf it belongs to instead of arriving
// twice.
func (a *App) insertPaneReference(c *ui.Context, pane worklayout.PaneID, ref contracts.PromptReference) bool {
	session, ok := a.paneRegion().sessions[pane]
	if a.sessionID == "" {
		ok = pane == canvasPane
	}
	if !ok {
		return false
	}
	return a.insertDropReferences(c, session, nil, ref, nil)
}

// Merge into the current draft once, even for a large file selection.
func (a *App) insertDropReferences(c *ui.Context, id string, side *sideComposerState, first contracts.PromptReference, others []string) bool {
	draft := a.draftContent(id, side).text
	seen := make(map[[2]string]bool)
	for _, part := range contracts.ParsePrompt(draft) {
		if r := part.Reference; r != nil {
			seen[[2]string{r.Kind, r.ID}] = true
		}
	}
	var added []string
	add := func(r contracts.PromptReference) {
		k := [2]string{r.Kind, r.ID}
		if r.ID == "" || strings.ContainsAny(r.ID, "\r\n\x00") || seen[k] {
			return
		}
		seen[k] = true
		added = append(added, r.Markdown())
	}
	add(first)
	for _, path := range others {
		add(contracts.PromptReference{Kind: "file", ID: path, Label: path})
	}
	if len(added) == 0 {
		if side == nil && seen[[2]string{first.Kind, first.ID}] {
			if id == a.sessionID {
				a.syncComposerPrompt(draft)
			}
			a.flashPromptReference(c, first, id)
		}
		return false
	}
	suffix := strings.Join(added, " ")
	if draft != "" && !strings.HasSuffix(draft, " ") && !strings.HasSuffix(draft, "\n") {
		suffix = " " + suffix
	}
	a.appendDrop(id, side, draft, suffix)
	return true
}

// A drop into an open editor is one undo step, including the separator.
func (a *App) appendDrop(id string, side *sideComposerState, before, suffix string) {
	raw := before + suffix
	if side == nil && id != a.sessionID {
		a.storeSessionDraft(id, raw)
		return
	}
	var prompt *promptEditor
	if side != nil {
		prompt = &side.prompt
		if prompt.doc == nil || prompt.raw != before {
			a.syncPrompt(prompt, before)
		}
	} else {
		a.syncComposerPrompt(before)
		prompt = &a.prompt
	}
	prompt.doc.Edit(func(edit *richtext.Edit) {
		end := edit.Text().Len()
		edit.Replace(end, end, a.promptText(suffix))
		edit.Select(edit.Text().Len(), edit.Text().Len())
	})
	prompt.raw = raw
	prompt.history = promptHistory{}
	prompt.open = false
	if side != nil {
		side.Draft = raw
		side.refreshStaged()
	} else {
		a.draft = raw
	}
	a.saveMessageDraft(id, raw)
}

func (a *App) deliverQuote(id string, side *sideComposerState, quote workbench.QuoteDrag) {
	quote.Deliver(func(text string) {
		// A Git patch may arrive after focus moved or a session was removed.
		if side != nil {
			if s := a.sideSessionSnapshot(id); a.sideComposers[id] != side || s.ID == "" || s.Archived || s.ManagedExecution() {
				return
			}
		} else if id != "" {
			if s, ok := a.sessionByID(id); !ok || s.Archived || s.ManagedExecution() {
				return
			}
		}
		draft := a.draftContent(id, side).text
		if draft != "" && !strings.HasSuffix(draft, "\n\n") {
			text = "\n\n" + text
		}
		a.appendDrop(id, side, draft, text+"\n\n")
	})
}

// syncComposerPrompt writes a new draft into the active leaf's prompt editor.
// A center drop changes the draft without a key press; without this the editor
// still holds the old document, and its next input effect writes that document
// back through *p.draft, dropping the chip the drop just added.
func (a *App) syncComposerPrompt(raw string) {
	prompt := &a.prompt
	if prompt.scope != a.sessionID {
		*prompt = promptEditor{
			scope:         a.sessionID,
			menuRevision:  ui.NewSignal(uint64(0)),
			blockedReason: ui.NewSignal(""),
		}
	}
	if prompt.doc != nil && prompt.raw == raw {
		return
	}
	a.syncPrompt(prompt, raw)
}

// promptReferenceFlash is one repeated reference lit for a moment (section 8).
type promptReferenceFlash struct {
	markdown string
	session  string
}

// flashPromptReference marks one reference for a moment, which is how a
// reference that is already in the target leaf's draft answers a second drop
// without being added again.
func (a *App) flashPromptReference(c *ui.Context, ref contracts.PromptReference, session string) {
	flash := promptReferenceFlash{markdown: ref.Markdown(), session: session}
	a.promptFlash = flash
	revision := a.promptFlashSignal()
	revision.Set(revision.Peek() + 1)
	if cancel := a.promptFlashCancel; cancel != nil {
		cancel()
	}
	if c == nil {
		c = ui.Current()
	}
	a.promptFlashCancel = c.After(promptFlashFor, func() {
		if a.promptFlash != flash {
			return
		}
		a.promptFlash, a.promptFlashCancel = promptReferenceFlash{}, nil
		revision.Set(revision.Peek() + 1)
	})
}

// promptFlashFor is how long a repeated reference stays lit.
const promptFlashFor = 700 * time.Millisecond

// promptFlashSignal marks a repeated drop, which the composer follows to
// repaint the chip the drop named.
func (a *App) promptFlashSignal() *ui.Signal[uint64] {
	if a.promptFlashRevision == nil {
		a.promptFlashRevision = ui.NewSignal(uint64(0))
	}
	return a.promptFlashRevision
}

// paintPaneDrop draws the preview (section 6): an edge band with the line the
// split would take, or the center box with the reference glyph. The two shapes
// never look alike, so what a drop means is readable at a glance, and a shape the
// leaf will not honour keeps its outline in muted ink.
func (a *App) paintPaneDrop(p *ui.Painter, rects map[worklayout.PaneID]worklayout.Rect) {
	drop := a.paneDrop()
	if !drop.Visible || drop.Target == "" {
		return
	}
	if drop.Header && !drop.Disabled && drop.Intent.Kind != worklayout.IntentReference {
		return
	}
	if drop.Intent.Kind == worklayout.IntentMove && !drop.Disabled {
		// Moving a sibling frees space before the target is divided.
		rects = a.paneDropRects(worklayout.Close(a.visiblePanes(), drop.Intent.Source))
	}
	rect, ok := rects[drop.Target]
	if !ok {
		return
	}
	leaf := ui.Rect{X: float32(rect.X), Y: float32(rect.Y), W: float32(rect.W), H: float32(rect.H)}
	enabled := !drop.Disabled
	line := design.WorkspaceDropBand(a.palette, enabled)
	tint := design.WorkspaceDropTint(a.palette, enabled)
	if side, band := drop.Zone.Side(); band {
		a.paintDropBand(p, leaf, side, tint, line)
		return
	}
	a.paintDropReference(p, leaf, tint, line, drop.Payload)
}

// Hit zones choose a side. The resulting pane occupies half the target.
func (a *App) dropBandGeometry(leaf ui.Rect, side worklayout.Side, width float32) (block, line ui.Rect) {
	block, line = leaf, leaf
	switch side {
	case worklayout.SideLeft, worklayout.SideRight:
		block.W = max(0, (leaf.W-design.WorkspaceGap)/2)
		line.X, line.W = leaf.X+leaf.W/2-width/2, width
		if side == worklayout.SideRight {
			block.X += leaf.W - block.W
		}
	case worklayout.SideTop, worklayout.SideBottom:
		block.H = max(0, (leaf.H-design.WorkspaceGap-a.shellBand)/2)
		line.Y, line.H = leaf.Y+(leaf.H-a.shellBand-width)/2, width
		if side == worklayout.SideBottom {
			block.Y += leaf.H - block.H
		}
	default:
		return ui.Rect{}, ui.Rect{}
	}
	// The lower card includes its title, while the first row shares the window bar.
	if block.Y > float32(a.liveFrame().Rects[columnChat].Y) {
		block.Y -= a.shellBand
		block.H += a.shellBand
	}
	return block, line
}

// paintDropBand fills the band the pointer is in and draws the seam the split
// would take: a straight segment of the leaf's own extent, never into a corner
// arc (section 2).
func (a *App) paintDropBand(p *ui.Painter, leaf ui.Rect, side worklayout.Side, tint, line s.Color) {
	block, split := a.dropBandGeometry(leaf, side, design.WorkspaceDropLine)
	p.Fill(block, tint, design.WorkspaceShellRadius)
	p.Fill(split, line, 0)
}

// dropReferenceGeometry is the center preview's box inside one leaf (section 6).
func dropReferenceGeometry(leaf ui.Rect) (ui.Rect, bool) {
	inset := design.WorkspaceDropInset
	inner := ui.Rect{
		X: leaf.X + inset, Y: leaf.Y + inset,
		W: max(leaf.W-2*inset, 0), H: max(leaf.H-2*inset, 0),
	}
	return inner, inner.W > 0 && inner.H > 0
}

// Keep the reference glyph clear of the dragged row at the center.
func dropReferenceGlyphGeometry(inner ui.Rect) ui.Rect {
	size := design.WorkspacePanePlaceholderIcon
	return ui.Rect{
		X: inner.X + inner.W/2 - size/2, Y: inner.Y + max(0, (inner.H-size)/4), W: size, H: size,
	}
}

// paintDropReference draws the center zone: the box the reference would fill and
// the glyph of what it would carry. A message box never looks like a band, so the
// two meanings a leaf can have are never confused.
func (a *App) paintDropReference(p *ui.Painter, leaf ui.Rect, tint, line s.Color, payload worklayout.PayloadKind) {
	inner, ok := dropReferenceGeometry(leaf)
	if !ok {
		return
	}
	p.Fill(inner, tint, design.WorkspaceDropRadius)
	p.Border(inner, line, design.WorkspaceShellBorder, design.WorkspaceDropRadius)
	glyph := dropPreviewGlyph(payload)
	if glyph == nil {
		return
	}
	p.Icon(glyph, dropReferenceGlyphGeometry(inner), line)
}

// dropPreviewGlyph is the icon of a preview's payload, if the bundle has one.
func dropPreviewGlyph(payload worklayout.PayloadKind) *ui.SVG {
	switch payload {
	case worklayout.PayloadSession:
		return assets.Icon("chat-round-line")
	case worklayout.PayloadFile, worklayout.PayloadQuote:
		return assets.Icon("document")
	case worklayout.PayloadPaneHeader:
		return assets.Icon("drag-handle")
	case worklayout.PayloadTerminal:
		return assets.Icon("terminal")
	case worklayout.PayloadWorkspace:
		return assets.Icon("pane-split")
	}
	return nil
}
