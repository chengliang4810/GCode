package desktop

import (
	"context"
	"errors"
	"time"

	"gcode/internal/contracts"

	"github.com/egoist/mygo/ui"
)

// A split divider follows the pointer directly: the width the pointer asks
// for is the width the pane shows. Pushing the seam past one of its limits
// plays a single short bounce, unless the caller closes a collapsible pane
// after the pointer crosses its minimum width.
const (
	resizeBounceDuration = 220 * time.Millisecond
	resizeBounceTravel   = float32(5)
	resizeBounceOutShare = float32(0.32)
	resizeBounceFrame    = 16 * time.Millisecond
)

// resizeEdge is the limit a drag pushed past.
type resizeEdge int

const (
	resizeEdgeNone resizeEdge = iota
	resizeEdgeMin
	resizeEdgeMax
)

// splitResize carries the resize feel of one split divider. held is the limit
// the pointer pushes past now, which latches so a held edge bounces once.
// A pulse, once started, plays to the end even after the pointer comes back
// inside: cutting it short would snap the seam by the travel it had left.
// painted is the bounce the last frame added; a drag sample takes it back out,
// so the bounce stays a picture and never enters the width the app keeps.
type splitResize struct {
	held    resizeEdge
	bounced resizeEdge
	started time.Time
	painted float32
	// dragging is true on a frame whose pointer move changed the size, so
	// Escape knows a drag is in flight.
	dragging bool
}

// A drag is a preview. Only release changes a preference, and only a
// successful write of the latest release retires the pending widths.
type paneDragOrigin struct {
	known bool
	width paneDirty
}

func (a *App) beginPaneDrag(width paneDirty) {
	a.dragOrigin = paneDragOrigin{known: true, width: width}
}

type paneWidthChanges struct {
	changed               paneDirty
	sidebar, right, files float64
	request               string
}

func (w paneWidthChanges) apply(settings *contracts.Settings) bool {
	changed := false
	for _, field := range []struct {
		flag  paneDirty
		value float64
		dst   *float64
	}{
		{paneSidebar, w.sidebar, &settings.SidebarWidth},
		{paneRight, w.right, &settings.RightPaneWidth},
		{paneFiles, w.files, &settings.FilesWidth},
	} {
		if w.changed&field.flag != 0 && *field.dst != field.value {
			*field.dst = field.value
			changed = true
		}
	}
	return changed
}

// The UI queue is cancelled on close. Rebase only released dividers on a
// fresh snapshot, including writes the host has accepted but not yet echoed.
func (a *App) flushPaneWidths(ctx context.Context, w paneWidthChanges) error {
	for range 3 {
		snapshot, err := a.service.Snapshot(ctx)
		if err != nil {
			return err
		}
		if !w.apply(&snapshot.Settings) {
			return nil
		}
		err = a.service.UpdateSettings(ctx, contracts.UpdateSettings{Settings: &snapshot.Settings})
		if !errors.Is(err, contracts.ErrSettingsChanged) {
			return err
		}
	}
	return contracts.ErrSettingsChanged
}

// endPaneDrag ends the drag in flight, whether it committed, was given up or
// stepped by the keyboard: Escape never restores a size from an earlier drag.
func (a *App) endPaneDrag() {
	a.dragOrigin = paneDragOrigin{}
}

// cancelPaneDrag puts every pane a live drag moved back where that drag
// started, for Escape. It reports whether any pane had a drag to cancel.
func (a *App) cancelPaneDrag() bool {
	origin := a.dragOrigin
	if !origin.known {
		return false
	}
	a.dragOrigin = paneDragOrigin{}
	if a.restorePaneSplit != nil {
		a.restorePaneSplit()
		a.restorePaneSplit = nil
	}
	// A seam gesture still held is over as well: nothing keeps following the
	// pointer once Escape has put the layout back.
	a.seamDrag = shellSeamDrag{}
	a.paneSeam = paneSeamGesture{}
	a.clearSettledRects()
	a.sidebarResize.dragging = false
	a.rightResize.dragging = false
	a.filesResize.dragging = false
	switch origin.width {
	case paneSidebar:
		a.sidebarWidth = float32(a.state.Settings.SidebarWidth)
		a.sidebarContentWidth = a.sidebarWidth
	case paneRight:
		a.rightWidth = float32(a.state.Settings.RightPaneWidth)
	case paneFiles:
		a.filesWidth = float32(a.state.Settings.FilesWidth)
	}
	// The columns and the shell take the restored sizes on the next frame.
	a.markShellLayout()
	a.refreshPanelLayout()
	return true
}

// paint is the size the divider shows this frame: the size the app keeps,
// plus the bounce still playing at the limit the pointer pushed past.
func (r *splitResize) paint(size float32, reduced bool) float32 {
	c := ui.Current()
	r.painted = 0
	if r.started.IsZero() || reduced {
		return size
	}
	elapsed := c.Now().Sub(r.started)
	if elapsed >= resizeBounceDuration {
		r.started = time.Time{}
		return size
	}
	r.painted = resizeBounceOffset(r.bounced, float32(elapsed)/float32(resizeBounceDuration))
	return size + r.painted
}

// observe takes one drag sample: requested is the size the pointer asked for,
// with the bounce of the last frame taken back out. It keeps the size inside
// its limits and starts a bounce when the pointer newly pushes past one.
func (r *splitResize) observe(requested, minimum, maximum float32, reduced bool) float32 {
	c := ui.Current()
	edge := resizeEdgeNone
	switch {
	case requested < minimum:
		edge = resizeEdgeMin
	case requested > maximum:
		edge = resizeEdgeMax
	}
	r.dragging = true
	previous := r.held
	r.held = edge
	if edge != resizeEdgeNone && edge != previous && !reduced {
		r.bounced, r.started = edge, c.Now()
	}
	return min(max(requested, minimum), maximum)
}

// reset forgets a bounce whose pane is not on screen: a pane hidden and
// shown again must bounce at its limit the next time the pointer pushes
// there.
func (r *splitResize) reset() { *r = splitResize{} }

// resizeBounceOffset is the bounce at an edge: a rounded pulse that eases out
// to its travel and home again, with no jolt at either join.
func resizeBounceOffset(edge resizeEdge, progress float32) float32 {
	progress = min(max(progress, 0), 1)
	magnitude := float32(0)
	if progress < resizeBounceOutShare {
		magnitude = smoothstep(progress / resizeBounceOutShare)
	} else {
		magnitude = 1 - smoothstep((progress-resizeBounceOutShare)/(1-resizeBounceOutShare))
	}
	magnitude *= resizeBounceTravel
	if edge == resizeEdgeMin {
		return -magnitude
	}
	return magnitude
}

// smoothstep eases t from 0 to 1 with no velocity at either end.
func smoothstep(t float32) float32 {
	t = min(max(t, 0), 1)
	return t * t * (3 - 2*t)
}
