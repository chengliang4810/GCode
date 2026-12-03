package designsystem

import (
	"gcode/internal/design"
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
func ComposerTriggerHeight(c *ui.Context) float32 {
	return buttonHeight(c)
}

// ComposerTrigger creates the shared model/reasoning trigger surface. Labels,
// values, tooltips, children and actions remain with the calling page.
func ComposerTrigger(c *ui.Context, variant ComposerTriggerVariant, active bool, hover ui.Color) ui.Element {
	s := design.ComposerTrigger()
	b := ui.ButtonBase(c).Height(ComposerTriggerHeight(c)).
		Padding(s.PaddingY, s.PaddingX).Radius(s.Radius).MinWidth(s.MinWidth).AlignItems(ui.Center)
	switch variant {
	case ComposerModelTrigger:
		b.MaxWidth(s.ModelMaxWidth).Shrink(s.ModelShrink).Gap(s.ModelGap).FontWeight(s.ModelFontWeight)
	case ComposerReasoningTrigger:
		b.MaxWidth(s.ReasoningMaxWidth).Shrink(s.ReasoningShrink).Gap(s.ReasoningGap)
	}
	if active || b.Hovered() {
		b.Background(hover)
	}
	return b
}
