package design

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Interface sizes follow Alma’s text-ui hierarchy at its 13 px default.
// Preferences shift every level by the same pixel delta and never push it
// below MinTextSize: the 10 px level is gone, and the levels that end up on
// the floor at a small interface font keep their order through weight and
// gray level rather than through a smaller size. Code and terminal text render
// user content, not interface copy, and keep their own ranges.
const (
	TextSmall      float32 = 11
	TextCaption    float32 = 12
	TextNavigation float32 = 12.5
	TextBase       float32 = 13
	TextLarge      float32 = 15
	TextXL         float32 = 17
	TextTitle      float32 = 23
	TextTitleLarge float32 = 29
)

// MinTextSize is the smallest pixel size an interface text level may render
// at. TestInterfaceTextLevelsMeetPixelFloor keeps every level above it.
const MinTextSize float32 = 11

// TextSize maps an interface text level onto the current interface font size.
// The level keeps its pixel distance from the 13 px default and never drops
// below MinTextSize, so a small interface font makes the lower levels share
// the floor instead of shrinking past it.
func TextSize(size float32) float32 {
	// The desktop remounts the shell when the font or system scale changes.
	return textSize(ui.Untrack(ui.Current().Theme).FontSize, size)
}

// textSize is the pure form of TextSize, so the floor is checkable without a
// window.
func textSize(base, size float32) float32 {
	if base <= 0 {
		base = UIFontSize
	}
	return max(size+base-UIFontSize, MinTextSize)
}

func (t Tokens) NavigationText() style.Color {
	return ReadableOn(t.TranscriptSecondary(), SidebarTone(t).Over(t.Shell))
}
