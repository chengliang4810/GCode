package designsystem

import (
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
	// TODO(mygo 1.0): .Height(ComposerTriggerHeight()) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(s.PaddingY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(s.Radius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .MinWidth(s.MinWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	b := ui.ButtonBase().Style(style.Height(ComposerTriggerHeight()), style.Padding(s.PaddingY, s.PaddingX), style.Radius(s.Radius), style.MinWidth(s.MinWidth), style.Align(style.Center))
	switch variant {
	case ComposerModelTrigger:
		// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MaxWidth is an attribute now: put s.MaxWidth(…) in the element's Style, given a signal or a function of the state
		b.MaxWidth(s.ModelMaxWidth).Shrink(s.ModelShrink).Gap(s.ModelGap).FontWeight(s.ModelFontWeight)
	case ComposerReasoningTrigger:
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MaxWidth is an attribute now: put s.MaxWidth(…) in the element's Style, given a signal or a function of the state
		b.MaxWidth(s.ReasoningMaxWidth).Shrink(s.ReasoningShrink).Gap(s.ReasoningGap)
	}
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if active || b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(hover)
	}
	return b
}
