package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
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
	"gcode/internal/linkui"
	"gcode/internal/mathrender"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

const mathMessageSource = "An inline formula \\(x^2+\\alpha\\) appears inside a real Markdown paragraph.\n\n$$\n\\frac{x^2 + \\alpha}{\\sqrt{y}} = \\sum_{i=1}^{n} i\n$$\n\n```math\n\\int_0^\\infty e^{-x}\\,dx=1\n```"

func mathMessageTester(t *testing.T, a *App, width int, dark bool, source string) *ui.Tester {
	t.Helper()
	return sizedMathMessageTester(t, a, width, 420, dark, source)
}

func sizedMathMessageTester(t *testing.T, a *App, width, height int, dark bool, source string) *ui.Tester {
	t.Helper()
	a.palette = design.Palette("gcode", dark)
	message := contracts.Message{ID: "math-message", Role: "assistant"}
	block := contracts.Block{ID: "math-text", Kind: "text", Text: source}
	return ui.NewTester(func() {
		c := ui.Current()
		c.DisableAnimations()
		c.SetTheme(a.palette.UI())
		c.Root().Style(s.Background(a.palette.Background), s.TextColor(a.palette.Text), s.Font("Geist"))
		a.prepareTranscriptMarkdown()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24), s.Gap(14)).Children(func() { a.transcriptBlock(message, block) })
	}, float32(width), float32(height))
}

func saveMathEvidence(t *testing.T, name string, encoded []byte) {
	t.Helper()
	if directory := os.Getenv("GCODE_MATH_EVIDENCE"); directory != "" {
		if err := os.MkdirAll(directory, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(directory, name+".png"), encoded, 0644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMathDisplayIntegralAndMatrixProduct(t *testing.T) {
	const integral = `\int_0^1 x^2\,dx=\frac13`
	const product = `\begin{bmatrix}
a & b\\
c & d
\end{bmatrix}
\begin{bmatrix}
x\\
y
\end{bmatrix}
=
\begin{bmatrix}
ax+by\\
cx+dy
\end{bmatrix}`
	const sum = `\sum_{k=1}^n k=\frac{n(n+1)}{2}`
	formulas := []string{integral, `e^{i\pi}+1=0`, sum, product, `\frac{d}{dx}\sin x=\cos x`}
	var blocks []string
	for _, formula := range formulas {
		if formula == integral || formula == product {
			blocks = append(blocks, "\\[\n"+formula+"\n\\]")
		} else {
			blocks = append(blocks, "$$\n"+formula+"\n$$")
		}
	}
	source := strings.Join(blocks, "\n\n")
	for _, tc := range []struct {
		name, family string
		width        int
		scale        float64
		dark         bool
	}{
		{"light", "Fira Math", 680, 100, false},
		{"dark", "Fira Math", 320, 150, true},
		{"light-serif", "Computer Modern", 848, 100, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			a.state.Settings.Appearance.RenderMath = true
			a.state.Settings.Appearance.MathFont = tc.family
			a.state.Settings.Appearance.MathScale = tc.scale
			tt := mathMessageTester(t, a, tc.width, tc.dark, source)
			if os.Getenv("GCODE_MATH_EVIDENCE") != "" {
				var encoded bytes.Buffer
				if err := png.Encode(&encoded, tt.Image()); err != nil {
					t.Fatal(err)
				}
				saveMathEvidence(t, tc.name, encoded.Bytes())
			}
			var bottom float32
			for _, formula := range formulas {
				entry := a.math.cache.entries[mathViewKey{source: formula, family: tc.family, mode: mathrender.Display}]
				if entry == nil {
					t.Errorf("missing Markdown formula %q", formula)
					continue
				}
				if entry.result.formula == nil || entry.result.err != nil {
					t.Errorf("formula %q failed: %v", formula, entry.result.err)
				}
				rect, ok := tt.Find(formula)
				if !ok || rect.W <= 0 || rect.H <= 0 || rect.Y < bottom || rect.Y+rect.H > 420 || rect.X < 0 || rect.X+rect.W > float32(tc.width) {
					t.Errorf("formula %q overlaps or falls outside message: %+v", formula, rect)
				}
				bottom = rect.Y + rect.H
				t.Logf("%q bounds %+v", formula, rect)
			}
		})
	}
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
				tt := mathMessageTester(t, a, 680, dark, mathMessageSource)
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
				formula := a.math.cache.entries[mathViewKey{source: `\frac{x^2 + \alpha}{\sqrt{y}} = \sum_{i=1}^{n} i`, family: family, mode: mathrender.Display}]
				if formula == nil || formula.result.formula == nil || formula.result.err != nil {
					t.Fatalf("%s did not render the actual message expression: %+v", family, formula)
				}
				saveMathEvidence(t, map[bool]string{false: "light-", true: "dark-"}[dark]+family, encoded.Bytes())
			}
			a.state.Settings.Appearance.MathScale = 150
			tt := mathMessageTester(t, a, 420, dark, mathMessageSource)
			large, ok := tt.Find(`\frac{x^2 + \alpha}{\sqrt{y}} = \sum_{i=1}^{n} i`)
			if !ok || large.H <= 0 || large.W <= 0 {
				t.Fatalf("large formula has no geometry: %+v", large)
			}
			a.state.Settings.Appearance.MathScale = 100
			tt = mathMessageTester(t, a, 420, dark, mathMessageSource)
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
				if a.mathMarkdownBlock(document, index, a.md.Theme) {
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
	if result := a.math.cache.entries[mathViewKey{source: "x^2", family: "STIX Two"}]; result == nil || result.result.formula == nil {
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
		if result == nil || result.result.formula == nil || result.result.err != nil {
			t.Fatalf("formula %q was not rendered: %+v", sourceText, result)
		}
	}
	// Removing just one object's outlines must remove its actual pixels.
	for _, formula := range []string{"x^2", "y+1"} {
		entry := a.math.cache.entries[mathViewKey{source: formula, family: "STIX Two"}]
		before := bytes.Clone(tt.Image().Pix)
		original := entry.result.formula
		empty := *original
		empty.Items = nil
		entry.result.formula = &empty
		redraw.Update(func(n uint64) uint64 { return n + 1 })
		tt.Frame()
		if bytes.Equal(before, tt.Image().Pix) {
			t.Fatalf("formula %q contributed no rendered pixels", formula)
		}
		entry.result.formula = original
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
		if result.formula != nil {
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
		{255, "x"}, {256, "x"}, {260, "x"}, {64, strings.Repeat("8", 1100)},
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
				result, size := buildMathView(t.Context(), mathViewKey{source: tc.prefix + "100", family: "Fira Math"})
				if result.formula == nil || size*tc.count <= 8<<20 {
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

func TestMathWideFormulaScrollsToLastGlyph(t *testing.T) {
	a := testApp(t)
	a.state.Settings.Appearance.RenderMath = true
	a.state.Settings.Appearance.MathFont = "Fira Math"
	source := "A+" + strings.Repeat("x+", 400) + "Z"
	tt := sizedMathMessageTester(t, a, 400, 110, false, "$$\n"+source+"\n$$")
	defer tt.Close()
	tt.SetScale(2)
	tt.Frame()
	save := func(name string) {
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, tt.Image()); err != nil {
			t.Fatal(err)
		}
		saveMathEvidence(t, name, encoded.Bytes())
	}
	save("wide-first")
	hasInk := func(x, y float32) bool {
		img := tt.Image()
		background := img.At(0, 0)
		for i := int(2 * x); i < int(2*x)+18; i++ {
			for j := int(2 * y); j < int(2*y)+26; j++ {
				if img.At(i, j) != background {
					return true
				}
			}
		}
		return false
	}
	before, ok := tt.Find(source)
	if !ok || before.W < 4096 || before.X < 0 || before.X >= 80 || !hasInk(before.X, before.Y) {
		t.Fatalf("first glyph unavailable: %v", before)
	}
	first := bytes.Clone(tt.Image().Pix)
	tt.Scroll(ui.Point{X: 170, Y: before.Center().Y}, before.W*2, 0)
	tt.Advance(time.Second)
	save("wide-last")
	after, ok := tt.Find(source)
	if !ok || after.X+after.W > 400 || after.X+after.W < 280 || !hasInk(after.X+after.W-9, after.Y) || bytes.Equal(first, tt.Image().Pix) {
		t.Fatalf("last glyph unavailable: %+v -> %+v", before, after)
	}
}

func TestMathCombinedMessages(t *testing.T) {
	for _, tc := range []struct {
		name, family string
		dark         bool
		height       int
		formulas     []string
	}{
		{"alignment", "STIX Two", false, 900, []string{
			`\begin{multline}a+b+c+d+e+f\\\shoveright{x}\\\shoveleft{y}\\=0\end{multline}`,
			`\begin{align}x&=1\\\Aboxed{y&=x+3}\\z&=5\end{align}`,
			`\begin{array}{ccc}\multicolumn{3}{c}{a+b+c}\\\hline AAA&B&CCC\\\multicolumn{2}{r}{x}&y\end{array}`,
			`\begin{pmatrix*}[r]1&222\\123&4\end{pmatrix*}\quad\begin{psmallmatrix*}[l]1&222\\123&4\end{psmallmatrix*}`,
			`\adjustlimits\lim_{x_i\to 0}\sup_{y^{2}>0}f(x,y)\quad\frac{\splitfrac{a+b+c}{+d+e+f}}{1+x}`,
			`\mqty(\imat{3})\quad\mqty[\admat{a,b,c}]\quad \mqty(\xmat*{a}{2}{3})`,
			`\mqty(\pmat{x})\quad\mqty(\pmat{y})\quad \mqty(\pmat{z})`,
			`\fdv{F}{\phi}\quad \ev{H}{\psi}\quad\matrixel{a}{H}{b}\quad\va{x}\cross\vb{y}`,
			`\unicode{x4E2D}\unicode{25991}\quad\text{中文}\quad\text{한글}`,
		}},
		{"advanced", "STIX Two", true, 845, []string{
			`x=\begin{array}[t]{cc}a&b\\c&d\\e&f\end{array}\quad y=\begin{array}[c]{cc}a&b\\c&d\\e&f\end{array}\quad z=\begin{array}[b]{cc}a&b\\c&d\\e&f\end{array}`,
			`\sum\displaylimits_{i=1}^n i=\frac{n(n+1)}2\qquad\sum\nolimits_{i=1}^n i=\frac{n(n+1)}{2}`,
			`\adjustlimits\lim_α\sup_β f(α,β)\qquad\mathop{\mathrm{arg\,min}}\displaylimits_{x\in X}f(x)`,
			`x+y&=z\\x&=z-y`,
			`\root 3\of{x+y}\quad {a\overwithdelims()b}\quad\boxed{\dfrac{1}{1+\frac12}}`,
			`\symup{Abc}\quad\symit{Abc}\quad\symbf{Abc}\quad\symbfsfit{Abc}\quad\symfrak{Abc}\quad\symbb{ABC}`,
			`x\xLongleftarrow{f} y \xLongrightarrow{g} z\quad\mqty(\imat{3})`,
			`\begin{align*}\MoveEqLeft f(x) + f(y)\\&=x+y\end{align*}`,
		}},
		{"notation", "STIX Two", false, 860, []string{
			`\left\llbracket \frac{x}{y} \right\rrbracket \quad \bigl\llparenthesis x \bigr\rrparenthesis \quad \left\llangle\begin{matrix}1\\2\\3\end{matrix}\right\rrangle \qquad \llbracket A\rrbracket`,
			`\int_B f(x)\,dx \quad \fint_B f(x)\,dx \quad \dashint_a^b f(x)\,dx \quad \ddashint_R f\,dA \quad \esssup_{x\in E}f(x)\qquad\wideparen{ABC}`,
			`\ce{Fe^3+ + SCN^- <=> [FeSCN]^2+}\qquad\ce{N2 + 3 H2 <=>[Fe][400~^\circ C] 2 NH3}`,
			`\textcolor[HTML]{DC3027}{x^2}+\textcolor[rgb]{0.1,0.4,0.7}{y^2}=\textcolor[RGB]{12,127,82}{z^2}\quad\color[gray]{.4}x+y`,
			`\bbox[lightyellow,5px,border: 1px solid darkorange]{e^{i\pi}+1=0}\qquad \bbox[lightblue,4pt]{\frac{1}{1+x}}`,
			`\enclose{circle}[mathcolor=red]{x}\quad\enclose{roundedbox}{x+y}\quad\enclose{circle,box}{z}\quad\enclose{actuarial}{n}\qquad \enclose{longdiv}{12345}`,
			`\enclose{updiagonalstrike,downdiagonalstrike}{a+b}\qquad\enclose{horizontalstrike}[mathcolor=blue]{xyz}\qquad\enclose{left,right}{A}\quad\enclose{box}{\sqrt{a+b}}`,
			`\scalebox{0.75}{$x^2$}\quad x^2\quad \scalebox{1.5}{$x^2$}\qquad \vect{AB}+\vect{BC}=\vect{AC}`,
			`\oiintclockwise_S F\,dS\quad\oiintctrclockwise_S F\,dS\quad\oiiintclockwise_V g\,dV\quad\oiiintctrclockwise_V g\,dV\qquad\left\langle\!\left\langle x\right\rangle\!\right\rangle`,
			`\begin{empheq}[box=\fbox]{align}x&=a\\y&=b\end{empheq}\qquad \begin{empheq}[left=\empheqlbrace]{align}x+y&=2\\x-y&=0\end{empheq}`,
		}},
		{"measurements", "STIX Two", false, 740, []string{
			`c=\qty{2.998e8}{\metre\per\second}\qquad N_A=\qty{6.02214076e23}{\per\mole}`,
			`g=\SI[per-mode=fraction]{9.81}{\metre\per\second\squared}\quad\approx \qty[per-mode=symbol]{9.8}{\m\per\s\squared}`,
			`\unit{\joule\per\mole\per\kelvin}=\unit[per-mode=symbol]{\joule\per\mole\per\kelvin}=\unit[per-mode=fraction]{\joule\per\mole\per\kelvin}`,
			`V=\qty{3.5}{\cubic\centi\metre}\quad R=\SI{50}{\kilo\ohm}\quad I=\SI{1.5}{\milli\ampere}`,
			`\theta=\ang{12;34;56}\quad \ang{90}=\frac{\pi}{2}\,\unit{\radian}\quad T=\qty{25}{\degreeCelsius}`,
			`\num{1.23(4)e-5}\quad\qtylist{1;2;3}{\second}\quad\qtyrange{2}{5}{\micro\metre}`,
			`\qtyproduct{2 x 3 x 4}{\metre}\qquad \qty(a+b)\qty[x+y]\qty{t}`,
			`\require{mhchem}\ce{Na+ + Cl- -> NaCl}\qquad\require{cancel}\frac{\cancel{a}b}{\cancel{a}c}=\frac{b}{c}`,
			`\mathchoice{D}{T}{S}{s} + x^{\mathchoice{D}{T}{S}{s}} + x_{y_{\mathchoice{D}{T}{S}{s}}}+\frac{\mathchoice{D}{T}{S}{s}}{2}`,
			`f''^2 + g'^{n+1}\qquad \pu{1.23(4)e5 m s-2}\qquad \pu{75.3 J // mol K}`,
		}},
		{"proofs", "Fira Math", false, 730, []string{
			`\begin{prooftree}\AxiomC{$P$}\AxiomC{$P\to Q$}\RightLabel{MP}\BinaryInfC{$Q$}\end{prooftree}`,
			`\begin{prooftree}\AxiomC{$A$}\AxiomC{$B$}\dashedLine\BIC{$A\land B$}\AxiomC{$C$}\BIC{$(A\land B)\land C$}\end{prooftree}`,
			`\begin{prooftree}\AXC{A}\AXC{B}\AXC{C}\rootAtTop\TIC{D}\end{prooftree}`,
			`\ce{C\bond{~}C\bond{~-}C\bond{~--}C\bond{-~-}C\bond{...}C\bond{....}C}`,
			`\ce{2H2 + O2 -> 2H2O}\qquad\pu{9.81 m/s^2}`,
			`\text{速度}=\dv{x}{t}\qquad\dv{\dv{f}{x}}{x}=\dv[2]{f}{x}\qquad \pdv{f}{x}{y}`,
			`\text{😊🎉✅⭐}`,
			`\begin{cases*}x^2&if $x\geq0$\\ -x&otherwise\end{cases*}`,
		}},
		{"calculus", "Fira Math", false, 670, []string{
			`\lim_{n\to\infty}\left(1+\frac{1}{n}\right)^n=e\qquad\prod_{k=1}^n k=n!`,
			`\sum_{k=0}^{\infty}\frac{x^k}{k!}=e^x\qquad\int_0^1x^2\,dx=\frac13`,
			`\iint_D f(x,y)\,dx\,dy\qquad\oint_C \mathbf F\cdot d\mathbf r`,
			`\frac{\partial^2 u}{\partial t^2}=c^2\nabla^2u\qquad\ddot x+\omega^2x=0`,
			`X\sim\mathcal N(\mu,\sigma^2),\quad p(x)=\frac{1}{\sigma\sqrt{2\pi}}\exp\left(-\frac{(x-\mu)^2}{2\sigma^2}\right)`,
			`\mathbb{E}[X]=\sum_{k=0}^\infty k\,P(X=k)\quad P(A\mid B)=\frac{P(B\mid A)P(A)}{P(B)}`,
			`i\hbar\frac{\partial}{\partial t}\ket{\psi}=\hat H\ket{\psi}`,
		}},
		{"environments", "STIX Two", true, 760, []string{
			`f(x)=\begin{cases}x^2,&\text{当 }x\ge0\\-x,&\text{其他情况}\end{cases}`,
			`\begin{aligned}(x+1)^2&=(x+1)(x+1)\\&=x^2+2x+1\end{aligned}`,
			`\left\{\begin{aligned}2x+y&=7\\x-y&=2\end{aligned}\right.\quad\Longrightarrow\quad\begin{pmatrix}x\\y\end{pmatrix}=\begin{pmatrix}3\\1\end{pmatrix}`,
			`\begin{bmatrix}A&\begin{pmatrix}1\\0\end{pmatrix}\\[4pt]\begin{matrix}u&v\end{matrix}&\sqrt{y}\end{bmatrix}\qquad\left[\begin{smallmatrix}a&b\\c&d\end{smallmatrix}\right]`,
			`\left[\begin{array}{cc|c}1&2&3\\\hline 4&5&6\end{array}\right]\quad\begin{vmatrix}a&b\\c&d\end{vmatrix}=ad-bc`,
			`\begin{CD}X @>f>> Y\\ @VgVV @VVhV \\Z @>k>> W\end{CD}`,
			`\text{平均速度}=\frac{\text{总路程}}{\text{总时间}}`,
		}},
		{"symbols", "Fira Math", false, 680, []string{
			`\alpha\beta\gamma\delta\epsilon\varepsilon\zeta\eta\theta\vartheta\iota\kappa\varkappa\lambda\mu\nu\xi\pi\varpi\rho\varrho\sigma\varsigma\tau\upsilon\phi\varphi\chi\psi\omega`,
			`\neg(p\wedge q)\iff\neg p\vee\neg q,\qquad A\cap(B\cup C)=(A\cap B)\cup(A\cap C)`,
			`\widehat{ABC}+\widecheck{xyz}+\widetilde{ABCD}+\utilde{MN}+\overlinesegment{AB}+\underlinesegment{CD}`,
			`\hat{x}+\bar y+\tilde z+\check a+\breve b+\mathring c+\dot x+\ddot x+\vec v+\overrightarrow{AB}+\underrightarrow{AB}`,
			`\overbrace{a+\cdots+a}^{n\text{ terms}}=na,\qquad\underbrace{1+\dots+1}_{k}=k`,
			`\overline{z_1z_2}=\bar z_1\bar z_2\qquad \mathcal{ABC123}\mathscr{XYZ456}\mathfrak{g012}`,
			`\boxed{x=\frac{-b\pm\sqrt{b^2-4ac}}{2a}}\qquad\textcolor{red}{a}+\textcolor{blue}{b}=c`,
			`\ce{2H2 + O2 -> 2H2O}\quad\pu{9.81 m/s^2}\quad U=220\phase{-30^\circ}\,\mathrm V\quad a_\angln`,
			`\mathreflectbox{x^2}+\reflectbox{$\frac12$}\qquad x^2+\frac12\qquad\cancel{x}+\bcancel{y}+\xcancel{z}`,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			a.state.Settings.Appearance.RenderMath = true
			a.state.Settings.Appearance.MathScale = 140
			a.state.Settings.Appearance.MathFont = tc.family
			source := "$$\n" + strings.Join(tc.formulas, "\n$$\n\n$$\n") + "\n$$"
			tt := sizedMathMessageTester(t, a, 760, tc.height, tc.dark, source)
			defer tt.Close()
			var encoded bytes.Buffer
			if err := png.Encode(&encoded, tt.Image()); err != nil {
				t.Fatal(err)
			}
			saveMathEvidence(t, tc.name, encoded.Bytes())
			var bottom float32
			for _, src := range tc.formulas {
				k := mathViewKey{source: src, family: tc.family, mode: mathrender.Display}
				entry := a.math.cache.entries[k]
				if entry == nil {
					t.Errorf("missing formula %s", src)
					continue
				}
				if errors.Is(entry.result.err, mathrender.ErrTextFont) {
					t.Logf("system text font unavailable for %q: %v", src, entry.result.err)
					continue
				}
				if entry.result.err != nil || entry.result.formula == nil {
					t.Errorf("%s: %v", src, entry.result.err)
					continue
				}
				r, ok := tt.Find(src)
				if !ok || r.Y < bottom || r.W <= 0 || r.H <= 0 || r.Y+r.H > float32(tc.height) || r.X < 0 || r.X+r.W > 760 {
					t.Errorf("bounds %+v, previous bottom %.2f for %s", r, bottom, src)
				}
				bottom = r.Y + r.H
			}
			t.Logf("last formula bottom %.2f", bottom)
		})
	}
}

func TestMathStreamKeepsSourceUntilClosed(t *testing.T) {
	const src = `\int_0^1 x^2\,dx=\frac13`
	for _, tc := range []struct {
		name, begin, end string
		mode             mathrender.Mode
	}{
		{"display", "$$\n", "\n$$", mathrender.Display},
		{"brackets", "\\[\n", "\n\\]", mathrender.Display},
		{"math", "```math\n", "\n```", mathrender.Display},
		{"latex", "```latex\n", "\n```", mathrender.Display},
		{"tex", "```tex\n", "\n```", mathrender.Display},
		{"inline", "test $", "$", mathrender.Inline},
		{"paren", "test \\(", "\\)", mathrender.Inline},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			a.state.Settings.Appearance.RenderMath = true
			a.state.Settings.Appearance.MathFont = "Fira Math"
			text := ui.NewSignal(tc.begin + src)
			done := ui.NewSignal(false)
			tt := ui.NewTester(func() {
				ui.Current().DisableAnimations()
				a.prepareTranscriptMarkdown()
				markdown.Stream(text, done, &a.md)
			}, 500, 240)
			defer tt.Close()
			tt.Advance(2 * time.Second)
			key := mathViewKey{source: src, family: "Fira Math", mode: tc.mode}
			if a.math.cache != nil && a.math.cache.entries[key] != nil {
				t.Fatal("unclosed source was submitted to the layout worker")
			}
			if !tt.HasText("frac13") {
				t.Errorf("incomplete source disappeared: %v", tt.Texts())
			}
			text.Set(tc.begin + src + tc.end + "\n")
			tt.Frame()
			tt.Advance(2 * time.Second)
			done.Set(true)
			tt.Frame()
			tt.Advance(time.Second)
			if a.math.cache == nil || a.math.cache.entries[key] == nil || a.math.cache.entries[key].result.formula == nil {
				t.Fatalf("completed source not rendered: %v", tt.Texts())
			}
			label := src
			if tc.mode == mathrender.Inline {
				label = strings.TrimPrefix(tc.begin, "test ") + src + tc.end
			}
			if rect, ok := tt.Find(label); !ok || rect.H < 15 {
				t.Fatalf("no integral: %v", rect)
			}
		})
	}
}

func TestMathInlineAndDisplayContexts(t *testing.T) {
	a := testApp(t)
	a.state.Settings.Appearance.RenderMath = true
	a.state.Settings.Appearance.MathFont = "Fira Math"
	const sum = `\sum_{i=1}^n i`
	source := "**行内** $" + sum + "$，分式 \\(\\frac12\\)，定积分 \\(\\int_0^1 x^2\\,dx\\)。\n\n$$\n" + sum + "\n$$\n\n| 项目 | 公式 |\n| --- | --- |\n| 括号 | \\(x^2\\) |\n| 美元 | $y^2$ |\n\n金额 $12.50 和 $20.00，代码 `$x+1$`。"
	tt := mathMessageTester(t, a, 650, false, source)
	defer tt.Close()
	for range 3 {
		tt.Frame()
	}
	for src, mode := range map[string]mathrender.Mode{sum: mathrender.Inline, "x^2": mathrender.Inline, "y^2": mathrender.Inline, `\frac12`: mathrender.Inline, `\int_0^1 x^2\,dx`: mathrender.Inline} {
		k := mathViewKey{source: src, family: "Fira Math", mode: mode}
		if entry := a.math.cache.entries[k]; entry == nil || entry.result.formula == nil {
			t.Errorf("missing %s", src)
		}
	}
	if entry := a.math.cache.entries[mathViewKey{source: sum, family: "Fira Math", mode: mathrender.Display}]; entry == nil || entry.result.formula == nil {
		t.Error("display math reused the inline cache entry")
	}
	if len(a.math.cache.entries) != 6 {
		t.Errorf("unexpected math entries: %v", a.math.cache.entries)
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, tt.Image()); err != nil {
		t.Fatal(err)
	}
	saveMathEvidence(t, "mixed", encoded.Bytes())
}

func TestMathRichParagraphsAndCopy(t *testing.T) {
	a := testApp(t)
	a.state.Settings.Appearance.RenderMath = true
	a.state.Settings.Appearance.MathFont = "Fira Math"
	const src = "示例 **$x^2$** 和 \\(\\frac13\\)，<i>斜体</i> $\\alpha$。"
	for _, user := range []bool{false, true} {
		t.Run(fmt.Sprintf("user=%v", user), func(t *testing.T) {
			tt := ui.NewTester(func() {
				ui.Current().DisableAnimations()
				a.palette = design.Palette("gcode", false)
				a.prepareTranscriptMarkdown()
				root := ui.Column().Style(s.Width(s.Fill)).Selectable()
				a.linkSelection = linkui.BeginSelection(root)
				root.Children(func() { markdown.View(src, a.transcriptOptions("math", user)) })
				a.linkSelection.Menu(root)
			}, 620, 180)
			defer tt.Close()
			tt.Frame()
			for _, label := range []string{`$x^2$`, `\(\frac13\)`, `$\alpha$`} {
				if r, ok := tt.Find(label); !ok || r.W <= 0 || r.H <= 0 {
					t.Fatalf("missing %s: %v", label, tt.Texts())
				}
			}
			tt.ClickAt(ui.Point{X: 6, Y: 12})
			tt.Command("selectAll")
			tt.Command("copy")
			if got := tt.Clipboard(); got != `示例 $x^2$ 和 \(\frac13\)，斜体 $\alpha$。` {
				t.Errorf("clipboard %q", got)
			}
		})
	}
}

func TestMathInlineInNativeContent(t *testing.T) {
	a := testApp(t)
	a.state.Settings.Appearance.RenderMath = true
	a.state.Settings.Appearance.MathFont = "Fira Math"
	src := "## 标题 $\\sqrt{2}$\n\n图像 $x^2$ ![example](file:///fixture.png)\n\n脚注 \\(\\frac12\\)[^note] 和 <b>粗体 $y$</b>。\n\n[^note]: 参考 $z$\n\n> 引用 $\\beta$\n\n- 列表 \\(a+b\\)\n\n带链接 [公式 $\\sin x$](https://example.invalid) 及代码 `$a$`。"
	tt := mathMessageTester(t, a, 690, false, src)
	defer tt.Close()
	tt.Frame()
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, tt.Image()); err != nil {
		t.Fatal(err)
	}
	saveMathEvidence(t, "rich-paragraphs", encoded.Bytes())
	for _, label := range []string{`$\sqrt{2}$`, `$x^2$`, `\(\frac12\)`, `$y$`, `$z$`, `$\beta$`, `\(a+b\)`, `$\sin x$`} {
		r, ok := tt.Find(label)
		if !ok || r.W <= 0 || r.H <= 0 {
			t.Errorf("missing %s: %v", label, tt.Texts())
		}
	}
}

func TestMathWideInlineScroll(t *testing.T) {
	a := testApp(t)
	a.state.Settings.Appearance.RenderMath = true
	a.state.Settings.Appearance.MathFont = "Fira Math"
	src := "$A+" + strings.Repeat("x+", 42) + "Z$"
	tt := sizedMathMessageTester(t, a, 340, 200, false, "前文 "+src+" 后文")
	defer tt.Close()
	tt.Frame()
	save := func(name string) {
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, tt.Image()); err != nil {
			t.Fatal(err)
		}
		saveMathEvidence(t, "inline-"+name, encoded.Bytes())
	}
	save("first")
	before, ok := tt.Find(src)
	if !ok || before.W < 400 || before.X < 0 || before.X > 60 {
		t.Fatalf("wide inline object missing: %v", before)
	}
	tt.Scroll(ui.Point{X: 170, Y: before.Center().Y}, before.W*2, 0)
	tt.Advance(time.Second)
	save("last")
	after, ok := tt.Find(src)
	if !ok || after.X+after.W > 340 || after.X+after.W < 250 || !tt.HasText("后文") {
		t.Errorf("wide object not scrollable: %v -> %v", before, after)
	}
}

func TestMathWrappedCodeAndBareEnvironments(t *testing.T) {
	const expr = `\int_0^1 x^2\,dx=\frac13`
	const env = `\begin{align*}
a&=b+c\\
x&=y+1
\end{align*}`
	const matrix = `\begin{bmatrix}1&2\\3&4\end{bmatrix}`
	const product = matrix + "\n" + matrix + "\n=\n" + matrix
	const emphasis = `\begin{empheq}[box=\fbox]{align}x&=a\\y&=b\end{empheq}`
	const cases = `\begin{cases}
x^2 & x\ge0\\
- x & x<0
\end{cases}`
	for _, tc := range []struct{ name, src, tex string }{
		{"wrap-display", "```latex\n$$\n" + expr + "\n$$\n```", expr},
		{"wrap-brackets", "```tex\n\\[" + expr + "\\]\n```", expr},
		{"wrap-inline", "```math\n$" + expr + "$\n```", expr},
		{"wrap-parens", "```math\n\\(" + expr + "\\)\n```", expr},
		{"bare", env, env},
		{"bare-empheq", emphasis, emphasis},
		{"bare-matrix", matrix, matrix},
		{"bare-product", product, product},
		{"bare-negative-row", cases, cases},
		{"bare-prose-after", cases + "\n下文继续。", cases},
		{"bare-prose-before", "分段函数如下\n" + cases, cases},
		{"bare-prose-inline", matrix + " 是一个矩阵。", ""},
		{"literal", "`" + matrix + "`", ""},
		{"nonmath", "```go\n" + matrix + "\n```", ""},
		{"explanation", "使用 " + matrix + " 举例", ""},
		{"ordinary", `\begin{document}My paper\end{document}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			a.state.Settings.Appearance.RenderMath = true
			a.state.Settings.Appearance.MathFont = "Fira Math"
			tt := mathMessageTester(t, a, 500, false, tc.src)
			defer tt.Close()
			if tc.tex == "" {
				if a.math.cache != nil && len(a.math.cache.entries) != 0 {
					t.Errorf("ordinary text treated as math: %v", tt.Texts())
				}
				return
			}
			if a.math.cache == nil {
				t.Fatalf("no math from %s", tc.src)
			}
			entry := a.math.cache.entries[mathViewKey{source: tc.tex, family: "Fira Math", mode: mathrender.Display}]
			if entry == nil || entry.result.formula == nil {
				t.Fatalf("missing layout for %q, %v", tc.tex, tt.Texts())
			}
		})
	}
}
