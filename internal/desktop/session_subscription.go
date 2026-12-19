package desktop

import (
	"context"
	"maps"
	"slices"
	"time"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// sessionDetailsRevealDelay keeps a detail load that settles quickly from
// flashing the pane's loading state: a cached or fast session switch fills
// the layout instead of showing a spinner that vanishes.
const sessionDetailsRevealDelay = 150 * time.Millisecond

// sessionDetailsRevealFade is how long the revealed loading state takes to
// reach full opacity, so the spinner arrives instead of popping in.
const sessionDetailsRevealFade = 120 * time.Millisecond

type sessionScopeCapture struct {
	scope      []string
	generation uint64
}

type appJob struct {
	contracts.Operation
	sessionScopeCapture
	finished func(error) bool
}

// sessionScopeIDs is computed on the UI thread from the conversation leaf on
// screen, the other leaves of the region, and the workspace surfaces that can
// render conversation data. Every live leaf is in scope, not only the focused
// one: a leaf that is not active still shows its conversation's newest words
// (docs/workspace-split.md section 10). A leaf whose conversation was archived
// or deleted draws the placeholder instead, so its conversation leaves the
// scope and its projected messages are released; the focused conversation
// stays in scope through the selection, because the active leaf keeps drawing
// it until the selection moves. The returned slice is owned by the caller and
// can be captured by a worker.
func (a *App) sessionScopeIDs() []string {
	capacity := 1
	if a.workspace != nil {
		capacity += len(a.workspace.VisibleSessionIDs())
	}
	if a.panes != nil {
		capacity += len(a.panes.sessions)
	}
	ids := make([]string, 0, capacity)
	if a.sessionID != "" {
		ids = append(ids, a.sessionID)
	}
	if a.panes != nil {
		for _, session := range a.panes.sessions {
			if session == "" || session == a.sessionID {
				continue
			}
			if row, ok := a.sessionByID(session); ok && !row.Archived {
				ids = append(ids, session)
			}
		}
	}
	if a.workspace != nil {
		ids = append(ids, a.workspace.VisibleSessionIDs()...)
	}
	ids = slices.DeleteFunc(ids, func(id string) bool { return id == "" })
	slices.Sort(ids)
	return slices.Compact(ids)
}

func (a *App) sessionScopeContains(id string) bool {
	if id == "" {
		return false
	}
	if a.sessionSubscriptionGeneration == 0 {
		return true
	}
	return slices.Contains(a.sessionSubscriptionScope, id)
}

func (a *App) releaseUnrequestedSessionProjections(scope []string) {
	requested := make(map[string]bool, len(scope))
	for _, id := range scope {
		requested[id] = true
	}
	clonedMessages := false
	for id := range a.state.Messages {
		if !requested[id] {
			if !clonedMessages {
				a.state.Messages = maps.Clone(a.state.Messages)
				clonedMessages = true
			}
			delete(a.state.Messages, id)
		}
	}
	for id := range a.sideTranscripts {
		if !requested[id] {
			delete(a.sideTranscripts, id)
		}
	}
	for id := range a.messageProjections {
		if !requested[id] {
			delete(a.messageProjections, id)
		}
	}
	for id := range a.streamText {
		if !requested[id] {
			delete(a.streamText, id)
		}
	}
	for id := range a.sessionDetailsLoading {
		if !requested[id] {
			a.sessionDetailsLoaded(id)
		}
	}
	a.prunePaneProjections()
}

// prunePaneProjections drops the rows and reading positions of leaves the
// region no longer holds: a cache and a scroll belong to a leaf, so a leaf that
// left the layout takes both with it. A leaf that is still there keeps its own,
// however many conversations the window loads beside it (section 9).
func (a *App) prunePaneProjections() {
	if a.panes == nil {
		a.paneTranscripts, a.paneScrolls = nil, nil
		return
	}
	for pane := range a.paneTranscripts {
		if _, ok := a.panes.sessions[pane]; !ok {
			delete(a.paneTranscripts, pane)
		}
	}
	for pane := range a.paneScrolls {
		if _, ok := a.panes.sessions[pane]; !ok {
			delete(a.paneScrolls, pane)
		}
	}
}

func (a *App) markSessionDetailsLoading(scope []string) {
	if a.sessionDetailsLoading == nil {
		a.sessionDetailsLoading = make(map[string]bool)
	}
	if a.sessionDetailsLoadingSince == nil {
		a.sessionDetailsLoadingSince = make(map[string]time.Time)
	}
	// A mark pruned elsewhere drops its timestamp here too, so the reveal
	// times cannot outlive the loads they describe.
	for id := range a.sessionDetailsLoadingSince {
		if !a.sessionDetailsLoading[id] {
			delete(a.sessionDetailsLoadingSince, id)
		}
	}
	for _, id := range scope {
		if _, loaded := a.state.Messages[id]; loaded || a.sessionDetailsLoading[id] {
			continue
		}
		now := a.now().UTC()
		a.sessionDetailsLoading[id] = true
		a.sessionDetailsLoadingSince[id] = now
		a.refreshSessionLoading()
	}
}

// sessionDetailsLoaded drops the pending marks of one session, whose detail
// load just settled or failed.
func (a *App) sessionDetailsLoaded(id string) {
	wasLoading := a.sessionDetailsLoading[id]
	delete(a.sessionDetailsLoading, id)
	delete(a.sessionDetailsLoadingSince, id)
	if wasLoading {
		a.refreshSessionLoading()
	}
}

func (a *App) sessionDetailsAreLoading(id string) bool {
	return id != "" && a.sessionDetailsLoading[id] && !a.sessionDetailsLoadingPending(id)
}

// sessionDetailsLoadingPending reports a detail load that is still younger
// than the reveal delay: the panes keep their resting layout and ask for the
// frame that shows the spinner once the delay is over.
func (a *App) sessionDetailsLoadingPending(id string) bool {
	if id == "" || !a.sessionDetailsLoading[id] {
		return false
	}
	since, marked := a.sessionDetailsLoadingSince[id]
	if !marked {
		// A mark without a timestamp has waited as long as the old state did.
		return false
	}
	return a.now().UTC().Sub(since) < sessionDetailsRevealDelay
}

func (a *App) refreshSessionLoading() {
	if revision := a.sessionLoadingUpdates; revision != nil {
		revision.Set(revision.Peek() + 1)
	}
}

func (a *App) renderSessionDetails(id string, loading func(func() float32), ready func()) {
	c := ui.Current()
	if a.sessionLoadingUpdates == nil {
		a.sessionLoadingUpdates = ui.NewSignal(uint64(0))
	}
	ui.DynamicOn(func() bool {
		a.sessionLoadingUpdates.Get()
		return a.sessionDetailsLoading[id] && !a.hasLocalSend(id)
	}, func(pending bool) {
		if !pending {
			ready()
			return
		}
		start := a.sessionDetailsLoadingSince[id].Add(sessionDetailsRevealDelay)
		shown := ui.NewSignal(!a.sessionDetailsLoadingPending(id))
		opacity := ui.NewAnimated(float32(0), ui.Animation{Duration: sessionDetailsRevealFade, Ease: activityRowRevealEase})
		if shown.Peek() {
			opacity.Set(1)
		} else {
			cancel := c.After(max(time.Millisecond, start.Sub(a.now())), func() {
				shown.Set(true)
				opacity.Set(1)
			})
			ui.OnCleanup(cancel)
		}
		ui.DynamicOn(shown.Get, func(visible bool) {
			if visible {
				loading(opacity.Get)
			} else {
				ui.Spacer().Style(style.Grow(1))
			}
		})
	})
}

func (a *App) clearSessionDetailsLoading(snapshot contracts.Snapshot) {
	if len(a.sessionDetailsLoading) == 0 {
		return
	}
	// The scoped snapshot is authoritative for every requested session. A
	// session may legitimately have no Messages entry because its history is
	// missing, deleted, or failed to load; those states are rendered from the
	// Session row and must still leave the loading state.
	if a.sessionSubscriptionGeneration > 0 {
		for id := range a.sessionDetailsLoading {
			if a.sessionScopeContains(id) {
				a.sessionDetailsLoaded(id)
			}
		}
		return
	}
	for id := range a.sessionDetailsLoading {
		if _, ok := snapshot.Messages[id]; ok || slices.ContainsFunc(snapshot.Sessions, func(session contracts.Session) bool { return session.ID == id }) {
			a.sessionDetailsLoaded(id)
		}
	}
}

func (a *App) snapshotAddsDetails(snapshot contracts.Snapshot) bool {
	for id := range snapshot.Messages {
		if a.sessionScopeContains(id) {
			if _, loaded := a.state.Messages[id]; !loaded {
				return true
			}
		}
	}
	// A scoped snapshot can settle a pending detail load without carrying a
	// Messages entry: storage errors, deleted sessions, and empty histories all
	// use the session summary as the authoritative result.
	for id := range a.sessionDetailsLoading {
		if a.sessionScopeContains(id) {
			return true
		}
	}
	return false
}

// refreshSessionSubscription replaces the detail scope after a UI selection or
// workspace-tab change. Native subscriptions are established in a worker so a
// remote HTTP/SSE connection cannot block the UI thread. Tester-only apps have
// no native window; they synchronously fetch the captured projection so the
// existing in-process rendering tests still see conversation bodies.
func (a *App) refreshSessionSubscription() {
	if a.closed {
		return
	}
	scope := a.sessionScopeIDs()
	active := a.sessionSubscriptionGeneration > 0
	if active && slices.Equal(scope, a.sessionSubscriptionScope) && ((a.win == nil && a.sessionSubscriptionCancel == nil) || (a.win != nil && a.sessionSubscriptionCancel != nil)) {
		return
	}
	if a.sessionSubscriptionCancel != nil {
		a.sessionSubscriptionCancel()
		a.sessionSubscriptionCancel = nil
	}
	a.sessionSubscriptionGeneration++
	a.conversationMetricsRead = conversationMetricsRead{}
	generation := a.sessionSubscriptionGeneration
	a.sessionSubscriptionScope = slices.Clone(scope)
	a.releaseUnrequestedSessionProjections(scope)
	a.markSessionDetailsLoading(scope)

	if a.win == nil {
		snapshot, err := a.service.Snapshot(a.ctx, scope...)
		if err != nil {
			for _, id := range scope {
				a.sessionDetailsLoaded(id)
			}
			a.setError(err.Error())
			return
		}
		a.apply(snapshot)
		return
	}

	ctx, cancel := context.WithCancel(a.ctx)
	a.sessionSubscriptionCancel = cancel
	window, service, captured := a.win, a.service, slices.Clone(scope)
	go func() {
		events, err := service.Subscribe(ctx, captured...)
		if err != nil {
			if ctx.Err() != nil {
				cancel()
				return
			}
			cancel()
			window.Update(func() {
				if a.closed || generation != a.sessionSubscriptionGeneration {
					return
				}
				a.sessionSubscriptionCancel = nil
				for _, id := range captured {
					a.sessionDetailsLoaded(id)
				}
				a.setError(err.Error())
			})
			return
		}
		dispatchSubscriptionEvents(ctx, events, window.Update, func(event contracts.Event) {
			if a.closed || generation != a.sessionSubscriptionGeneration {
				return
			}
			a.applyEvent(event)
		}, func(event contracts.Event) bool {
			return event.Kind != contracts.EventMessageDelta || slices.Contains(captured, event.SessionID)
		})
	}()
}

// captureSessionScope returns an immutable scope and the generation that owns
// it. Callers invoke it on the UI thread before starting backend work.
func (a *App) captureSessionScope() ([]string, uint64) {
	scope := a.sessionScopeIDs()
	if !slices.Equal(scope, a.sessionSubscriptionScope) || a.sessionSubscriptionGeneration == 0 {
		a.refreshSessionSubscription()
	}
	return slices.Clone(a.sessionSubscriptionScope), a.sessionSubscriptionGeneration
}

func (a *App) sessionGenerationCurrent(generation uint64, scope []string) bool {
	return !a.closed && generation == a.sessionSubscriptionGeneration && slices.Equal(scope, a.sessionSubscriptionScope)
}
