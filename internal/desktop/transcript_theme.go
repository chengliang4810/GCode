package desktop

import (
	"time"

	"gcode/internal/design"
	"gcode/internal/i18n"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/syntax"
)

func (a *App) prepareTranscriptMarkdown() {
	a.md.ShareSelection = true
	a.md.Reveal = &markdown.Reveal{Unit: markdown.ByWord, CatchUp: 120 * time.Millisecond, Fade: 160 * time.Millisecond}
	if a.reduceMotion() {
		a.md.Reveal = &markdown.Reveal{Unit: markdown.AtOnce, Fade: -1}
	}
	a.userMD.ShareSelection = true
	p := a.palette
	settings := a.state.Settings.Appearance
	base := float32(settings.TranscriptFontSize)
	if a.textScale > 0 {
		base *= a.textScale
	}
	base = max(design.MinTextSize, base)
	lineHeight, spacing := float32(1.74), float32(.85)
	switch settings.TranscriptDensity {
	case "compact":
		lineHeight, spacing = 1.58, .55
	case "relaxed":
		lineHeight, spacing = 1.92, 1.15
	}
	codeSize := float32(settings.CodeFontSize)
	code := markdown.DefaultCodeColors()
	code.Text = p.Text
	fill := p.TranscriptCodeSurface()
	for kind, role := range map[syntax.TokenKind]string{syntax.TokenKeyword: "keyword", syntax.TokenString: "string", syntax.TokenComment: "comment", syntax.TokenNumber: "number", syntax.TokenFunction: "function", syntax.TokenType: "type"} {
		if color, ok := p.Syntax[role]; ok {
			code.Tokens[kind].Color = design.ReadableOn(color, fill)
		}
	}
	user := &markdown.Theme{
		FontSize: base, Font: design.TranscriptFont(settings.TranscriptFont, i18n.Native(a.state.Settings.General.Language)), Text: p.Text, Muted: p.TranscriptSecondary(), Strong: p.Text, StrongWeight: 600,
		CodeFont: design.MonoFont(settings.CodeFont), CodeSize: codeSize / base, InlineCodeSize: max(14.0/15, design.MinTextSize/base), InlineCodePadding: 4 / base,
		Link: p.Readable(p.Accent), LinkWeight: 500, BlockSpacing: spacing, ItemSpacing: .30,
		LineHeight: lineHeight, CodeLineHeight: 1.6, CodeColors: code, CodeBackground: p.CodeWash,
		CodeBlockBackground: fill, CodeBlockBorder: p.Border, CodeBlockRadius: 8, CodeBlockPadding: 12 / base,
		QuoteBackground: p.CodeWash, QuoteText: p.TranscriptSecondary(),
		TableBorder: p.Border, TableHeader: p.Card,
	}
	for i, size := range [...]float32{1.28, 1.16, 1.07, 1, 1, 1} {
		user.Headings[i] = markdown.HeadingStyle{Size: size, Weight: 600, Color: p.Text, Top: .9, Bottom: .35}
	}
	reply := *user
	reply.Text = p.ReplyText()
	if a.frosted() {
		p.FrostedReplyCode(&reply, settings.Surface)
	}
	reply.Code = p.ReplyInlineCode()
	a.md.Theme, a.userMD.Theme = &reply, user
	a.configureMathMarkdown()
	a.userMD.Block = a.userMarkdownBlock
}
