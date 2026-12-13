package desktop

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const activityFoldDuration = 140 * time.Millisecond

// BoardUI task-tree cadence: a slow light sweep keeps the active group's
// summary legible, while each newly appended row reveals quickly enough to
// read as a continuous log rather than a stack of discrete pop-ins.
const (
	activityRowRevealDuration  = 360 * time.Millisecond
	activityConnectorDuration  = 480 * time.Millisecond
	activityStaggerSteps       = 3
	activityRowStagger         = 65 * time.Millisecond
	activityRevealLift         = float32(4)
	activityMotionFrame        = 16 * time.Millisecond
	activityRevealSettleBuffer = 2 * time.Second
)

var (
	activityRowRevealEase = ui.CubicBezier(0.16, 1, 0.3, 1)
	activityConnectorEase = ui.CubicBezier(0.22, 1, 0.36, 1)
)

var activityFoldAnimation = ui.Animation{
	Duration: activityFoldDuration,
	Ease:     ui.CubicBezier(0, 0, .58, 1),
}

// transcriptScroll keeps the last visible row and accepts navigation requests
// from outside the list. Native elements belong to the mounted list.
type transcriptScroll struct {
	request *ui.Signal[transcriptJump]
	metrics *ui.Signal[transcriptViewport]
	anchor  string
	applied uint64
}

type transcriptJump struct {
	revision uint64
	row      int
	align    style.Alignment
	end      bool
}

type transcriptViewport struct {
	bounds      ui.Rect
	first, last int
	atEnd       bool
}

func newTranscriptScroll() *transcriptScroll {
	return &transcriptScroll{
		request: ui.NewSignal(transcriptJump{}),
		metrics: ui.NewSignal(transcriptViewport{atEnd: true}),
	}
}

func (s *transcriptScroll) jump(row int, align style.Alignment, end bool) {
	if s != nil {
		s.request.Update(func(old transcriptJump) transcriptJump {
			return transcriptJump{revision: old.revision + 1, row: row, align: align, end: end}
		})
	}
}

func (s *transcriptScroll) viewport() transcriptViewport {
	return s.metrics.Get()
}

type activityFoldMotion struct {
	hold     func()
	alignTop func()
}

func (a *App) transcriptList(scroll *transcriptScroll, rows func() []conversationRow, render func(int)) *ui.ListElement[conversationRow, string] {
	c := ui.Current()
	selection := a.linkSelection
	smooth := !a.reduceMotion()
	var foldUntil time.Time
	var list *ui.ListElement[conversationRow, string]
	motion := activityFoldMotion{
		hold: func() {
			if list.AtEnd() {
				// The fold already animates height. Following each intermediate
				// height with a second spring would move the last reply.
				if smooth {
					foldUntil = c.Now().Add(activityFoldDuration)
					list.FollowAnimation(ui.Animation{Duration: activityFoldDuration, Ease: func(float32) float32 { return 1 }})
				}
				list.ScrollToEnd()
			} else {
				list.HoldPlace()
			}
		},
		alignTop: func() {
			first, _ := list.Visible()
			list.ScrollTo(first, style.Start)
		},
	}
	list = ui.List(rows, func(row conversationRow) string { return row.Key }, func(_ conversationRow, row ui.ListRow) {
		previousMotion, previousSelection := a.activityMotion, a.linkSelection
		a.activityMotion, a.linkSelection = &motion, selection
		defer func() { a.activityMotion, a.linkSelection = previousMotion, previousSelection }()
		render(row.Index())
	}).FollowEnd()
	if smooth {
		list.FollowAnimation(ui.Smooth)
	}
	anchor := scroll.anchor
	if !scroll.metrics.Peek().atEnd && anchor != "" {
		for index, row := range ui.Untrack(rows) {
			if row.Key == anchor {
				list.ScrollTo(index, style.Start)
				break
			}
		}
	}
	ui.Watch(scroll.request.Get, func(target, _ transcriptJump) {
		if target.revision == scroll.applied {
			return
		}
		scroll.applied = target.revision
		if target.end {
			list.ScrollToEnd()
		} else {
			list.ScrollTo(target.row, target.align)
		}
	})
	var pending func()
	ui.OnCleanup(func() {
		if pending != nil {
			pending()
		}
	})
	list.DrawOver(func(_ *ui.Painter, bounds ui.Rect) {
		if !foldUntil.IsZero() && !c.Now().Before(foldUntil) {
			list.FollowAnimation(ui.Smooth)
			foldUntil = time.Time{}
		}
		first, last := list.Visible()
		next := transcriptViewport{bounds: bounds, first: first, last: last, atEnd: list.AtEnd()}
		items := ui.Untrack(rows)
		if first >= 0 && first < len(items) {
			scroll.anchor = items[first].Key
		}
		if pending != nil {
			pending()
			pending = nil
		}
		if next != scroll.metrics.Peek() {
			pending = c.After(0, func() {
				pending = nil
				scroll.metrics.Set(next)
			})
		}
	})
	return list
}

func (a *App) manualActivityFold(id string, open func() bool, parent string) func() {
	motion := a.activityMotion
	return func() {
		a.rememberActivityFold(id, open())
		if open() && parent != "" {
			a.rememberActivityFold(parent, true)
		}
		if motion != nil {
			motion.hold()
		}
	}
}

func styleActivityFold(panel ui.Element) {
	panel.Style(ui.Animate(&ui.Transition{Animation: activityFoldAnimation}), style.Enter(style.Collapse(true)), style.Exit(style.Collapse(true)))
}

// activityRowMotion carries one activity row's arrival animation: the row
// grows in over activityRowRevealDuration while its content fades and lifts
// with the branch leg of the slower connector draw.
type activityRowMotion struct {
	progress     float32
	content      float32
	incoming     float32
	continuation float32
	settled      bool
}

func activityRevealProgress(start time.Time, now time.Time, reduce bool, total time.Duration, ease ui.Easing) float32 {
	if start.IsZero() || reduce {
		return 1
	}
	elapsed := now.Sub(start)
	if elapsed <= 0 {
		return 0
	}
	if elapsed >= total {
		return 1
	}
	return ease(float32(elapsed) / float32(total))
}

// activityConnectorParts splits one arrival into the trunk's incoming draw
// and the branch leg that carries the row's content; the branch starts
// slightly before the incoming leg ends so the bend has no dead frame.
func activityConnectorParts(progress float32, hasPredecessor bool) (incoming, branch float32) {
	clamp01 := func(v float32) float32 { return max(0, min(v, 1)) }
	incomingStart, incomingEnd, branchStart := float32(0.45), float32(0.72), float32(0.68)
	if !hasPredecessor {
		incomingStart, incomingEnd, branchStart = 0, 0.62, 0.58
	}
	progress = clamp01(progress)
	incoming = clamp01((progress - incomingStart) / (incomingEnd - incomingStart))
	branch = clamp01((progress - branchStart) / (1 - branchStart))
	return incoming, branch
}

// activityContinuation lets the previous row's trunk grow toward a new
// arrival; the extension belongs to the next row's timing.
func activityContinuation(nextProgress float32) float32 {
	return max(0, min(nextProgress/0.45, 1))
}
