package design

import (
	"runtime"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Keep Latin text in the system face. DirectWrite skips an unavailable family.
func TranscriptFont(name, locale string) string {
	font := Font(name)
	if font != "" {
		return font
	}
	if runtime.GOOS == "windows" && locale == "zh-Hans" {
		return "system-ui, Noto Sans SC"
	}
	return "system-ui"
}

// ApplyReferenceTypography preserves the frozen renderer's platform defaults.
// GPUI's Windows shaper always installs a Typography object, even when empty;
// This changes kerning and common ligatures compared with MyGo's skipped
// Typography call. The public kern=0 feature matches those explicit defaults
// without changing font files, font sizes, or other platforms' shapers.
func ApplyReferenceTypography() {
	c := ui.Current()
	if features := ReferenceFontFeatures(); features != "" {
		c.Root().Style(style.FontFeatures(features))
	}
}

// ReferenceFontFeatures lets standalone measurements match the root's typography.
func ReferenceFontFeatures() string {
	if runtime.GOOS == "windows" {
		return "kern=0"
	}
	return ""
}
