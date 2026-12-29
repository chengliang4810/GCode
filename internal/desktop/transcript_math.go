package desktop

import (
	"context"
	"strings"
	"sync"

	"gcode/internal/design"
	"gcode/internal/designsystem"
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
type mathViewKey struct {
	source, family string
	mode           mathrender.Mode
}
type mathViewResult struct {
	formula *mathrender.Formula
	err     error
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
					result, size := buildMathView(ctx, key)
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

func buildMathView(ctx context.Context, key mathViewKey) (mathViewResult, int) {
	formula, err := mathrender.Render(ctx, key.source, key.family, key.mode)
	if err != nil {
		return mathViewResult{err: err}, len(key.source)
	}
	return mathViewResult{formula: formula}, len(key.source) + formula.CacheBytes()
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
	result, size := buildMathView(context.Background(), key)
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

func (a *App) mathFormula(source string, mode mathrender.Mode, mounted mountedFormulas) mathViewResult {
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
	result := a.math.cache.lookup(mathViewKey{source: source, family: family, mode: mode}, mounted)
	if result.formula == nil && result.err == nil {
		a.math.revision.Get()
	}
	return result
}

func (a *App) mathScale(fontSize float32) float32 {
	scale := float32(a.state.Settings.Appearance.MathScale) / 100
	if scale <= 0 {
		scale = 1
	}
	return fontSize * scale / mathrender.Em
}

func (a *App) mathView(source string, fontSize float32) {
	mounted := make(mountedFormulas)
	ui.Dynamic(func() { a.renderMathView(source, mounted, a.mathScale(fontSize)) })
}

func (a *App) renderMathView(source string, mounted mountedFormulas, scale float32) {
	c := ui.Current()
	result := a.mathFormula(source, mathrender.Display, mounted)
	if result.formula == nil {
		view := ui.Text(source).Style(s.Font("Ioskeley Mono")).Selectable().Label(source)
		if result.err != nil {
			view.Tooltip(result.err.Error())
		}
		return
	}
	ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center), s.Padding(6, 0, 12, 0)).Children(func() {
			mathImage(result.formula, scale, a.palette.Text, source).Menu(func(menu *ui.Menu) {
				designsystem.Menu(menu)
				menu.Item(tr("Copy")).OnClick(func() {
					c.WriteClipboard(source)
				})
			})
		})
	})
}

func (a *App) mathMarkdownBlock(document *parser.Document, index int, theme *markdown.Theme) bool {
	block := document.Block(index)
	if theme == nil || block.Kind != parser.MathBlock || !block.Open {
		return false
	}
	raw := document.Source()[block.Start:block.End]
	ui.Text(raw).Style(s.Font(theme.CodeFont)).Selectable()
	return true
}

// Fenced TeX from chat responses sometimes includes a second, outer pair
// of math delimiters. Strip one complete pair only within a math fence.
func fencedMathSource(code string) string {
	source := strings.TrimSpace(code)
	for _, pair := range [][2]string{{"$$", "$$"}, {`\[`, `\]`}, {`\(`, `\)`}, {"$", "$"}} {
		if body, ok := strings.CutPrefix(source, pair[0]); ok {
			if inner, ok := strings.CutSuffix(body, pair[1]); ok && strings.TrimSpace(inner) != "" {
				return strings.TrimSpace(inner)
			}
			break
		}
	}
	return source
}

func (a *App) inlineMathView(tex, source string, size float32, display bool) ui.Element {
	mode := mathrender.Inline
	if display {
		mode = mathrender.Display
	}
	mounted := make(mountedFormulas)
	slot := ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.MaxWidth(s.Percent(100)))
	slot.Children(func() {
		ui.Dynamic(func() {
			result := a.mathFormula(tex, mode, mounted)
			if result.formula == nil {
				view := ui.Text(source).Style(s.Font("Ioskeley Mono"), s.FontSize(size))
				if result.err != nil {
					view.Tooltip(result.err.Error())
				}
				return
			}
			scale := a.mathScale(size)
			viewport := slot.Size()
			mathImage(result.formula, scale, a.palette.Text, source).Style(s.Dynamic(func() s.Attr {
				if width := viewport.Get().Width; width > 0 && width+0.5 < result.formula.Width*scale {
					return s.Margin(0, 0, 12, 0)
				}
				return s.Attr{}
			}))
		})
	})
	return slot
}

func (a *App) configureMathMarkdown() {
	for _, options := range []*markdown.Options{&a.md, &a.userMD} {
		options.Extensions = parser.Default | parser.ExtDollarMath
		options.Math, options.Code, options.InlineMathView = nil, nil, nil
		theme := options.Theme
		renderCode := func(b *markdown.CodeBlockView) { design.TranscriptCodeBlock(b, theme) }
		options.CodeBlock = renderCode
		options.Block = a.transcriptMarkdownBlock
		if !a.state.Settings.Appearance.RenderMath {
			continue
		}
		options.Extensions |= parser.ExtMathEnvironments
		renderMath := func(source string) { a.mathView(source, theme.FontSize) }
		options.Math = renderMath
		options.InlineMathView = a.inlineMathView
		code := func(block *markdown.CodeBlockView) {
			ui.Dynamic(func() {
				if block.Open() {
					renderCode(block)
					return
				}
				renderMath(fencedMathSource(block.Code()))
			})
		}
		options.Code = map[string]func(*markdown.CodeBlockView){
			"math": code, "latex": code, "tex": code,
		}
	}
}
