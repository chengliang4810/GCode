package desktop

import (
	"time"

	"gcode/internal/design"
	"gcode/internal/i18n"
	"github.com/egoist/mygo/style"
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
	base := design.TextSize(design.TextBase)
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
		FontSize: base, Font: design.TranscriptFont(settings.Font, i18n.Native(a.state.Settings.General.Language)), Text: p.Text, Muted: p.TranscriptSecondary(), Strong: p.Text, StrongWeight: 600,
		CodeFont: design.MonoFont(settings.CodeFont), CodeSize: codeSize / base, InlineCodeSize: 1,
		Link: p.Readable(p.Accent), LinkWeight: 500, BlockSpacing: 12 / base,
		LineHeight: 1.75, CodeLineHeight: 1.5, CodeColors: code, CodeBackground: p.CodeWash,
		CodeBlockBackground: fill, CodeBlockRadius: design.PanelRadius, CodeBlockPadding: 14 / base,
		TableBorder: p.Border, TableHeader: p.Card,
	}
	weight := [...]style.Weight{600, 600, 600, 600, 500, 400}
	for i, size := range [...]float32{design.TextXL, design.TextLarge, design.TextBase, design.TextBase, design.TextBase, design.TextBase} {
		user.Headings[i] = markdown.HeadingStyle{Size: design.TextSize(size) / base, Weight: weight[i], Color: p.Text, Top: 24 / base, Bottom: 16 / base}
	}
	reply := *user
	reply.FontSize = design.TextSize(design.TextLarge)
	reply.LineHeight = 1.7
	reply.Text = p.ReplyText()
	reply.BlockSpacing, reply.ItemSpacing = .85, .30
	reply.ListIndent = 1.6 * base / reply.FontSize
	reply.CodeSize = codeSize / reply.FontSize
	reply.CodeLineHeight = 1.6
	reply.CodeBlockPadding = 14 / reply.FontSize
	if a.frosted() {
		p.FrostedReplyCode(&reply, settings.Surface)
	}
	reply.InlineCodeSize = max(.88, design.MinTextSize/reply.FontSize)
	reply.Code = p.ReplyInlineCode()
	for i, size := range [...]float32{1.3, 1.15, 1.05, 1.05, 1.05, 1.05} {
		reply.Headings[i] = markdown.HeadingStyle{Size: size, Weight: 600, Color: p.Text, Top: 1.7, Bottom: .4}
	}
	a.md.Theme, a.userMD.Theme = &reply, user
	a.configureMathMarkdown()
	a.userMD.Block = a.userMarkdownBlock
}
