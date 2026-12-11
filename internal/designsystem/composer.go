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
	b := ui.ButtonBase().Style(style.Height(ComposerTriggerHeight), style.Padding(s.PaddingY, s.PaddingX), style.Radius(s.Radius), style.MinWidth(s.MinWidth), style.Align(style.Center))
	switch variant {
	case ComposerModelTrigger:
		b.Style(style.MaxWidth(s.ModelMaxWidth), style.Shrink(s.ModelShrink), style.Gap(s.ModelGap), style.FontWeight(style.Weight(s.ModelFontWeight)))
	case ComposerReasoningTrigger:
		b.Style(style.MaxWidth(s.ReasoningMaxWidth), style.Shrink(s.ReasoningShrink), style.Gap(s.ReasoningGap))
	}
	return b.Style(style.When(active, style.Background(hover)), style.Hover(style.Background(hover)))
}
