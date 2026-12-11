package designsystem

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

const (
	activityShimmerPeriod = 3400 * time.Millisecond
	activityShimmerFrame  = 33 * time.Millisecond
)

var activityShimmerShader = shader.MustCompile(`package main

var Center float
var Peak vec3

func ColorEffect(pos vec2, color vec4) vec4 {
	x := pos.x / rectSize().x
	distance := abs(mod(x - Center + 1.5, 3.0) - 1.5)
	amount := max(0.0, 1.0 - distance / 0.36)
	return vec4(mix(color.rgb, Peak * color.a, amount), color.a)
}
`)

// ActivityShimmer recolors the laid-out label's pixels, including any ellipsis.
// Repaint only the label animation without scheduling transcript rebuilds.
func ActivityShimmer(label ui.Element, peak style.Color) {
	c := ui.Current()
	if c.Instant() {
		return
	}
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	start := *ui.Local(label, "shimmer-start", c.Now)
	label.Effect(activityShimmer{start: start, peak: peak})
}

type activityShimmer struct {
	start time.Time
	peak  style.Color
}

func (activityShimmer) EffectMargin() ui.Point { return ui.Point{} }

func (s activityShimmer) PaintEffect(p *ui.Painter, box ui.Rect, content *ui.Bitmap, inset ui.Point) {
	p.RepaintAfter(activityShimmerFrame)
	elapsed := max(p.Now().Sub(s.start), 0) % activityShimmerPeriod
	phase := float32(elapsed) / float32(activityShimmerPeriod)
	activityShimmerShader.Effect(shader.Options{Uniforms: map[string]any{
		"Center": -2.5 + phase*6,
		"Peak":   [3]float32{float32(s.peak.R) / 255, float32(s.peak.G) / 255, float32(s.peak.B) / 255},
	}}).PaintEffect(p, box, content, inset)
}
