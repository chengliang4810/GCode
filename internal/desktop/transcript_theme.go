package desktop

import (
	"time"

	"gcode/internal/design"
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
	fontSize := design.TextSize(design.TextBase)
	codeFont := design.MonoFont(a.state.Settings.Appearance.CodeFont)
	a.md.Theme = &markdown.Theme{
		FontSize: fontSize, Font: design.Font(a.state.Settings.Appearance.Font),
		CodeFont: codeFont, CodeSize: float32(a.state.Settings.Appearance.CodeFontSize) / fontSize,
		InlineCodeSize: 1,
		Link:           a.palette.Accent, LinkWeight: 500, BlockSpacing: 12 / fontSize, CodeBlockRadius: design.PanelRadius,
		LineHeight: 1.75, CodeLineHeight: 1.5,
	}
	for i, size := range []float32{design.TextXL, design.TextLarge, design.TextBase, design.TextBase, design.TextBase, design.TextBase} {
		size = design.TextSize(size)
		weight := 600
		switch i {
		case 4:
			weight = 500
		case 5:
			weight = 400
		}
		a.md.Theme.Headings[i] = markdown.HeadingStyle{
			Size: size / fontSize, Weight: style.Weight(weight), Top: 24 / fontSize, Bottom: 16 / fontSize,
		}
	}
	code := markdown.DefaultCodeColors()
	code.Text = a.palette.Text
	for kind, role := range map[syntax.TokenKind]string{syntax.TokenKeyword: "keyword", syntax.TokenString: "string", syntax.TokenComment: "comment", syntax.TokenNumber: "number", syntax.TokenFunction: "function", syntax.TokenType: "type"} {
		if color, ok := a.palette.Syntax[role]; ok {
			code.Tokens[kind].Color = color
		}
	}
	a.md.Theme.CodeColors = code
	a.md.Theme.CodeBlockBackground = a.palette.Card
	a.md.Theme.CodeBlockBorder = a.palette.Border
	a.md.Theme.CodeBackground = a.palette.CodeWash
	a.md.Theme.TableBorder = a.palette.Border
	a.md.Theme.TableHeader = a.palette.Card
	userTheme := *a.md.Theme
	a.userMD.Theme = &userTheme
	a.configureMathMarkdown()
	a.userMD.Block = a.userMarkdownBlock
}
