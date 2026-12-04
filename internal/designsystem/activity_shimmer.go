package designsystem

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	activityShimmerPeriod    = 3400 * time.Millisecond
	activityShimmerFrame     = 33 * time.Millisecond
	activityShimmerHalfWidth = float32(0.36)
	activityShimmerStrip     = float32(2)
)

// ActivityShimmer overlays a moving highlight on a single-line activity label.
// Repaint only the label animation without scheduling transcript rebuilds.
func ActivityShimmer(c *ui.Context, label ui.Element, caption string, size float32, weight int, base, peak ui.Color) {
	if caption == "" || c.Instant() {
		return
	}
	span := ui.Span{Text: caption, Font: c.Theme().Font, Size: size, Weight: weight}
	advance, height := c.MeasureText(0, span)
	if advance <= 0 {
		return
	}
	now := c.Now()
	start := *ui.Local(label, "shimmer-start", func() time.Time { return now })
	ellipsis := span
	ellipsis.Text = "…"
	ellipsisWidth, _ := c.MeasureText(0, ellipsis)
	label.DrawOver(func(p *ui.Painter, r ui.Rect) {
		width := advance
		if r.W < advance {
			// Leave the text element's trailing ellipsis intact.
			width = r.W - ellipsisWidth
		}
		if width <= 0 {
			return
		}
		p.After(activityShimmerFrame)
		phase := activityShimmerPhase(start, p.Now())
		y := r.Y + (r.H-height)/2
		for x := float32(0); x < width; x += activityShimmerStrip {
			amount := activityShimmerAmount((x+activityShimmerStrip/2)/width, phase)
			if amount <= 0.001 {
				continue
			}
			p.Clip(ui.Rect{X: r.X + x, Y: r.Y, W: min(activityShimmerStrip, width-x), H: r.H}, 0, func() {
				ink := span
				ink.Color = base.Mix(peak, amount)
				p.RichText(r.X, y, 0, ink)
			})
		}
	})
}

// activityShimmerPhase folds the elapsed time into the sweep's cycle.
func activityShimmerPhase(start time.Time, now time.Time) float32 {
	if start.IsZero() {
		return 0
	}
	elapsed := now.Sub(start)
	if elapsed < 0 {
		return 0
	}
	f := float32(elapsed) / float32(activityShimmerPeriod)
	return f - float32(int(f))
}

// activityShimmerAmount samples the sweeping highlight at x, in units of the
// title's width: a triangular peak half a shoulder wide, repeated every
// three widths, as the board's measured recipe.
func activityShimmerAmount(x float32, phase float32) float32 {
	center := -2.5 + max(0, min(phase, 1))*6
	amount := float32(0)
	for step := -2; step <= 2; step++ {
		at := center + float32(step)*3
		distance := x - at
		if distance < 0 {
			distance = -distance
		}
		amount = max(amount, max(0, min(1-distance/activityShimmerHalfWidth, 1)))
	}
	return amount
}
