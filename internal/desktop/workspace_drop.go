package desktop

import (
	"strings"
	"time"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/workbench"
	"gcode/internal/worklayout"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A drag payload is typed (docs/workspace-split.md section 7): the kind says what
// the pointer carries, the pane is the leaf the payload comes from, and the
// session, path and label are what a reference would say. Every source fills one
// of these and hands it to Element.Drag, so the pointer carries one shape whether
// it came from a sidebar row, a file row or a leaf header.
type paneDrag struct {
	kind    worklayout.PayloadKind
	pane    worklayout.PaneID
	session string
	path    string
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
	case worklayout.PayloadSession:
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
	return paneDrag{kind: worklayout.PayloadFile, path: file.Path, label: label}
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

// composerFileDrop is the composer's FileDrag handler. A lone conversation
// keeps today's single-pane behavior: the file arrives as the plain " @path"
// mention the composer always wrote. Once the conversation column is split, a
// file or directory over the composer is the same reference a center drop
// makes: the active leaf previews the reference box, and the drop inserts the
// file chip into the composer instead of raw text (sections 6-8).
func (a *App) composerFileDrop() *composerFileDrop {
	if len(worklayout.Leaves(a.paneRegion().tree)) < 2 {
		return &composerFileDrop{
			drop: func(file workbench.FileDrag, _ ui.Point) { a.draft += " @" + file.Path },
		}
	}
	active := func() (worklayout.Leaf, bool) {
		for _, leaf := range worklayout.Leaves(a.paneRegion().tree) {
			if leaf.ID == a.paneRegion().active {
				return leaf, true
			}
		}
		return worklayout.Leaf{}, false
	}
	return &composerFileDrop{
		move: func(file workbench.FileDrag, _ ui.Point) {
			if leaf, ok := active(); ok {
				a.paneDropMoved(ui.Current(), filePaneDrag(file), leaf, worklayout.ZoneCenter)
			}
		},
		over: func(_ workbench.FileDrag, in bool) {
			if !in {
				// Clear the preview the pointer left, not whichever leaf
				// holds the focus now: the active leaf can change while the
				// file is still in flight, and the preview was shown for the
				// drop state's own target.
				a.paneDragLeft(a.paneDrop().Target)
			}
		},
		drop: func(file workbench.FileDrag, _ ui.Point) {
			if leaf, ok := active(); ok {
				a.applyPaneDrop(ui.Current(), filePaneDrag(file), leaf, worklayout.ZoneCenter)
			}
		},
	}
}

// paneDrop is the drop state every reader follows: what is in flight, the leaf
// and zone under the pointer, and the intent that would follow. It is comparable,
// so one signal carries it and the preview repaints when any part changes.
type paneDrop struct {
	// Active is a payload in flight, Header a leaf's own header being dragged:
	// the grip stays visible for the whole travel then.
	Active  bool
	Header  bool
	Payload worklayout.PayloadKind
	Target  worklayout.PaneID
	Zone    worklayout.Zone
	Intent  worklayout.Intent
	// Disabled is a shape the pointer sees but the leaf will not honour: the
	// band that cannot fit, the payload the leaf does not take.
	Disabled bool
	// Visible is the 200ms pause having passed, so the preview shows.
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

// paneDrop is the state the shell, the headers and the preview read.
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
	a.setFileDragActive(false)
	a.setTabDragActive(false)
}

// windowBlurHook is the slice of a window the file-drag fallback registers
// with: *mygo.Window satisfies it, and a test double records the hook so the
// registration chain can be exercised without a native window.
type windowBlurHook interface {
	OnBlur(func()) func()
	Update(func())
}

// registerFileDragBlurHook registers the window's focus-loss hook: the
// callback runs workbenchDragFocusLost on the UI thread through win.Update, and
// the returned detach function is kept with the window's other hooks.
func (a *App) registerFileDragBlurHook(win windowBlurHook) func() {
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

// paneDragHeld follows a drag source: while a leaf's own header travels, every
// grip stays visible, so its target never disappears mid-gesture.
func (a *App) paneDragHeld(held bool, header bool) {
	if !held {
		a.clearPaneDrop()
		return
	}
	drop := a.paneDrop()
	drop.Active, drop.Header = true, header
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
	intent, disabled := a.paneDropIntent(drag, leaf, zone)
	current := a.paneDrop()
	same := current.Active && current.Header == (drag.kind == worklayout.PayloadPaneHeader) &&
		current.Payload == drag.kind && current.Target == leaf.ID && current.Zone == zone && current.Disabled == disabled
	if same {
		return
	}
	a.cancelPaneDropTimer()
	a.setPaneDrop(paneDrop{
		Active: true, Header: drag.kind == worklayout.PayloadPaneHeader, Payload: drag.kind,
		Target: leaf.ID, Zone: zone, Intent: intent, Disabled: disabled,
	})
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

// paneDropIntent resolves one payload over one leaf: the shared resolver decides
// what the drop means, and the leaf decides whether it accepts it (section 7).
// Disabled reports a shape the pointer still sees, greyed.
func (a *App) paneDropIntent(drag paneDrag, leaf worklayout.Leaf, zone worklayout.Zone) (worklayout.Intent, bool) {
	intent := worklayout.Resolve(drag.payload(), zone, worklayout.Target{Pane: leaf.ID, Kind: leaf.Kind})
	if !a.paneAcceptsPayload(drag.kind) {
		return intent, true
	}
	switch intent.Kind {
	case worklayout.IntentSplit:
		switch intent.Pane {
		case worklayout.PaneKindTerminal:
			// A terminal leaf keeps sixty columns (section 3): a band that
			// cannot hold the terminal and its sibling is greyed, the same
			// judgement SplitAt makes.
			return intent, !a.terminalSplitFits(drag.terminal, leaf.ID, intent.Side)
		case worklayout.PaneKindWorkspace:
			return intent, drag.tab.Kind == "" || !a.paneSplitFits(leaf.ID, intent.Side, worklayout.PaneKindWorkspace)
		}
		return intent, !a.paneSplitFits(leaf.ID, intent.Side, worklayout.PaneKindSession)
	case worklayout.IntentMove:
		return intent, !a.paneMoveFits(intent.Source, leaf.ID, intent.Side)
	case worklayout.IntentReference:
		ref, ok := drag.reference()
		return intent, !ok || ref.ID == ""
	}
	return intent, true
}

// paneAcceptsPayload is a leaf's declaration of what it takes (section 7). A
// terminal tab and a workspace tab are taken, but only by an edge band: the
// split is what they mean. A message entry has no reference kind to insert yet.
func (a *App) paneAcceptsPayload(kind worklayout.PayloadKind) bool {
	switch kind {
	case worklayout.PayloadSession, worklayout.PayloadFile, worklayout.PayloadPaneHeader,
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

// paneMoveFits reports whether moving source beside target fits: the source's
// own room is freed first, which is what the move will do.
func (a *App) paneMoveFits(source, target worklayout.PaneID, side worklayout.Side) bool {
	region := a.paneRegion()
	if source == "" || source == target {
		return false
	}
	leaf, ok := leafOf(region.tree, source)
	if !ok {
		return false
	}
	_, ok = a.paneSplit(worklayout.Close(region.tree, source), target, side, leaf)
	return ok
}

// applyPaneDrop runs one drop the leaf accepted. Nothing happens for a disabled
// shape: the pointer's "no" was already on screen.
func (a *App) applyPaneDrop(c *ui.Context, drag paneDrag, leaf worklayout.Leaf, zone worklayout.Zone) {
	intent, disabled := a.paneDropIntent(drag, leaf, zone)
	a.clearPaneDrop()
	if disabled {
		return
	}
	switch intent.Kind {
	case worklayout.IntentReference:
		if ref, ok := drag.reference(); ok {
			a.insertPaneReference(c, leaf.ID, ref)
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
	case worklayout.IntentMove:
		if a.movePane(intent.Source, leaf.ID, intent.Side) {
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
	leaf, rect, ok := a.foreignTabDropLeaf(point)
	if !ok {
		return
	}
	a.applyPaneDrop(ui.Current(), tabPaneDrag(drag), leaf, a.paneConstraints().Zone(rect, point))
}

// foreignTabDropLeaf finds the leaf under point that takes a tab dragged from
// another workspace, with the drop box of that leaf. It reads the leaves the
// region shows on screen, so a narrow window's shown leaf takes the tab rather
// than a leaf the degradation hides (section 12).
func (a *App) foreignTabDropLeaf(point worklayout.Point) (worklayout.Leaf, worklayout.Rect, bool) {
	tree := a.paneShownTree(a.paneRegion().tree)
	rects := a.paneDropRects(tree)
	for _, leaf := range worklayout.Leaves(tree) {
		rect, ok := rects[leaf.ID]
		if !ok || point.X < rect.X || point.X > rect.Right() || point.Y < rect.Y || point.Y > rect.Bottom() {
			continue
		}
		return leaf, rect, true
	}
	return worklayout.Leaf{}, worklayout.Rect{}, false
}

// bindPaneDrop makes one conversation leaf a drop target: the pointer's moves
// resolve the zone, its drop runs the intent, and leaving the leaf forgets the
// preview. Files arrive as the workbench's own drag type, so the same leaf takes
// both without the pointer knowing which layer made it. The rects are the split
// box in window coordinates (paneDropRects), which is where the leaf will sit
// once a drop splits it: zone boundaries and the preview share that box even
// while a lone leaf still fills the whole column.
func (a *App) bindPaneDrop(box ui.Element, leaf worklayout.Leaf, rects func() map[worklayout.PaneID]worklayout.Rect) {
	c := ui.Current()
	id := leaf.ID
	zone := func(point ui.Point) worklayout.Zone {
		rect := rects()[id]
		return a.paneConstraints().Zone(rect, worklayout.Point{X: float64(point.X), Y: float64(point.Y)})
	}
	box.OnDragMove(func(drag paneDrag, point ui.Point) { a.paneDropMoved(c, drag, leaf, zone(point)) })
	box.OnDragMove(func(file workbench.FileDrag, point ui.Point) {
		a.paneDropMoved(c, filePaneDrag(file), leaf, zone(point))
	})
	box.OnDragMove(func(drag workbench.TabDrag, point ui.Point) {
		a.paneDropMoved(c, tabPaneDrag(drag), leaf, zone(point))
	})
	box.OnDragOver(func(_ paneDrag, over bool) {
		if !over {
			a.paneDragLeft(id)
		}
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
	box.OnDrop(func(drag paneDrag, point ui.Point) { a.applyPaneDrop(c, drag, leaf, zone(point)) })
	box.OnDrop(func(file workbench.FileDrag, point ui.Point) {
		a.applyPaneDrop(c, filePaneDrag(file), leaf, zone(point))
	})
	box.OnDrop(func(drag workbench.TabDrag, point ui.Point) {
		a.applyPaneDrop(c, tabPaneDrag(drag), leaf, zone(point))
	})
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
	if !ok {
		return false
	}
	if session == a.sessionID {
		if promptHasReference(a.draft, ref) {
			a.syncComposerPrompt(a.draft)
			a.flashPromptReference(c, ref, pane, session)
			return false
		}
		a.draft = promptInsertReference(a.draft, ref)
		a.saveMessageDraft(session, a.draft)
		a.syncComposerPrompt(a.draft)
		return true
	}
	draft := a.sessionDraft(session)
	if promptHasReference(draft, ref) {
		// The reference is already in that leaf's draft: it flashes on that
		// leaf instead of arriving twice, exactly as it does in the focused
		// leaf.
		a.flashPromptReference(c, ref, pane, session)
		return false
	}
	a.storeSessionDraft(session, promptInsertReference(draft, ref))
	return true
}

// syncComposerPrompt writes a new draft into the active leaf's prompt editor.
// A center drop changes the draft without a key press; without this the editor
// still holds the old document, and its next input effect writes that document
// back through *p.draft, dropping the chip the drop just added.
func (a *App) syncComposerPrompt(raw string) {
	prompt := &a.composerControls.prompt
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

// sessionDraft is the draft a conversation shows when it takes the focus: the
// view state it was left with, or the draft the profile keeps for it before it
// has been opened in this window.
func (a *App) sessionDraft(session string) string {
	if state, ok := a.sessionStates[session]; ok {
		return state.Draft
	}
	if a.localMessageDraft(session) && a.messageDrafts != nil {
		return a.messageDrafts.get(session)
	}
	return ""
}

// storeSessionDraft saves a draft for a conversation that is not on screen,
// where selecting it opens the composer already carrying the reference.
func (a *App) storeSessionDraft(session, draft string) {
	if a.sessionStates == nil {
		a.sessionStates = map[string]sessionViewState{}
	}
	state := a.sessionStates[session]
	state.Draft = draft
	a.sessionStates[session] = state
	if a.drafts == nil {
		a.drafts = map[string]string{}
	}
	a.drafts[session] = draft
	a.saveMessageDraft(session, draft)
}

// promptHasReference reports a draft that already carries the reference: one
// chip per reference, however it arrived.
func promptHasReference(draft string, ref contracts.PromptReference) bool {
	for _, part := range contracts.ParsePrompt(draft) {
		if part.Reference != nil && part.Reference.Kind == ref.Kind && part.Reference.ID == ref.ID {
			return true
		}
	}
	return false
}

// promptInsertReference appends the chip to a draft, keeping one space between
// what is already written and the new reference.
func promptInsertReference(draft string, ref contracts.PromptReference) string {
	markdown := ref.Markdown()
	if draft == "" {
		return markdown
	}
	if strings.HasSuffix(draft, " ") || strings.HasSuffix(draft, "\n") {
		return draft + markdown
	}
	return draft + " " + markdown
}

// promptReferenceFlash is one repeated reference lit for a moment (section 8).
// It names the chip, the leaf and the conversation whose draft already holds
// it, so the answer lands on that leaf: the composer chip lights when the leaf
// is the active one, and the leaf's summary lights otherwise.
type promptReferenceFlash struct {
	ref      contracts.PromptReference
	markdown string
	pane     worklayout.PaneID
	session  string
}

// onPane reports whether the flash belongs to this leaf's summary.
func (f promptReferenceFlash) onPane(pane worklayout.PaneID) bool {
	return f.markdown != "" && f.pane == pane
}

// onComposer reports whether the flash lights a chip in the composer showing
// session.
func (f promptReferenceFlash) onComposer(session, markdown string) bool {
	return f.markdown != "" && f.session == session && f.markdown == markdown
}

// flashPromptReference marks one reference for a moment, which is how a
// reference that is already in the target leaf's draft answers a second drop
// without being added again.
func (a *App) flashPromptReference(c *ui.Context, ref contracts.PromptReference, pane worklayout.PaneID, session string) {
	flash := promptReferenceFlash{ref: ref, markdown: ref.Markdown(), pane: pane, session: session}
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

// promptFlashSignal marks a chip's highlight, which the composer follows to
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

// dropBandGeometry is what a band preview paints inside one leaf (section 6):
// the quarter on the pointer's side and the seam line the split would take.
// Both span the leaf's own extent, so the line never enters a corner arc
// (section 2), and both use the same box the drop zone measured.
func dropBandGeometry(leaf ui.Rect, side worklayout.Side, width float32) (block, line ui.Rect) {
	switch side {
	case worklayout.SideLeft:
		block = ui.Rect{X: leaf.X, Y: leaf.Y, W: leaf.W / 4, H: leaf.H}
		line = ui.Rect{X: leaf.X + leaf.W/2 - width/2, Y: leaf.Y, W: width, H: leaf.H}
	case worklayout.SideRight:
		block = ui.Rect{X: leaf.X + leaf.W*3/4, Y: leaf.Y, W: leaf.W / 4, H: leaf.H}
		line = ui.Rect{X: leaf.X + leaf.W/2 - width/2, Y: leaf.Y, W: width, H: leaf.H}
	case worklayout.SideTop:
		block = ui.Rect{X: leaf.X, Y: leaf.Y, W: leaf.W, H: leaf.H / 4}
		line = ui.Rect{X: leaf.X, Y: leaf.Y + leaf.H/2 - width/2, W: leaf.W, H: width}
	case worklayout.SideBottom:
		block = ui.Rect{X: leaf.X, Y: leaf.Y + leaf.H*3/4, W: leaf.W, H: leaf.H / 4}
		line = ui.Rect{X: leaf.X, Y: leaf.Y + leaf.H/2 - width/2, W: leaf.W, H: width}
	}
	return block, line
}

// paintDropBand fills the band the pointer is in and draws the seam the split
// would take: a straight segment of the leaf's own extent, never into a corner
// arc (section 2).
func (a *App) paintDropBand(p *ui.Painter, leaf ui.Rect, side worklayout.Side, tint, line s.Color) {
	block, split := dropBandGeometry(leaf, side, design.WorkspaceDropLine)
	p.Fill(block, tint, 0)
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

// dropReferenceGlyphGeometry centers the payload's glyph in the center preview.
func dropReferenceGlyphGeometry(inner ui.Rect) ui.Rect {
	size := design.WorkspacePanePlaceholderIcon
	return ui.Rect{
		X: inner.X + inner.W/2 - size/2, Y: inner.Y + inner.H/2 - size/2, W: size, H: size,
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
	case worklayout.PayloadFile:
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
