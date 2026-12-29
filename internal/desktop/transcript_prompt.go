package desktop

import (
	"strings"
	"unicode/utf8"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	"gcode/internal/linkui"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

type promptInlineRun struct {
	span  ui.Span
	link  string
	glyph string
}

func (a *App) userMarkdownBlock(document *parser.Document, index int) bool {
	// User bubbles have their own width and may clip folded content. Their
	// tables must not borrow the conversation width or escape as overlays.
	nested := a.nestedMarkdownTable
	a.nestedMarkdownTable = true
	defer func() { a.nestedMarkdownTable = nested }()
	if a.transcriptTableBlock(document, index) {
		return true
	}
	if a.promptMarkdownBlock(document, index) {
		return true
	}
	return a.linkMarkdownBlock(document, index, a.userMD.Theme, a.linkConfig(a.linkSource, "", ui.Current().OpenURL))
}

// Only paragraphs with actual reference links use this renderer. Code blocks
// and ordinary Markdown retain their existing renderer and selection behavior.
func (a *App) promptMarkdownBlock(document *parser.Document, index int) bool {
	c := ui.Current()
	block := document.Block(index)
	if block.Kind != parser.Paragraph && block.Kind != parser.Heading {
		return false
	}
	inlines := document.Inlines(index)
	hasReference := false
	for _, in := range inlines {
		if in.Kind == parser.Math || in.Kind == parser.HTML || in.Kind == parser.Image || in.Kind == parser.FootnoteRef {
			return false
		}
		hasReference = hasReference || in.Kind == parser.Link && strings.HasPrefix(in.Dest, "gcode://")
	}
	if !hasReference || a.userMD.Theme == nil {
		return false
	}
	theme := a.userMD.Theme
	size := theme.FontSize
	if block.Kind == parser.Heading {
		size *= theme.Headings[block.Level-1].Size
	}
	runs := promptInlineRuns(inlines, ui.Span{Style: s.Of(s.Font(theme.Font), s.FontSize(size))}, theme)
	promptRuns := make([]promptInlineRun, 0, len(runs)+1)
	for _, run := range runs {
		if strings.HasPrefix(run.link, "gcode://") {
			parts := contracts.ParsePrompt("[](" + run.link + ")")
			if len(parts) == 1 && parts[0].Reference != nil {
				promptRuns = append(promptRuns, promptInlineRun{
					// Match MyGo's inline-icon baseline: keep part of the
					// square below it, beside both Latin and CJK labels.
					span:  ui.Span{Text: "\ufffc", ObjectWidth: size + 3, ObjectHeight: size * .86, ObjectDescent: size * .14, Style: s.FontSize(size)},
					glyph: promptGlyph(*parts[0].Reference),
				})
				// Keep the icon with the reference's first word at a wrap.
				if label := a.promptReferenceLabel(*parts[0].Reference); label != "" {
					run.span.Text = label
				}
				run.span.Text = "\u2060" + run.span.Text
				run.span.Style = s.Of(run.span.Style, s.TextColor(a.palette.Accent), s.FontWeight(600))
				if parts[0].Reference.Kind != "session" {
					run.link = ""
				}
			}
		} else if run.link != "" {
			run.span.Style = s.Of(run.span.Style, s.TextColor(theme.Link))
		}
		promptRuns = append(promptRuns, promptInlineRun{span: run.span, link: run.link})
	}
	copyObjects := make(map[int]string)
	runeOffset := 0
	var display strings.Builder
	for _, run := range promptRuns {
		if run.glyph != "" {
			copyObjects[runeOffset], copyObjects[runeOffset+1] = "", ""
		}
		display.WriteString(run.span.Text)
		runeOffset += utf8.RuneCountInString(run.span.Text)
	}
	element := ui.RichText(func() {}).Style(s.Font(theme.Font), s.FontSize(size), s.FixedLineHeight(size*theme.LineHeight)).Label(a.promptDisplay(document.Lines(index)))
	element.Children(func() {
		config := a.linkConfig(a.linkSource, "", c.OpenURL)
		for _, run := range promptRuns {
			if run.glyph != "" {
				glyph := assets.Icon(run.glyph)
				ui.Box().Style(s.Width(size+3), s.Height(size), s.BaselineShift(-size*.14)).Draw(func(p *ui.Painter, rect ui.Rect) {
					if glyph != nil {
						rect.W = size
						p.Icon(glyph, rect, a.palette.Accent)
					}
				})
			} else if run.link == "" {
				ui.Spans([]ui.Span{run.span})
			} else {
				if destination, ok := config.ExplicitDestination(run.link); ok {
					linkui.Link([]ui.Span{run.span}, destination, config)
				} else {
					ui.Spans([]ui.Span{run.span})
				}
			}
		}
	})
	if block.Kind == parser.Heading {
		element.Role(ui.RoleHeading).Level(block.Level)
	}
	source, services := document.Lines(index), c
	a.linkSelection.RegisterObjects(element.ID(), display.String(), source, copyObjects)
	element.ContextMenu(func(menu *ui.Menu) {
		designsystem.Menu(menu)
		menu.Item(tr("Copy")).OnClick(func() {
			services.WriteClipboard(source)
		})
	})

	return true
}

func promptInlineRuns(inlines []parser.Inline, base ui.Span, theme *markdown.Theme) []promptInlineRun {
	var runs []promptInlineRun
	var walk func(int, int, ui.Span, string)
	walk = func(start, end int, style ui.Span, link string) {
		for i := start; i < end; {
			value := inlines[i]
			next := max(i+1, value.Next)
			switch value.Kind {
			case parser.Strong:
				strong := style
				strong.Style = s.Of(strong.Style, s.FontWeight(600), s.TextColor(theme.Strong))
				walk(i+1, next, strong, link)
			case parser.Emphasis:
				italic := style
				italic.Style = s.Of(italic.Style, s.Italic(true))
				walk(i+1, next, italic, link)
			case parser.Strikethrough:
				strike := style
				strike.Style = s.Of(strike.Style, s.Strikethrough(true))
				walk(i+1, next, strike, link)
			case parser.Link:
				walk(i+1, next, style, value.Dest)
			default:
				run := promptInlineRun{span: style, link: link}
				run.span.Text = value.Text
				switch value.Kind {
				case parser.Code:
					size := s.Resolve(base.Style).FontSize() * theme.InlineCodeSize
					run.span.Style = s.Of(run.span.Style, s.Font(theme.CodeFont), s.FontSize(size), s.Background(theme.CodeBackground))
					if link == "" && theme.Code.IsSet() {
						run.span.Style = s.Of(run.span.Style, s.TextColor(theme.Code))
					}
				case parser.SoftBreak:
					run.span.Text = " "
				case parser.LineBreak:
					run.span.Text = "\n"
				}
				runs = append(runs, run)
			}
			i = next
		}
	}
	walk(0, len(inlines), base, "")
	return runs
}
