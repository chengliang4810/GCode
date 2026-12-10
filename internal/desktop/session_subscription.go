package desktop

import (
	"context"
	"maps"
	"slices"
	"time"

	"gcode/internal/contracts"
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
	contracts.Command
	sessionScopeCapture
	finished func(error) bool
}

// sessionScopeIDs is computed on the UI thread from the current central
// conversation and the workspace surfaces that can render conversation data.
// The returned slice is owned by the caller and can be captured by a worker.
func (a *App) sessionScopeIDs() []string {
	capacity := 1
	if a.workspace != nil {
		capacity += len(a.workspace.VisibleSessionIDs())
	}
	ids := make([]string, 0, capacity)
	if a.sessionID != "" {
		ids = append(ids, a.sessionID)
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
	for id := range a.predictions {
		if !requested[id] {
			a.clearPrediction(id)
		}
	}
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
	for id, view := range a.trajectoryViews {
		if requested[id] || view == nil {
			continue
		}
		// Keep search and fold state, but drop the potentially large diagnostic
		// projection when its session is no longer visible.
		view.data = contracts.ModelTrajectory{}
		view.copies = nil
		view.searchText = nil
		view.toolText = nil
		view.loaded = false
		view.loading = false
		view.error = ""
	}
	if cachedSession := a.transcriptCache.session; cachedSession != "" && cachedSession != a.sessionID {
		a.transcriptCache = transcriptCache{}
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
	}
}

// sessionDetailsLoaded drops the pending marks of one session, whose detail
// load just settled or failed.
func (a *App) sessionDetailsLoaded(id string) {
	delete(a.sessionDetailsLoading, id)
	delete(a.sessionDetailsLoadingSince, id)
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

// sessionDetailsLoadingPlaceholder reports whether the pane must still hold
// its resting layout this frame. It schedules the repaint that reveals the
// loading state, so the decision stays in one place for every transcript.
func (a *App) sessionDetailsLoadingPlaceholder(c *ui.Context, id string) bool {
	if !a.sessionDetailsLoadingPending(id) {
		return false
	}
	since := a.sessionDetailsLoadingSince[id]
	c.After(max(sessionDetailsRevealDelay-a.now().UTC().Sub(since), time.Millisecond))
	return true
}

// sessionDetailsLoadingOpacity fades the revealed loading state in from the
// same mark, and keeps repainting until it is opaque.
func (a *App) sessionDetailsLoadingOpacity(c *ui.Context, id string) float32 {
	since, marked := a.sessionDetailsLoadingSince[id]
	if !marked {
		return 1
	}
	opacity := activityRevealProgress(since.Add(sessionDetailsRevealDelay), a.now().UTC(), a.reduceMotion(c), sessionDetailsRevealFade, activityRowRevealEase)
	if opacity < 1 {
		c.After(activityMotionFrame)
	}
	return opacity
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
			a.errorText = err.Error()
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
				a.errorText = err.Error()
			})
			return
		}
		dispatchSubscriptionEvents(ctx, events, window.Update, func(event contracts.Event) {
			if a.closed || generation != a.sessionSubscriptionGeneration {
				return
			}
			a.applyEvent(event)
		}, func(event contracts.Event) bool {
			return event.Kind != "message.delta" || slices.Contains(captured, event.SessionID)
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
