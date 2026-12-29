package mathrender

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/caelyreth/untie/display"
	"github.com/caelyreth/untie/geometry"
)

func compareDrawings(t *testing.T, src, expected, family string, mode Mode) {
	t.Helper()
	render := func(input string) *Formula {
		t.Helper()
		f, err := Render(t.Context(), input, family, mode)
		if err != nil {
			t.Fatalf("%s: %v", input, err)
		}
		// Grouping adds syntax nodes without affecting the drawing.
		for i := range f.Items {
			f.Items[i].NodeID = 0
		}
		return f
	}
	got, want := render(src), render(expected)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s mode %v, %s vs %s: %vx%v vs %vx%v", family, mode, src, expected, got.Width, got.Height, want.Width, want.Height)
	}
}

func TestCompactArgumentsMatchExplicitGroups(t *testing.T) {
	for short, explicit := range map[string]string{
		`\int_0^1 x^2\,dx=\frac13`:       `\int_0^1 x^2\,dx=\frac{1}{3}`,
		`\frac 1 {2x}`:                   `\frac{1}{2x}`,
		`\tfrac{a^{2}}b`:                 `\tfrac{a^{2}}{b}`,
		`\dfrac\alpha\beta`:              `\dfrac{\alpha}{\beta}`,
		`\frac{1+\frac12}3`:              `\frac{1+\frac{1}{2}}{3}`,
		`\frac123`:                       `\frac{1}{2}3`,
		`\binom 52`:                      `\binom{5}{2}`,
		`\adjustlimits\lim_α\sup_β f`:    `\adjustlimits\lim_{α}\sup_{β} f`,
		`\adjustlimits\lim_\%\sup_\pi f`: `\adjustlimits\lim_{\%}\sup_{\pi} f`,
	} {
		t.Run(short, func(t *testing.T) {
			compareDrawings(t, short, explicit, "Fira Math", Display)
		})
	}
}

func TestPrimeWithSuperscript(t *testing.T) {
	for command, explicit := range map[string]string{
		`f''^2`:      `f^{\prime\prime 2}`,
		`x_i'^n`:     `x_i^{\prime n}`,
		`g'^{n+1}`:   `g^{\prime n+1}`,
		`h''^\alpha`: `h^{\prime\prime\alpha}`,
		`x'^{y'^2}`:  `x^{\prime y^{\prime 2}}`,
	} {
		for family := range faceFiles {
			compareDrawings(t, command, explicit, family, Display)
		}
	}
}

func TestColorAndFrameDrawings(t *testing.T) {
	for src, expected := range map[string]string{
		`\textcolor[rgb]{0.1,0.4,0.7}{xyz}`:                      `\textcolor{#1a66b3}{xyz}`,
		`\color[gray]{.5}x`:                                      `\color{#808080}x`,
		`\color[HTML]{dc3027}x`:                                  `\color[RGB]{220,48,39}x`,
		`\color[cmyk]{1,0,0,0}x`:                                 `\color{cyan}x`,
		`\fcolorbox[RGB]{255,0,0}[gray]{.5}{$x$}`:                `\fcolorbox{red}{#808080}{$x$}`,
		`\ce{Fe^3+ + SCN^- <=> [FeSCN]^2+}`:                      `\ce{Fe^3+ + SCN^- <=> {[FeSCN]}^2+}`,
		`\ce{A ->[Fe][400~^\circ C] B}`:                          `\ce{A ->[Fe][400 °C] B}`,
		`\begin{empheq}[box=\fbox]{align}x&=a\\y&=b\end{empheq}`: `\boxed{\begin{align}x&=a\\y&=b\end{align}}`,
	} {
		for _, mode := range []Mode{Inline, Display} {
			compareDrawings(t, src, expected, "STIX Two", mode)
		}
	}
	plain, err := Render(t.Context(), "x", "STIX Two", Display)
	if err != nil {
		t.Fatal(err)
	}
	frame, err := Render(t.Context(), `\bbox[lightblue,5px,border: 1px solid red]{x}`, "STIX Two", Display)
	if err != nil {
		t.Fatal(err)
	}
	if len(frame.Items) != 3 || math.Abs(float64(frame.Width-plain.Width-10)) > .02 ||
		math.Abs(float64(frame.Height-plain.Height-10)) > .02 {
		t.Fatalf("incorrect padding or missing background/border: %.2fx%.2f => %.2fx%.2f, %d items", plain.Width, plain.Height, frame.Width, frame.Height, len(frame.Items))
	}
	fill, stroke := false, false
	for _, it := range frame.Items {
		color := it.Paint.Explicit
		if it.Paint.HasExplicit && color.A == 255 {
			fill = fill || (color.R == 173 && color.G == 216 && color.B == 230)
			stroke = stroke || (color.R == 255 && color.G == 0 && color.B == 0)
		}
	}
	if !fill || !stroke {
		t.Fatal("missing lightblue fill or red outline")
	}
}

func TestExtendedFencesAndIntegrals(t *testing.T) {
	for family := range faceFiles {
		t.Run(family, func(t *testing.T) {
			render := func(src string, mode Mode) *Formula {
				t.Helper()
				f, err := Render(t.Context(), src, family, mode)
				if err != nil {
					t.Fatalf("%s: %v", src, err)
				}
				return f
			}
			for _, src := range []string{`\left\llbracket\frac{x}{y}\right\rrbracket`, `\left\llparenthesis\frac{x}{y}\right\rrparenthesis`, `\left\llangle\frac{x}{y}\right\rrangle`} {
				f := render(src, Display)
				plain := render(`\left[\frac{x}{y}\right]`, Display)
				if len(f.Items) < 5 || f.Items[0].Bound.Height < .8*(f.Height-2) || reflect.DeepEqual(f.Paths, plain.Paths) {
					t.Errorf("missing or unstretched double delimiter in %s", src)
				}
			}
			normal := render(`\left(x\right)`, Display)
			tight := render(`\left(\!x\right)`, Display)
			if len(tight.Items) != 3 || tight.Items[1].Bound.X >= normal.Items[1].Bound.X || tight.Width >= normal.Width {
				t.Errorf("leading negative space did not shift x and reduce advance: %v => %v", normal.Width, tight.Width)
			}
			cw := render(`\oiintclockwise_S f`, Display)
			ccw := render(`\oiintctrclockwise_S f`, Display)
			if cw.Width != ccw.Width || cw.Height != ccw.Height || reflect.DeepEqual(cw.Paths, ccw.Paths) {
				t.Error("opposite integral contours must keep metrics and reverse the arrow")
			}
			for _, src := range []string{`\fint`, `\dashint`, `\ddashint`} {
				small, big := render(src, Inline), render(src, Display)
				if big.Height < small.Height || family == "STIX Two" && big.Height < 1.4*small.Height {
					t.Errorf("unexpected %s size: inline %.2f display %.2f", src, small.Height, big.Height)
				}
			}
		})
	}
}

func TestMeasurementDrawings(t *testing.T) {
	for command, explicit := range map[string]string{
		`\pu{1.23(4)e5}`:                                       `\num{1.23(4)e5}`,
		`\pu{1.23(4)e5 m s-2}`:                                 `{1.23(4)\times 10^5\,\mathrm{m\,s^{-2}}}`,
		`\pu{75.3 J // mol K}`:                                 `{75.3\,\frac{\mathrm{J}}{\mathrm{mol\,K}}}`,
		`\pu{123 kJ//mol}`:                                     `{123\,\frac{\mathrm{kJ}}{\mathrm{mol}}}`,
		`\unit{\metre^2\cdot\second^{-1}}`:                     `\mathrm{m^{2}\cdot s^{-1}}`,
		`\unit{\kg\,\metre\second^{-2}}`:                       `\mathrm{kg\,m\,s^{-2}}`,
		`\unit{\metre/\second^2}`:                              `\mathrm{m\,s^{-2}}`,
		`\num{1.23e-4}`:                                        `{1.23\times 10^{-4}}`,
		`\num{6.022(4)E+23}`:                                   `{6.022(4)\times 10^{23}}`,
		`\num{+-2e3}`:                                          `{\pm 2\times 10^{3}}`,
		`\ang{12;34;56}`:                                       `12^\circ 34^\prime 56^{\prime\prime}`,
		`\ang{;;1}`:                                            `1^{\prime\prime}`,
		`\ang{-0;12;}`:                                         `-0^\circ 12^\prime`,
		`\qty{9.81}{\metre\per\second\squared}`:                `{9.81\,\mathrm{m\,s^{-2}}}`,
		`\qty{1.23e-4}{\micro\metre}`:                          `{1.23\times 10^{-4}\,\mathrm{\mu m}}`,
		`\SI{20}{\kilo\ohm}`:                                   `{20\,\mathrm{k\Omega}}`,
		`\qty{5.0}{\percent}`:                                  `{5.0\,\mathrm{\%}}`,
		`\si{\square\centi\metre}`:                             `\mathrm{cm^2}`,
		`\unit{\kg\per\cubic\metre}`:                           `\mathrm{kg\,m^{-3}}`,
		`\unit{\joule\per\mole\per\kelvin}`:                    `\mathrm{J\,mol^{-1}\,K^{-1}}`,
		`\unit[per-mode=symbol]{\joule\per\mole\per\kelvin}`:   `\mathrm{J/(mol\,K)}`,
		`\unit[per-mode=fraction]{\joule\per\mole\per\kelvin}`: `\mathrm{\frac{J}{mol\,K}}`,
		`\unit[per-mode=repeated-symbol]{\joule\per\mole\per\kelvin}`: `\mathrm{J/mol/K}`,
		`\qtyrange{1}{2}{\ms}`:       `{1\,\mathrm{ms}\text{ to }2\,\mathrm{ms}}`,
		`\numlist{1;2;3}`:            `{1,2\text{ and }3}`,
		`\qtyproduct{2 x 3}{\m}`:     `{2\,\mathrm{m}\times 3\,\mathrm{m}}`,
		`\qty(a+b)`:                  `\left(a+b\right)`,
		`\qty{x+y}`:                  `\left\{x+y\right\}`,
		`\qty[x^2+y^2]`:              `\left[x^2+y^2\right]`,
		`\require{cancel}\cancel{x}`: `\cancel{x}`,
		`\require{mhchem}\ce{H2O}`:   `\ce{H2O}`,
	} {
		t.Run(command, func(t *testing.T) {
			for _, mode := range []Mode{Display, Inline} {
				compareDrawings(t, command, explicit, "Fira Math", mode)
			}
		})
	}
}

func TestMathChoiceUsesLocalStyle(t *testing.T) {
	const choice = `\mathchoice{D}{T}{S}{s}`
	for _, tc := range []struct {
		source, want string
		mode         Mode
	}{
		{choice, "D", Display}, {choice, "T", Inline},
		{`x^{` + choice + `}`, `x^S`, Display},
		{`x_{` + choice + `}`, `x_{S}`, Display},
		{`x_{S}`, `x_S`, Display},
		{`x_{{S}}`, `x_{S}`, Display},
		{`x_` + choice, `x_S`, Display},
		{choice + `+a+b`, `D+a+b`, Display},
		{`\mathchoice{a+bc}{T}{S}{s}`, `a+bc`, Display},
		{`x_{a^{` + choice + `}}`, `x_{a^s}`, Inline},
		{`\frac{` + choice + `}{2}`, `\frac{T}{2}`, Display},
		{`\frac{1}{` + choice + `}`, `\frac{1}{S}`, Inline},
		{`\tfrac{1}{` + choice + `}`, `\tfrac{1}{S}`, Display},
		{`\dfrac{1}{` + choice + `}`, `\dfrac{1}{T}`, Inline},
		{`\sqrt[` + choice + `]{x}`, `\sqrt[s]{x}`, Display},
		{`\scriptstyle ` + choice, `\scriptstyle S`, Display},
		{`\displaystyle ` + choice, `\displaystyle D`, Inline},
		{`\begin{matrix}` + choice + `\end{matrix}`, `\begin{matrix}T\end{matrix}`, Display},
		{`a+\mathchoice{}{}{}{}b`, `a+{}b`, Inline},
		{`\mathchoice{x_{` + choice + `}}{t}{s}{z}`, `x_S`, Display},
	} {
		t.Run(tc.source, func(t *testing.T) {
			for family := range faceFiles {
				compareDrawings(t, tc.source, tc.want, family, tc.mode)
			}
		})
	}
}

func TestMathSymbolAdvanceAndMatrixGeometry(t *testing.T) {
	for family := range faceFiles {
		t.Run(family, func(t *testing.T) {
			for _, source := range []string{`\sum_{k=1}^n k`, `\int_0^1 x`, `\pi x`} {
				box, err := layout(t.Context(), source, family, Inline)
				if err != nil {
					t.Fatal(err)
				}
				first, last := box.Items[0].Bound, box.Items[len(box.Items)-1].Bound
				// Italic side bearings (especially Euler's pi) can extend
				// fractionally beyond the advance without touching the x.
				if first.X+first.Width > last.X+0.5 {
					t.Errorf("%q: leading operator overlaps last glyph: %v and %v", source, first, last)
				}
			}
			box, err := layout(t.Context(), `\begin{matrix}x&x\\x&x\end{matrix}`, family, Display)
			if err != nil {
				t.Fatal(err)
			}
			var glyphs []display.Item
			for _, item := range box.Items {
				if item.Kind == display.ItemGlyphPath {
					glyphs = append(glyphs, item)
				}
			}
			if len(glyphs) != 4 {
				t.Fatalf("got %d matrix elements", len(glyphs))
			}
			a, c, b, d := glyphs[0].Bound, glyphs[1].Bound, glyphs[2].Bound, glyphs[3].Bound
			if a.X != c.X || b.X != d.X || a.Y != b.Y || c.Y != d.Y || a.X+a.Width >= b.X || a.Y+a.Height >= c.Y {
				t.Fatalf("matrix cells overlap or are misaligned: %v", glyphs)
			}
			product, err := Render(t.Context(), `\begin{bmatrix}a&b\\c&d\end{bmatrix}\begin{bmatrix}x\\y\end{bmatrix}=\begin{bmatrix}ax+by\\cx+dy\end{bmatrix}`, family, Display)
			if err != nil || len(product.Items) < 23 {
				t.Fatalf("missing product glyphs or brackets: %v", err)
			}
		})
	}
}

func TestMatrixInExpressions(t *testing.T) {
	for _, env := range []string{"matrix", "pmatrix", "bmatrix", "vmatrix", "Vmatrix"} {
		t.Run(env, func(t *testing.T) {
			src := `n!+\frac{1}{\begin{ENV}\frac13&x^2\\\sqrt{y}&\alpha\\\end{ENV}^T}`
			if _, err := Render(t.Context(), strings.ReplaceAll(src, "ENV", env), "STIX Two", Display); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRenderRejectsIncompleteFractionsAndMatrices(t *testing.T) {
	for _, source := range []string{
		`\frac`, `\frac1`, `\frac{1}`, `\frac1^2`,
		`\begin{bmatrix}a&b`, `\begin{matrix}x\end{pmatrix}`, `\begin{bmatrix}\end{bmatrix}`,
		`\begin{unknown}x\end{unknown}`, `\begin{matrix}\unknown{x}\end{matrix}`,
		`\begin{matrix}{a&b}\end{matrix}`,
	} {
		t.Run(source, func(t *testing.T) {
			if _, err := Render(t.Context(), source, "Fira Math", Display); err == nil {
				t.Fatal("invalid input should retain its source")
			}
		})
	}
}

func BenchmarkMatrixSquare32(b *testing.B) {
	row := strings.Repeat("x&", 31) + "x"
	source := `\begin{bmatrix}` + strings.Repeat(row+`\\`, 31) + row + `\end{bmatrix}`
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Render(b.Context(), source, "Fira Math", Display); err != nil {
			b.Fatal(err)
		}
	}
}

func TestMathMultilinePositions(t *testing.T) {
	for family := range faceFiles {
		t.Run(family, func(t *testing.T) {
			equals, err := Render(t.Context(), "=", family, Display)
			if err != nil {
				t.Fatal(err)
			}
			for _, env := range []string{"aligned", "align", "split"} {
				source := `\begin{` + env + `}x+y+z&=1\\x&=1+2+3\end{` + env + `}`
				f, err := Render(t.Context(), source, family, Display)
				if err != nil {
					t.Fatal(err)
				}
				var points []display.Item
				for _, it := range f.Items {
					if it.Glyph == equals.Items[0].Glyph {
						points = append(points, it)
					}
				}
				if len(points) != 2 || math.Abs(float64(points[0].At.X-points[1].At.X)) > 0.5 || points[0].Bound.Y+points[0].Bound.Height >= points[1].Bound.Y {
					t.Errorf("%s: equals signs are not aligned on separate lines, %+v", env, points)
				}
			}
			f, err := Render(t.Context(), `\begin{multline}x\\xxxxxxxx\\x\end{multline}`, family, Display)
			if err != nil {
				t.Fatal(err)
			}
			if len(f.Items) != 10 {
				t.Fatalf("expected 10 letters, got %d", len(f.Items))
			}
			first, last := f.Items[0].Bound, f.Items[9].Bound
			if math.Abs(float64(first.X-f.Items[1].Bound.X)) > .5 || math.Abs(float64(last.X-f.Items[8].Bound.X)) > .5 || last.X <= first.X {
				t.Errorf("first and last lines not aligned to edges: %v, %v", first, last)
			}
		})
	}
}

func TestTallMathFences(t *testing.T) {
	for family := range faceFiles {
		t.Run(family, func(t *testing.T) {
			src := `\left\langle\begin{matrix}` + strings.Repeat(`x\\`, 7) + `x\end{matrix}\right\rangle`
			f, err := Render(t.Context(), src, family, Display)
			if err != nil {
				t.Fatal(err)
			}
			if len(f.Items) != 10 {
				t.Fatalf("expected eight cells and two fences, got %d items", len(f.Items))
			}
			top, bottom := f.Items[1].Bound, f.Items[8].Bound
			for _, i := range []int{0, 9} {
				b := f.Items[i].Bound
				if b.Y > top.Y+1 || b.Y+b.Height < bottom.Y+bottom.Height-1 || (i == 0 && b.X+b.Width > top.X) || (i == 9 && b.X < top.X+top.Width) {
					t.Errorf("fence %d %v must span and clear %v to %v", i, b, top, bottom)
				}
			}
		})
	}
}

func TestMathAccentClearance(t *testing.T) {
	for family := range faceFiles {
		t.Run(family, func(t *testing.T) {
			for _, name := range []string{"widehat", "widetilde", "vec", "overrightarrow", "overleftarrow", "overparen", "utilde", "underleftarrow", "underparen"} {
				f, err := Render(t.Context(), `\`+name+`{ABg}`, family, Display)
				if err != nil {
					t.Fatal(err)
				}
				if len(f.Items) != 4 {
					t.Fatalf("%s: unexpected item count %d", name, len(f.Items))
				}
				under := strings.HasPrefix(name, "u")
				var mark display.Item
				var body geometry.Rect
				for _, it := range f.Items {
					if it.Em == 1 {
						mark = it
						continue
					}
					if body.Height == 0 || (!under && it.Bound.Y < body.Y) || (under && it.Bound.Y+it.Bound.Height > body.Y+body.Height) {
						body = it.Bound
					}
				}
				if mark.Em == 0 || body.Height == 0 {
					t.Fatalf("missing %s or body", name)
				}
				for _, part := range f.Paths[mark.PathIndex].Segments {
					if part.Op == geometry.SegClose {
						continue
					}
					n := 1
					if part.Op == geometry.SegQuadTo {
						n = 2
					}
					if part.Op == geometry.SegCubeTo {
						n = 3
					}
					for _, p := range part.Points[:n] {
						y := p.Y*mark.Em + mark.At.Y
						if (!under && y >= body.Y) || (under && y <= body.Y+body.Height) {
							t.Fatalf("%s touches glyph at %.3f, body %v", name, y, body)
						}
					}
				}
			}
		})
	}
}

func TestRuleHeightsAndBondLayers(t *testing.T) {
	for _, tc := range []struct {
		src              string
		layers, segments int
	}{
		{`A\rule[.4em]{.5em}{.05em}B`, 1, 1},
		{`\ce{H\bond{~}C}`, 1, 3},
		{`\ce{H\bond{~-}C}`, 2, 4},
		{`\ce{H\bond{~--}C}`, 3, 5},
		{`\ce{H\bond{-~-}C}`, 3, 5},
	} {
		f, err := Render(t.Context(), tc.src, "Fira Math", Display)
		if err != nil {
			t.Fatal(err)
		}
		heights := map[int]bool{}
		count := 0
		for _, it := range f.Items {
			if it.Kind != display.ItemRule {
				continue
			}
			count++
			y := it.Bound.Y + it.Bound.Height
			if y >= 0 {
				t.Errorf("unraised rule in %s at %f", tc.src, y)
			}
			heights[int(math.Round(float64(y)))] = true
		}
		if len(heights) != tc.layers || count != tc.segments {
			t.Errorf("%s: got %d layers and %d strokes, want %d and %d", tc.src, len(heights), count, tc.layers, tc.segments)
		}
	}
}

func TestExplicitFractionOptions(t *testing.T) {
	for family := range faceFiles {
		t.Run(family, func(t *testing.T) {
			for _, src := range []string{`\genfrac{}{}{2pt}{}{x}{y}`, `{x\above{2pt} y}`, `\genfrac ( ] {2pt}{0}x{y}`} {
				f, err := Render(t.Context(), src, family, Display)
				if err != nil {
					t.Fatal(err)
				}
				found := false
				for _, it := range f.Items {
					if it.Kind == display.ItemRule {
						found = true
						if math.Abs(float64(it.Bound.Height)-8.0/3) > 0.01 {
							t.Errorf("wrong 2pt bar for %s: %v", src, it.Bound)
						}
					}
				}
				if !found {
					t.Errorf("no bar for %s", src)
				}
			}
			var firstX []float32
			for _, align := range []string{"[l]", "", "[r]"} {
				f, err := Render(t.Context(), `\cfrac`+align+`{1}{1234}`, family, Display)
				if err != nil {
					t.Fatal(err)
				}
				if len(f.Items) != 6 {
					t.Fatalf("alignment appeared as content for %s", align)
				}
				firstX = append(firstX, f.Items[0].Bound.X)
			}
			if firstX[0]+2 >= firstX[1] || firstX[1]+2 >= firstX[2] {
				t.Errorf("numerator offsets: %v", firstX)
			}
		})
	}
}

func TestArrayColumnsAndRanges(t *testing.T) {
	f, err := Render(t.Context(), `\begin{array}[t]{*{3}{c}}a&b&c\\\cline{2-3}d&e&f\end{array}`, "Fira Math", Display)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Items) != 7 {
		t.Fatalf("unexpected array elements: %d", len(f.Items))
	}
	bar := f.Items[6]
	a, b, c := f.Items[0].Bound, f.Items[2].Bound, f.Items[4].Bound
	if bar.Kind != display.ItemRule || bar.Bound.X <= a.X+a.Width || bar.Bound.X >= b.X || bar.Bound.X+bar.Bound.Width < c.X+c.Width {
		t.Fatalf("rule must span columns 2 to 3, got %v and cells %v %v %v", bar.Bound, a, b, c)
	}
	for _, src := range []string{`\begin{aligned}[t]x&=1\\y&=2\end{aligned}`, `\begin{array}{r@{\,=\,}l}x&1\\y&2\end{array}`} {
		f, err := Render(t.Context(), src, "Fira Math", Display)
		if err != nil || len(f.Items) != 6 {
			t.Fatalf("expected two equations from %s, got %v", src, err)
		}
	}
}

func TestLiteralTeXAndComments(t *testing.T) {
	for _, src := range []string{
		`\verb!f''^2!`, `\verb|\require{cancel}|`, `\text{f''^2}`,
		`\verb|\def\foo{x}|`, `\verb|\begin{aligned}|`, `\verb|\dv{x}{t}|`,
		"a=1 % \\newcommand{\\hello}{x}\n+b", `x\% + \url{https://example.org/a%20b}`,
	} {
		got, err := prepareTeX(src)
		if got != src || err != nil {
			t.Errorf("literal %q rewritten to %q: %v", src, got, err)
		}
		if _, err := Render(t.Context(), src, "Fira Math", Display); err != nil {
			t.Errorf("literal %s: %v", src, err)
		}
	}
}

func TestExplicitAlignment(t *testing.T) {
	for family := range faceFiles {
		t.Run(family, func(t *testing.T) {
			draw := func(src string, count int) []display.Item {
				t.Helper()
				f, err := Render(t.Context(), src, family, Display)
				if err != nil {
					t.Fatal(err)
				}
				if len(f.Items) != count {
					t.Fatalf("%s: got %d items, want %d", src, len(f.Items), count)
				}
				return f.Items
			}
			rows := draw(`\begin{multline}xxxxx\\\shoveright{x}\\\shoveleft{x}\\x\end{multline}`, 8)
			closeX := func(a, b int) {
				if math.Abs(float64(rows[a].At.X-rows[b].At.X)) > .5 {
					t.Errorf("rows should line up at %d/%d, x positions %v vs %v", a, b, rows[a].At.X, rows[b].At.X)
				}
			}
			closeX(4, 5)
			closeX(0, 6)
			closeX(4, 7)
			cells := draw(`\begin{array}{ccc}\multicolumn{3}{l}{x}\\\multicolumn{3}{c}{x}\\\multicolumn{3}{r}{x}\\x&x&x\end{array}`, 6)
			for i := 0; i < 3; i++ {
				if math.Abs(float64(cells[i].At.X-cells[i+3].At.X)) > .5 {
					t.Errorf("spanning cell %d at x=%v, want %v", i, cells[i].At.X, cells[i+3].At.X)
				}
			}
			eq := draw("=", 1)[0].Glyph
			f, err := Render(t.Context(), `\begin{align}x&=1\\\Aboxed{y&=x+3}\\z&=5\end{align}`, family, Display)
			if err != nil {
				t.Fatal(err)
			}
			var x []float32
			for _, it := range f.Items {
				if it.Glyph == eq {
					x = append(x, it.At.X)
				}
			}
			if len(x) != 3 || math.Abs(float64(x[1]-x[0])) > 1 || math.Abs(float64(x[1]-x[2])) > 1 {
				t.Errorf("boxed equals signs at x=%v", x)
			}
			limits, err := Render(t.Context(), `\adjustlimits\lim_{x}\sup_{x^2}f`, family, Display)
			if err != nil {
				t.Fatal(err)
			}
			letter := draw(`\scriptstyle x`, 1)[0].Glyph
			var y []float32
			for _, it := range limits.Items {
				if it.Glyph == letter {
					y = append(y, it.At.Y)
				}
			}
			if len(y) != 2 || math.Abs(float64(y[0]-y[1])) > .5 || y[0] < .5*Em {
				t.Errorf("adjusted limits at y=%v", y)
			}
		})
	}
}

func TestDisplayLimitsInMathStyles(t *testing.T) {
	for _, tc := range []struct {
		mode    Mode
		control string
	}{{Display, `\limits`}, {Inline, `\nolimits`}} {
		for _, base := range []string{`\sum`, `\mathop{\mathrm{argmin}}`} {
			render := func(option string) *Formula {
				f, err := Render(t.Context(), base+option+`_{x\in X} f(x)`, "STIX Two", tc.mode)
				if err != nil {
					t.Fatal(err)
				}
				return f
			}
			got, want := render(`\displaylimits`), render(tc.control)
			if got.Width != want.Width || got.Height != want.Height {
				t.Errorf("%s displaylimits %v layout %.2f × %.2f, want %s %.2f × %.2f", base, tc.mode, got.Width, got.Height, tc.control, want.Width, want.Height)
			}
		}
	}
	const literal = `\verb|\displaylimits_{x}\cfrac[r]{a}{b}|`
	if parserSource(literal) != literal {
		t.Fatal("literal commands rewritten during layout preparation")
	}
}

func TestMathAlphabetVariants(t *testing.T) {
	for family := range faceFiles {
		t.Run(family, func(t *testing.T) {
			draw := func(src string) *Formula {
				f, err := Render(t.Context(), src, family, Display)
				if err != nil {
					t.Fatal(err)
				}
				return f
			}
			for _, pair := range [][2]string{
				{`\mathcal{A}`, `\symbfcal{A}`}, {`\mathfrak{x}`, `\symbffrak{x}`},
				{`\mathsf{A}`, `\mathsfit{A}`}, {`\mathsf{x}`, `\mathbfsf{x}`},
				{`\mathsfit{y}`, `\mathbfsfit{y}`}, {`\mathbf{A}`, `\mathbfit{A}`},
			} {
				plain, variant := draw(pair[0]), draw(pair[1])
				// Euler assigns distinct upright and italic glyphs the same outline.
				if len(plain.Items) != 1 || len(variant.Items) != 1 || (plain.Items[0].FontID == variant.Items[0].FontID && plain.Items[0].Glyph == variant.Items[0].Glyph) {
					t.Errorf("expected distinct single glyphs for %s and %s", pair[0], pair[1])
				}
			}
		})
	}
}

func TestBareRowsAndShiftedEquations(t *testing.T) {
	for _, tc := range []struct {
		src   string
		shift float32
	}{
		{`x\\x`, 0}, {`x\break x`, 0}, {`x&=1\\x&=2`, 0},
		{`\begin{align}\MoveEqLeft[1] x\\&x\end{align}`, Em},
		{`\begin{align}\MoveEqLeft x\\&x\end{align}`, 2 * Em},
	} {
		f, err := Render(t.Context(), tc.src, "Fira Math", Display)
		if err != nil {
			t.Fatal(err)
		}
		var positions []geometry.Point
		for _, it := range f.Items {
			if it.Glyph == f.Items[0].Glyph {
				positions = append(positions, it.At)
			}
		}
		if len(positions) != 2 || positions[1].Y <= positions[0].Y || math.Abs(float64(positions[1].X-positions[0].X-tc.shift)) > .5 {
			t.Errorf("expected two lines, second offset by %.1f, got %v for %s", tc.shift, positions, tc.src)
		}
	}
}

func TestTableBaselineOptions(t *testing.T) {
	for _, env := range []string{"array", "aligned", "gathered", "alignedat"} {
		for _, position := range []string{"t", "b", "c"} {
			arg := ""
			if env == "array" {
				arg = "{c}"
			}
			if env == "alignedat" {
				arg = "{1}"
			}
			src := `x+\begin{` + env + "}[" + position + "]" + arg + `x\\x\end{` + env + "}"
			f, err := Render(t.Context(), src, "Fira Math", Display)
			if err != nil {
				t.Errorf("%s: %v", src, err)
				continue
			}
			if len(f.Items) != 4 {
				t.Errorf("%s: %d items", src, len(f.Items))
				continue
			}
			y0, y1, y2 := f.Items[0].At.Y, f.Items[2].At.Y, f.Items[3].At.Y
			if position == "t" && math.Abs(float64(y0-y1)) > .5 || position == "b" && math.Abs(float64(y0-y2)) > .5 || position == "c" && !(y1 < y0 && y0 < y2) {
				t.Errorf("%s reference %v, first %v, last %v", src, y0, y1, y2)
			}
		}
	}
}
