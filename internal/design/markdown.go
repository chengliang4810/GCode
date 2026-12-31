package design

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

// Keep tabs in the source and let the framework shape their tab stops. The
// same language definition drives the file editor and conversation code.
func MarkdownCodeBlock(block *markdown.CodeBlockView) {
	setCodeTabs(block)
	markdown.DefaultCodeBlock(block)
}

func setCodeTabs(block *markdown.CodeBlockView) {
	tabSize := 4
	if language := editor.LanguageNamed(block.Language); language != nil && language.TabSize > 0 {
		tabSize = language.TabSize
	}
	block.TabSize = float32(tabSize)
}

func (t Tokens) ReplyText() s.Color {
	return t.Readable(t.Text.Alpha(.86).Over(t.Background))
}

func (t Tokens) ReplyInlineCode() s.Color {
	return ReadableOn(t.Text.Alpha(.9).Over(t.Background), t.CodeWash.Over(t.Background))
}

func (t Tokens) TranscriptSecondary() s.Color {
	ink := t.Text.Alpha(.68).Over(t.Background)
	return ReadableOn(ink, t.TranscriptCodeSurface())
}

func (t Tokens) TranscriptCodeSurface() s.Color {
	return t.transcriptCodeTint().Over(t.Background)
}

func (t Tokens) transcriptCodeTint() s.Color {
	alpha := float32(.035)
	if t.Dark {
		alpha = .05
	}
	return t.Text.Alpha(alpha)
}

// On glass, flattening against the opaque theme background can make the
// block disappear into the window. Tint the actual pane and check the ink
// against the least favorable backdrop allowed through the shell.
func (t Tokens) FrostedReplyCode(theme *markdown.Theme, surface string) {
	backdrop := s.Hex("#000000")
	if t.Dark {
		backdrop = s.Hex("#ffffff")
	}
	theme.CodeBlockBackground = t.transcriptCodeTint()
	fill := theme.CodeBlockBackground.Over(Glass(t, surface, true).Over(backdrop))
	theme.Muted = ReadableOn(theme.Muted, fill)
	// User messages share the initial palette but have an opaque code card.
	code := *theme.CodeColors
	code.Text = ReadableOn(code.Text, fill)
	native := t.UI()
	for i, token := range code.Tokens {
		if token.Color.IsSet() {
			code.Tokens[i].Color = ReadableOn(native.Resolve(token.Color), fill)
		}
	}
	theme.CodeColors = &code
}

// Keep the copy button in the focus order and reserve its space even while hidden.
func TranscriptCodeBlock(block *markdown.CodeBlockView, theme *markdown.Theme) {
	setCodeTabs(block)
	label := "Code"
	if block.Language != "" {
		label += ", " + block.Language
	}
	ui.Column().Group().Role(ui.RoleGroup).Label(label).Style(s.Background(theme.CodeBlockBackground), s.BorderWidth(1), s.BorderColor(theme.CodeBlockBorder), s.Radius(theme.CodeBlockRadius), s.Overflow(s.Clip)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(4), s.Padding(5, 6, 0, 12)).Children(func() {
			ui.Text(block.Language).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(TextSize(TextSmall)), s.TextColor(theme.Muted)).Unselectable()
			c := ui.Current()
			block.CopyButton().Style(s.NoShrink(true), s.Opacity(func() float32 {
				if pref := c.Preferences(); pref.Hover() && pref.Pointer != ui.PointerCoarse {
					return 0
				}
				return 1
			}), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1)))
		})
		block.Body()
	})
}
