package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

const mathMessageSource = "An inline formula \\(x^2+\\alpha\\) appears inside a real Markdown paragraph.\n\n$$\n\\frac{x^2 + \\alpha}{\\sqrt{y}} = \\sum_{i=1}^{n} i\n$$\n\n```math\n\\int_0^\\infty e^{-x}\\,dx=1\n```"

func mathMessageTester(t *testing.T, a *App, width int, dark bool) *ui.Tester {
	t.Helper()
	a.palette = design.Palette("gcode", dark)
	message := contracts.Message{ID: "math-message", Role: "assistant"}
	block := contracts.Block{ID: "math-text", Kind: "text", Text: mathMessageSource}
	return ui.NewTester(func() {
		c := ui.Current()
		c.DisableAnimations()
		c.SetTheme(a.palette.UI())
		c.Root().Style(s.Background(a.palette.Background), s.TextColor(a.palette.Text), s.Font("Geist"))
		a.prepareTranscriptMarkdown()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24), s.Gap(14)).Children(func() { a.transcriptBlock(message, block) })
	}, float32(width), 420)
}

func TestMathFontChangesActualMessageGlyphsAndSize(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			a := testApp(t)
			a.state.Settings.Appearance.RenderMath = true
			a.state.Settings.Appearance.MathScale = 100
			seen := make(map[[32]byte]string)
			for _, family := range []string{"Fira Math", "STIX Two", "Computer Modern", "Libertinus", "Palatino", "Euler"} {
				a.state.Settings.Appearance.MathFont = family
				tt := mathMessageTester(t, a, 680, dark)
				if !tt.HasText("appears inside a real Markdown paragraph.") {
					t.Fatalf("%s dropped surrounding prose: %v", family, tt.Texts())
				}
				var encoded bytes.Buffer
				if err := png.Encode(&encoded, tt.Image()); err != nil {
					t.Fatal(err)
				}
				hash := sha256.Sum256(encoded.Bytes())
				if previous := seen[hash]; previous != "" {
					t.Fatalf("%s reused %s rendering", family, previous)
				}
				seen[hash] = family
				formula := a.math.cache.entries[mathViewKey{source: `\frac{x^2 + \alpha}{\sqrt{y}} = \sum_{i=1}^{n} i`, family: family}]
				if formula == nil || formula.result.svg == nil || formula.result.err != nil {
					t.Fatalf("%s did not render the actual message expression: %+v", family, formula)
				}
				if directory := os.Getenv("GCODE_MATH_EVIDENCE"); directory != "" {
					if err := os.MkdirAll(directory, 0755); err != nil {
						t.Fatal(err)
					}
					path := filepath.Join(directory, map[bool]string{false: "light-", true: "dark-"}[dark]+family+".png")
					if err := os.WriteFile(path, encoded.Bytes(), 0644); err != nil {
						t.Fatal(err)
					}
				}
			}
			a.state.Settings.Appearance.MathScale = 150
			tt := mathMessageTester(t, a, 420, dark)
			large, ok := tt.Find(`\frac{x^2 + \alpha}{\sqrt{y}} = \sum_{i=1}^{n} i`)
			if !ok || large.H <= 0 || large.W <= 0 {
				t.Fatalf("large formula has no geometry: %+v", large)
			}
			a.state.Settings.Appearance.MathScale = 100
			tt = mathMessageTester(t, a, 420, dark)
			normal, ok := tt.Find(`\frac{x^2 + \alpha}{\sqrt{y}} = \sum_{i=1}^{n} i`)
			if !ok || normal.W >= large.W || normal.H >= large.H {
				t.Fatalf("math size did not affect real formula: normal=%+v large=%+v", normal, large)
			}
		})
	}
}

func TestMathMarkdownPreservesNativeFallbackAndLinkedObjects(t *testing.T) {
	a := testApp(t)
	a.state.Settings.Appearance.RenderMath = true
	a.state.Settings.Appearance.MathFont = "STIX Two"
	for _, source := range []string{`Formula \(x^2\) and ![picture](file:///fixture.png)`, `Formula \(x^2\) and <br>`, `Formula \(x^2\) and [^note]` + "\n\n[^note]: note"} {
		document := parser.Parse(source)
		for index := range document.Children(0) {
			if document.Block(index).Kind != parser.Paragraph {
				continue
			}
			ui.NewTester(func() {
				a.prepareTranscriptMarkdown()
				if a.mathMarkdownBlock(document, index, a.md.Theme, a.linkConfig(a.sessionID, "", ui.Current().OpenURL)) {
					t.Fatalf("custom formula renderer consumed native-only content in %q", source)
				}
			}, 600, 180)
			break
		}
	}
	source := `[cost \(x^2\)](https://example.invalid)`
	tt := ui.NewTester(func() {
		c := ui.Current()
		a.prepareTranscriptMarkdown()
		c.Root().Style(s.Font("Geist"))
		markdown.View(source, &a.md)
	}, 600, 180)
	if !tt.HasText("cost ") {
		t.Fatalf("link prose disappeared: %v", tt.Texts())
	}
	if result := a.math.cache.entries[mathViewKey{source: "x^2", family: "STIX Two"}]; result == nil || result.result.svg == nil {
		t.Fatal("linked formula did not retain its inline object")
	}
	a.state.Settings.Appearance.RenderMath = false
	ui.NewTester(func() {
		a.prepareTranscriptMarkdown()
		if a.md.Math != nil || a.md.Block == nil || a.md.Code != nil || a.userMD.Math != nil {
			t.Fatal("Render math off retained formulas or disabled other Markdown block renderers")
		}
		markdown.View(source, &a.md)
	}, 600, 180)
}

func TestNativeInlineMathPreservesRichTextAndLinkedFormulas(t *testing.T) {
	a := linkTestApp(t)
	a.palette = design.Palette("gcode", false)
	a.state.Settings.Appearance.RenderMath = true
	a.state.Settings.Appearance.MathFont = "STIX Two"
	source := "中文 **粗体 \\(x^2\\)**，链接 [公式 \\(y+1\\)](https://example.invalid)。\n下一行。"
	redraw := ui.NewSignal(uint64(0))
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.DisableAnimations()
		c.SetTheme(a.palette.UI())
		c.Root().Style(s.Background(a.palette.Background), s.Font("Geist"))
		a.prepareTranscriptMarkdown()
		ui.Dynamic(func() {
			redraw.Get()
			markdown.View(source, &a.md)
		})
	}, 720, 260)
	for _, text := range []string{"中文", "粗体", "公式", "下一行"} {
		if !tt.HasText(text) {
			t.Fatalf("rich text lost %q: %v", text, tt.Texts())
		}
	}
	for _, sourceText := range []string{"x^2", "y+1"} {
		result := a.math.cache.entries[mathViewKey{source: sourceText, family: "STIX Two"}]
		if result == nil || result.result.svg == nil || result.result.err != nil {
			t.Fatalf("formula %q was not rendered: %+v", sourceText, result)
		}
	}
	empty, err := ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20"/>`))
	if err != nil {
		t.Fatal(err)
	}
	// Keep each object's metrics and every surrounding glyph unchanged. An
	// empty SVG must remove actual pixels for each formula independently.
	for _, formula := range []string{"x^2", "y+1"} {
		entry := a.math.cache.entries[mathViewKey{source: formula, family: "STIX Two"}]
		before := bytes.Clone(tt.Image().Pix)
		original := entry.result.svg
		entry.result.svg = empty
		redraw.Update(func(n uint64) uint64 { return n + 1 })
		tt.Frame()
		if bytes.Equal(before, tt.Image().Pix) {
			t.Fatalf("formula %q contributed no rendered pixels", formula)
		}
		entry.result.svg = original
		redraw.Update(func(n uint64) uint64 { return n + 1 })
		tt.Frame()
	}
}

func TestMathViewCacheWorkerCompletesAndCancels(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cache := newMathViewCache(ctx, true, nil)
	key := mathViewKey{source: `x^2`, family: "Fira Math"}
	mounted := make(mountedFormulas)
	_ = cache.lookup(key, mounted)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		result := cache.lookup(key, mounted)
		if result.svg != nil {
			cancel()
			select {
			case <-cache.done:
			case <-time.After(time.Second):
				t.Fatal("formula worker did not stop after cancellation")
			}
			return
		}
		if result.err != nil {
			t.Fatal(result.err)
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("formula worker did not publish an immutable result")
}

func TestMathMountedParagraphSettlesBeyondCacheLimits(t *testing.T) {
	for _, tc := range []struct {
		count  int
		prefix string
	}{
		{255, "x"}, {256, "x"}, {260, "x"}, {64, strings.Repeat("8", 160)},
	} {
		t.Run(fmt.Sprint(tc.count), func(t *testing.T) {
			a := testApp(t)
			a.state.Settings.Appearance.RenderMath = true
			a.state.Settings.Appearance.MathFont = "Fira Math"
			var src strings.Builder
			for i := range tc.count {
				fmt.Fprintf(&src, "\\(%s%d\\) ", tc.prefix, i+100)
			}
			if len(tc.prefix) > 1 {
				result, size := buildMathView(mathViewKey{source: tc.prefix + "100", family: "Fira Math"})
				if result.svg == nil || size*tc.count <= 8<<20 {
					t.Fatalf("expected over 8 MiB of valid formulas, size=%d err=%v", size*tc.count, result.err)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			var completed atomic.Int64
			notify := make(chan struct{}, 1)
			cache := newMathViewCache(ctx, true, func() {
				completed.Add(1)
				select {
				case notify <- struct{}{}:
				default:
				}
			})
			defer func() { cancel(); <-cache.done }()
			a.math = mathViewState{cache: cache, revision: ui.NewSignal(uint64(0))}
			mounted := ui.NewSignal(true)
			tt := ui.NewTester(func() {
				ui.Current().DisableAnimations()
				a.prepareTranscriptMarkdown()
				ui.Show(mounted.Get, func() { markdown.View(src.String(), &a.md) })
			}, 900, 600)
			defer tt.Close()
			frame := func() {
				a.math.revision.Update(func(n uint64) uint64 { return n + 1 })
				tt.Frame()
			}
			deadline := time.After(15 * time.Second)
			for completed.Load() < int64(tc.count) {
				select {
				case <-deadline:
					t.Fatalf("stalled after %d of %d formulas", completed.Load(), tc.count)
				case <-notify:
					if len(cache.queue) == 0 {
						frame()
					}
				}
			}
			frame()
			checkIdle := func() {
				t.Helper()
				cache.mu.Lock()
				defer cache.mu.Unlock()
				if got := completed.Load(); got != int64(tc.count) || len(cache.queue) != 0 {
					t.Fatalf("%d formulas produced %d completions and %d queued rerenders", tc.count, got, len(cache.queue))
				}
				for key, entry := range cache.entries {
					if !entry.ready {
						t.Fatalf("formula %q rescheduled after completion", key.source)
					}
				}
				if len(cache.entries) > 256 || cache.bytes > 8<<20 {
					t.Fatalf("reuse cache exceeds limits: %d entries, %d bytes", len(cache.entries), cache.bytes)
				}
				if tc.prefix == "x" && len(cache.entries) != min(tc.count, 256) {
					t.Fatalf("short formulas evicted prematurely: %d entries", len(cache.entries))
				}
			}
			for range 3 {
				frame()
				checkIdle()
			}
			rendered := 0
			for _, node := range tt.AccessAll() {
				if node.Role == ui.RoleImage && strings.HasPrefix(node.Name, `\(`+tc.prefix) {
					rendered++
				}
			}
			if rendered != tc.count {
				t.Fatalf("only %d of %d formula images remained mounted", rendered, tc.count)
			}
			mounted.Set(false)
			tt.Frame()
			frame()
			checkIdle()
		})
	}
}

func TestMathUnmountPendingParagraphStopsQueueRefill(t *testing.T) {
	a := testApp(t)
	a.state.Settings.Appearance.RenderMath = true
	ctx, cancel := context.WithCancel(t.Context())
	notify := make(chan struct{})
	cache := newMathViewCache(ctx, true, func() {
		select {
		case notify <- struct{}{}:
		case <-ctx.Done():
		}
	})
	defer func() { cancel(); <-cache.done }()
	a.math = mathViewState{cache: cache, revision: ui.NewSignal(uint64(0))}
	var src strings.Builder
	for i := range 100 {
		fmt.Fprintf(&src, "\\(x%d\\) ", i)
	}
	mounted := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		a.prepareTranscriptMarkdown()
		ui.Show(mounted.Get, func() { markdown.View(src.String(), &a.md) })
	}, 900, 600)
	defer tt.Close()
	mounted.Set(false)
	tt.Frame()
	cache.mu.Lock()
	accepted, lookups := len(cache.entries), cache.clock
	cache.mu.Unlock()
	if accepted == 0 || accepted >= 100 {
		t.Fatalf("expected a partially admitted paragraph, got %d formulas", accepted)
	}
	deadline := time.After(5 * time.Second)
	for range accepted {
		select {
		case <-notify:
			a.math.revision.Update(func(n uint64) uint64 { return n + 1 })
			tt.Frame()
		case <-deadline:
			t.Fatal("accepted formulas did not finish")
		}
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.clock != lookups || len(cache.queue) != 0 {
		t.Fatal("completion of queued work scheduled new formulas after unmount")
	}
}

func TestMathOversizedNativeImageShowsSource(t *testing.T) {
	a := testApp(t)
	a.state.Settings.Appearance.RenderMath = true
	a.state.Settings.Appearance.MathFont = "Fira Math"
	source := strings.Repeat("x", 1000)
	tt := ui.NewTester(func() {
		a.prepareTranscriptMarkdown()
		result := a.mathFormula(source, make(mountedFormulas), a.mathScale(a.md.Theme.FontSize))
		if result.svg != nil || result.err == nil {
			t.Fatal("oversized formula retained an invisible SVG")
		}
		a.mathView(source, a.md.Theme.FontSize)
	}, 600, 200)
	if !tt.HasText(source) {
		t.Fatal("oversized formula lost its source fallback")
	}
}
