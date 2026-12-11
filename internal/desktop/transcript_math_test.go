package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"image/png"
	"os"
	"path/filepath"
	"strings"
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
		// TODO(mygo 1.0): .Background(a.palette.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(a.palette.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		c.Root().Style(s.Background(a.palette.Background), s.TextColor(a.palette.Text), s.Font("Geist"))
		a.prepareTranscriptMarkdown()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24), s.Gap(14)).Children(func() { a.transcriptBlock(message, block) })
	}, width, 420)
}

func TestMathFontChangesActualMessageGlyphsAndSize(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			a := testApp(t, "default")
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
	a := testApp(t, "default")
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
				if a.mathMarkdownBlock(document, index) {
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

func TestMathDrawObjectsPreserveRichTextAndLinkedFormulas(t *testing.T) {
	a := linkTestApp(t)
	a.palette = design.Palette("gcode", false)
	a.state.Settings.Appearance.RenderMath = true
	a.state.Settings.Appearance.MathFont = "STIX Two"
	source := "中文 **粗体 \\(x^2\\)**，链接 [公式 \\(y+1\\)](https://example.invalid)。\n下一行。"
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.DisableAnimations()
		c.SetTheme(a.palette.UI())
		// TODO(mygo 1.0): .Background(a.palette.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		c.Root().Style(s.Background(a.palette.Background), s.Font("Geist"))
		a.prepareTranscriptMarkdown()
		markdown.View(source, &a.md)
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
		tt.Frame()
		if bytes.Equal(before, tt.Image().Pix) {
			t.Fatalf("formula %q contributed no rendered pixels", formula)
		}
		entry.result.svg = original
		tt.Frame()
	}
}

func TestMathViewCacheWorkerCompletesAndCancels(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cache := newMathViewCache(ctx, true)
	key := mathViewKey{source: `x^2`, family: "Fira Math"}
	// TODO(mygo 1.0): ui.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
	_ = cache.lookup(key, ui.Services{})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		result := cache.lookup(key, ui.Services{})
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

func TestMathOversizedNativeImageShowsSource(t *testing.T) {
	a := testApp(t, "default")
	a.state.Settings.Appearance.RenderMath = true
	a.state.Settings.Appearance.MathFont = "Fira Math"
	source := strings.Repeat("x", 1000)
	tt := ui.NewTester(func() {
		a.prepareTranscriptMarkdown()
		result := a.mathFormula(source)
		if result.svg != nil || result.err == nil {
			t.Fatal("oversized formula retained an invisible SVG")
		}
		a.mathView(source)
	}, 600, 200)
	if !tt.HasText(source) {
		t.Fatal("oversized formula lost its source fallback")
	}
}
