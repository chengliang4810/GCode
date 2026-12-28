package designsystem

import (
	"time"

	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ComposerTriggerVariant selects the semantic geometry used by the model and
// reasoning triggers in the composer.
type ComposerTriggerVariant uint8

const (
	ComposerModelTrigger ComposerTriggerVariant = iota
	ComposerReasoningTrigger
)

// ComposerTriggerHeight is the shared single-line height used by composer
// triggers and the surrounding composer layout.
func ComposerTriggerHeight() float32 {
	return buttonHeight()
}

// ComposerTrigger creates the shared model/reasoning trigger surface. Labels,
// values, tooltips, children and actions remain with the calling page.
func ComposerTrigger(variant ComposerTriggerVariant, active bool, hover style.Color) ui.Element {
	s := design.ComposerTrigger()
	b := ui.ButtonBase().Style(style.Height(ComposerTriggerHeight), style.Padding(s.PaddingY, s.PaddingX), style.Radius(s.Radius), style.MinWidth(s.MinWidth), style.Align(style.Center))
	switch variant {
	case ComposerModelTrigger:
		b.Style(style.MaxWidth(s.ModelMaxWidth), style.Shrink(s.ModelShrink), style.Gap(s.ModelGap), style.FontWeight(style.Weight(s.ModelFontWeight)))
	case ComposerReasoningTrigger:
		b.Style(style.MaxWidth(s.ReasoningMaxWidth), style.Shrink(s.ReasoningShrink), style.Gap(s.ReasoningGap))
	}
	return b.Style(ControlFeedback(), style.When(active, style.Background(hover)), style.Hover(style.Background(hover)),
		style.Pressed(style.Background(style.Palette.SurfacePressed)))
}

// ComposerElevation draws outside the editor, leaving its caret and layout unchanged.
func ComposerElevation(p design.Tokens) style.Attr {
	shade := float32(.05)
	if p.Dark {
		shade = .16
	}
	shadow := func(alpha, blur float32) style.BoxShadow {
		return style.BoxShadow{Y: 4, Blur: blur, Color: style.RGBA(0, 0, 0, alpha)}
	}
	var transition style.Attr
	if !mountedPreferences().ReduceMotion {
		transition = ui.Animate(&ui.Transition{Animation: controlTransition.Animation, Shadow: true})
	}
	return style.Of(transition, style.Shadow(shadow(shade, 16)),
		style.Hover(style.Shadow(shadow(shade+.035, 20), style.BoxShadow{Spread: 1, Color: p.BorderStrong.Alpha(.55)})),
		style.FocusWithin(style.Shadow(shadow(shade+.045, 20), style.BoxShadow{Spread: 1, Color: p.Accent.Alpha(.75)})))
}

// Animate only the glyph inside the action group so its hit area stays put.
func ComposerActionGlyph(reduced bool, content func()) {
	if reduced {
		content()
		return
	}
	ui.Box().Style(
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 100 * time.Millisecond, Ease: ui.CubicBezier(.32, .72, 0, 1)}, Pose: true}),
		style.GroupPressed(style.Pose(style.Transform{ScaleX: 1.04, ScaleY: .88, Y: 1})),
	).Children(content)
}
