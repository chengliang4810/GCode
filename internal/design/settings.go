package design

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	// SettingsPageTokens defines the outer frame shared by every settings section.
	// Section-specific cards, forms and columns live inside this frame.
)

type SettingsPageTokens struct {
	MaxWidth, PaddingTop, PaddingX, PaddingBottom, Gap              float32
	HeadingSize, HeadingLineHeight, WideHeadingSize, WideBreakpoint float32
	WideHeadingLineHeight                                           float32
	HeadingWeight                                                   int
	HeadingInset, HeadingBottomMargin                               float32
}

func SettingsPage() SettingsPageTokens {
	return SettingsPageTokens{
		MaxWidth: 1200, PaddingTop: 54, PaddingX: 40, PaddingBottom: 48, Gap: 16,
		HeadingSize: TextTitle, HeadingLineHeight: 32, HeadingWeight: 600,
		WideHeadingSize: TextTitleLarge, WideHeadingLineHeight: 36, WideBreakpoint: 1024,
		HeadingInset: 8, HeadingBottomMargin: 8,
	}
}

// Heading builds the one settings page title. It picks the narrow or wide
// size from the window width, keeps the fixed leading that the frame sizes
// around, and balances the lines so a long section name never leaves its last
// line holding a single word.
func (s SettingsPageTokens) Heading(text, label string) ui.Element {
	c := ui.Current()
	size, lineHeight := s.HeadingSize, s.HeadingLineHeight
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	if width, _ := c.Size(); width >= s.WideBreakpoint {
		size = s.WideHeadingSize
		lineHeight = s.WideHeadingLineHeight
	}
	// TODO(mygo 1.0): .FontSize(TextSize(size)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .FontWeight(s.HeadingWeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontWeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .FixedLineHeight(lineHeight + TextSize(size) - size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FixedLineHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Margin(s.HeadingInset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Text(text).Label(label).
		Style(style.FontSize(TextSize(size)), style.FontWeight(style.Weight(s.HeadingWeight)), style.FixedLineHeight(lineHeight+TextSize(size)-size), style.Margin(0, s.HeadingInset, s.HeadingBottomMargin, s.HeadingInset), style.Balance(true))
}
