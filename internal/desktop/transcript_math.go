package desktop

import (
	"context"
	"errors"
	"gcode/internal/designsystem"
	"strings"
	"sync"
	"unicode/utf8"

	"gcode/internal/design"
	"gcode/internal/linkui"
	"gcode/internal/mathrender"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

type mathViewState struct {
	cache    *mathViewCache
	revision *ui.Signal[uint64]
}
type mathViewKey struct{ source, family string }
type mathViewResult struct {
	svg           *ui.SVG
	width, height float32
	err           error
}

type mathViewEntry struct {
	result mathViewResult
	ready  bool
	access uint64
	bytes  int
}

// A mounted block retains the entries it is displaying, including pending
// ones. Eviction only limits reuse across mounts, never delivery to a block.
type mountedFormulas map[mathViewKey]*mathViewEntry

type mathViewCache struct {
	mu      sync.Mutex
	entries map[mathViewKey]*mathViewEntry
	queue   chan mathViewKey
	done    chan struct{}
	clock   uint64
	bytes   int
}

func newMathViewCache(ctx context.Context, asynchronous bool, notify func()) *mathViewCache {
	cache := &mathViewCache{entries: make(map[mathViewKey]*mathViewEntry)}
	if asynchronous {
		cache.queue = make(chan mathViewKey, 32)
		cache.done = make(chan struct{})
		go func() {
			defer close(cache.done)
			for {
				select {
				case <-ctx.Done():
					return
				case key := <-cache.queue:
					if ctx.Err() != nil {
						return
					}
					result, size := buildMathView(key)
					cache.complete(key, result, size)
					if notify != nil {
						notify()
					}
				}
			}
		}()
	}
	return cache
}

func buildMathView(key mathViewKey) (mathViewResult, int) {
	formula, err := mathrender.Render(key.source, key.family)
	if err != nil {
		return mathViewResult{err: err}, len(key.source)
	}
	svg, err := ui.ParseSVG(formula.SVG)
	return mathViewResult{svg: svg, width: formula.Width, height: formula.Height, err: err}, len(formula.SVG) + len(key.source)
}

func (cache *mathViewCache) evict() {
	for len(cache.entries) > 256 || cache.bytes > 8<<20 {
		var oldest mathViewKey
		found := false
		var at uint64
		for key, candidate := range cache.entries {
			if candidate.ready && (!found || candidate.access < at) {
				oldest, at, found = key, candidate.access, true
			}
		}
		if !found {
			break
		}
		cache.bytes -= cache.entries[oldest].bytes
		delete(cache.entries, oldest)
	}
}

func (cache *mathViewCache) lookup(key mathViewKey, mounted mountedFormulas) mathViewResult {
	cache.mu.Lock()
	if entry := mounted[key]; entry != nil {
		result := entry.result
		cache.mu.Unlock()
		return result
	}
	cache.clock++
	if entry := cache.entries[key]; entry != nil {
		entry.access = cache.clock
		mounted[key] = entry
		result := entry.result
		cache.mu.Unlock()
		return result
	}
	if cache.queue != nil {
		select {
		case cache.queue <- key:
		default:
			cache.mu.Unlock()
			return mathViewResult{}
		}
	}
	entry := &mathViewEntry{access: cache.clock}
	cache.entries[key], mounted[key] = entry, entry
	cache.evict()
	cache.mu.Unlock()
	if cache.queue != nil {
		return mathViewResult{}
	}
	result, size := buildMathView(key)
	cache.complete(key, result, size)
	return result
}

func (cache *mathViewCache) complete(key mathViewKey, result mathViewResult, size int) {
	cache.mu.Lock()
	entry := cache.entries[key]
	if entry == nil {
		cache.mu.Unlock()
		return
	}
	entry.result, entry.ready, entry.bytes = result, true, size
	cache.bytes += size
	cache.evict()
	cache.mu.Unlock()
}

func (a *App) mathFormula(source string, mounted mountedFormulas, scale float32) mathViewResult {
	if a.math.cache == nil {
		a.math.revision = ui.NewSignal(uint64(0))
		var notify func()
		if win := a.win; win != nil {
			revision := a.math.revision
			notify = func() {
				win.Update(func() { revision.Update(func(n uint64) uint64 { return n + 1 }) })
			}
		}
		a.math.cache = newMathViewCache(a.ctx, a.win != nil, notify)
	}
	family := a.state.Settings.Appearance.MathFont
	if family == "" {
		family = "Fira Math"
	}
	result := a.math.cache.lookup(mathViewKey{source: source, family: family}, mounted)
	if result.svg == nil && result.err == nil {
		a.math.revision.Get()
	}
	// MyGo's SVG atlas declines images above 4096 device pixels. Preserve the
	// source for oversized expressions instead of reserving an invisible image.
	if result.svg != nil && (result.width*scale >= 4094 || result.height*scale >= 4094) {
		return mathViewResult{err: errors.New("formula exceeds native image size; showing TeX source")}
	}
	return result
}

func (a *App) mathScale(fontSize float32) float32 {
	scale := float32(a.state.Settings.Appearance.MathScale) / 100
	if scale <= 0 {
		scale = 1
	}
	return fontSize * scale / 20
}

func (a *App) mathView(source string, fontSize float32) {
	mounted := make(mountedFormulas)
	ui.Dynamic(func() { a.renderMathView(source, mounted, a.mathScale(fontSize)) })
}

func (a *App) renderMathView(source string, mounted mountedFormulas, scale float32) {
	c := ui.Current()
	result := a.mathFormula(source, mounted, scale)
	if result.svg == nil {
		view := ui.Text(source).Style(s.Font("Ioskeley Mono")).Selectable().Label(source)
		if result.err != nil {
			view.Tooltip(result.err.Error())
		}
		return
	}
	ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(6, 0)).Children(func() {
			ui.Image(result.svg).Style(s.Width(result.width*scale), s.Height(result.height*scale), s.NoShrink(true)).Label(source).Menu(func(menu *ui.Menu) {
				designsystem.Menu(menu)
				menu.Item(tr("Copy")).OnClick(func() {
					c.WriteClipboard(source)
				})
			})
		})
	})
}

type mathInlineRun struct {
	span   ui.Span
	link   string
	source string
}

// mathInlineRuns preserves native text/link styles while reserving a shaped
// inline object for a formula. No Markdown source is rewritten or executed.
func mathInlineRuns(inlines []parser.Inline, base ui.Span, theme *markdown.Theme) []mathInlineRun {
	var runs []mathInlineRun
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
			case parser.Image:
				walk(i+1, next, style, link)
			default:
				run := mathInlineRun{span: style, link: link}
				run.span.Text = value.Text
				switch value.Kind {
				case parser.Math:
					run.source = value.Text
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
				case parser.HTML, parser.FootnoteRef:
					// Leave these to the native Markdown renderer: hiding an
					// HTML marker or breaking a footnote would lose content.
					return
				}
				runs = append(runs, run)
			}
			i = next
		}
	}
	walk(0, len(inlines), base, "")
	return runs
}

func (a *App) mathMarkdownBlock(document *parser.Document, index int, theme *markdown.Theme, links linkui.Config) bool {
	block := document.Block(index)
	if block.Kind != parser.Paragraph && block.Kind != parser.Heading {
		return false
	}
	inlines := document.Inlines(index)
	hasMath := false
	for _, in := range inlines {
		if in.Kind == parser.HTML || in.Kind == parser.FootnoteRef || in.Kind == parser.Image {
			return false
		}
		hasMath = hasMath || in.Kind == parser.Math
	}
	if !hasMath {
		return false
	}
	if theme == nil {
		return false
	}
	mounted := make(mountedFormulas)
	ui.Dynamic(func() {
		a.renderMathMarkdownBlock(document, index, block, inlines, theme, links, mounted)
	})
	return true
}

func (a *App) renderMathMarkdownBlock(document *parser.Document, index int, block *parser.Block, inlines []parser.Inline, theme *markdown.Theme, config linkui.Config, mounted mountedFormulas) {
	c := ui.Current()
	fontSize, weight, color := theme.FontSize, s.Weight(0), theme.Text
	if block.Kind == parser.Heading {
		fontSize *= theme.Headings[block.Level-1].Size
		weight = theme.Headings[block.Level-1].Weight
		color = theme.Headings[block.Level-1].Color
	}
	runs := mathInlineRuns(inlines, ui.Span{Style: s.Of(s.Font(theme.Font), s.FontSize(fontSize), s.FontWeight(weight), s.TextColor(color))}, theme)
	formulas := make([]mathViewResult, len(runs))
	scale := a.mathScale(fontSize)
	copyObjects := make(map[int]string)
	var display strings.Builder
	runeOffset := 0
	hasLinks := false
	for i := range runs {
		run := &runs[i]
		if run.source != "" {
			result := a.mathFormula(run.source, mounted, scale)
			if result.svg != nil {
				run.span.Text = "\ufffc"
				formulas[i] = result
				copyObjects[runeOffset] = `\(` + run.source + `\)`
			} else {
				run.span.Style = s.Of(run.span.Style, s.Font(theme.CodeFont))
				run.span.Text = "$" + run.source + "$"
			}
		}
		if run.link != "" {
			hasLinks = true
			run.span.Style = s.Of(run.span.Style, s.TextColor(theme.Link))
		}
		display.WriteString(run.span.Text)
		runeOffset += utf8.RuneCountInString(run.span.Text)
	}
	source := strings.TrimRight(document.Lines(index), "\n")
	element := ui.RichText(func() {
		for i, run := range runs {
			var destination linkui.Destination
			var linked bool
			if run.link != "" {
				destination, linked = config.ExplicitDestination(run.link)
			}
			if formula := formulas[i]; formula.svg != nil {
				label := `\(` + run.source + `\)`
				image := ui.Image(formula.svg).Style(s.Width(formula.width*scale), s.Height(formula.height*scale)).Label(label)
				if linked {
					linkui.BindLink(image, label, destination, config)
				}
				continue
			}
			spans := []ui.Span{run.span}
			if linked {
				linkui.Link(spans, destination, config)
			} else {
				ui.Spans(spans)
			}
		}
	}).Style(s.Font(theme.Font), s.FontSize(fontSize), s.LineHeight(theme.LineHeight)).Label(source)
	if block.Kind == parser.Heading {
		element.Role(ui.RoleHeading).Level(block.Level)
	}
	config.Selection.RegisterObjects(element.ID(), display.String(), source, copyObjects)
	if !hasLinks {
		element.ContextMenu(func(menu *ui.Menu) {
			designsystem.Menu(menu)
			menu.Item(tr("Copy")).OnClick(func() { c.WriteClipboard(source) })
		})
	}
}

func (a *App) configureMathMarkdown() {
	for _, options := range []*markdown.Options{&a.md, &a.userMD} {
		options.Extensions = parser.Default | parser.ExtDollarMath
		options.Math, options.Code = nil, nil
		theme := options.Theme
		renderCode := func(b *markdown.CodeBlockView) { design.TranscriptCodeBlock(b, theme) }
		options.CodeBlock = renderCode
		options.Block = a.transcriptMarkdownBlock
		if !a.state.Settings.Appearance.RenderMath {
			continue
		}
		renderMath := func(source string) { a.mathView(source, theme.FontSize) }
		options.Math = renderMath
		code := func(block *markdown.CodeBlockView) {
			if block.Open() {
				renderCode(block)
				return
			}
			renderMath(strings.TrimRight(block.Code(), "\n"))
		}
		options.Code = map[string]func(*markdown.CodeBlockView){
			"math": code, "latex": code,
		}
	}
}
