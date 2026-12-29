package mathrender

import (
	"context"
	"errors"
	"math"
	"os"
	"strings"
	"testing"
)

func TestFormulaCorpus(t *testing.T) {
	data, err := os.ReadFile("testdata/formulas.txt")
	if err != nil {
		t.Fatal(err)
	}
	for family := range faceFiles {
		t.Run(family, func(t *testing.T) {
			group, count := "", 0
			for line, src := range strings.Split(string(data), "\n") {
				src = strings.TrimSpace(src)
				if src == "" {
					continue
				}
				if strings.HasPrefix(src, "# ") {
					group = src[2:]
					continue
				}
				for _, mode := range []Mode{Display, Inline} {
					f, err := Render(t.Context(), src, family, mode)
					if errors.Is(err, ErrTextFont) {
						t.Logf("system text font unavailable on this machine, %v", err)
						continue
					}
					if err != nil {
						t.Errorf("%s line %d, mode %v, %s: %v", group, line+1, mode, src, err)
						continue
					}
					if f.Width <= 2 || f.Height <= 2 || math.IsNaN(float64(f.Width*f.Height)) || len(f.Paths) == 0 || len(f.Items) == 0 {
						t.Errorf("%s line %d, mode %v, %s: invalid vector outline", group, line+1, mode, src)
					}
					count++
				}
			}
			t.Logf("%d inline and display layouts verified", count)
		})
	}
}

func FuzzMathInput(f *testing.F) {
	for _, seed := range []string{
		`\int_0^1 x^2\,dx=\frac13`, `\sqrt[3]{x}`, `\left(\frac{a}{b}\right)`,
		`\begin{bmatrix}a&b\\c&d\end{bmatrix}`, `\begin{array}{*{2}{r}}x&y\\\cline{1-2}u&v\end{array}`,
		`\qty(\dv[2]{x}{t})`, `\ce{H2O}`, `\verb|a%b|`, `\text{角度}`, `\sqrt{`,
		`x_{\mathchoice{D}{T}{S}{s}}`, `\adjustlimits\lim_α\sup_β f`,
		`\begin{array}[b]{cc}a&b\\c&d\end{array}`, `x&=1\\x&=2`,
		`\qty[per-mode=symbol]{1.23e-4}{\metre\per\second\squared}`, `\ang{12;34;56}`,
		`f''^2`, `\pu{1.23(4)e-3 kg m s-2}`,
		`\enclose{circle}[mathcolor=red]{x}`, `\bbox[lightblue,3pt]{x^2}`,
		`\left\llbracket\!\frac{1}{x}\right\rrbracket`, `\oiintctrclockwise_S f`, `\color[rgb]{0.2,0.6,1}x`,
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		formula, err := Render(t.Context(), src, "Fira Math", Display)
		if err != nil {
			if formula != nil || strings.HasPrefix(err.Error(), "math rendering failed:") {
				t.Fatalf("invalid render result for %q: %v", src, err)
			}
			return
		}
		area := float64(formula.Width * formula.Height)
		if area <= 0 || math.IsNaN(area) || math.IsInf(area, 0) || len(formula.Items) == 0 {
			t.Fatalf("invalid dimensions or empty content for %q", src)
		}
	})
}

func TestMathInputBoundaries(t *testing.T) {
	for _, src := range []string{
		`\def\foo{x}\foo`, `\gdef\foo{z}\foo`, `\newcommand{\foo}[1]{#1}\foo{x}`,
		`\renewcommand\sin{x}\sin y`, `\let\foo=\frac \foo12`, `\DeclareMathOperator{\foo}{foo}`,
		`\foo`, `\input{file.tex}`, `\includegraphics{file.png}`, `\usepackage{amsmath}`,
		`\left(1+x`, `\frac1_2`, `\sqrt{`, `\begin{CD}a @>f> b\end{CD}`,
		`\begin{CD}a @? b\end{CD}`, `\begin{CD}a @>b>> c`,
		`\begin{prooftree}\AXC{P}\BIC{Q}\end{prooftree}`,
		`\begin{prooftree}\AXC{P}\AXC{Q}\end{prooftree}`,
		`\begin{prooftree}\AXC{P}\noSuchRule{Q}\end{prooftree}`,
		`\begin{matrix}a&b\\\cline{1-3}x&y\end{matrix}`,
		`\begin{array}{*{5000000}{l}}x\end{array}`, `\begin{matrix}\hdotsfor{9000}\end{matrix}`,
		`\imat{1000000000000000000}`, `\xmat{x}{-1}{2}`, `\mqty(\zmat{1}{9999999999999999999})`,
		`\xmat*{aa}{64}{64}`, `\pmat{4}`, `\dmat{1,,2}`, `\admat{1,2,}`,
		`\begin{array}{cc}\multicolumn{3}{c}{x}\end{array}`, `\adjustlimits\lim_{x}`, `\Aboxed{a&b`,
		`\begin{array}{cc}\multicolumn{9999999}{l}{y}\end{array}`,
		`\tag{1}\label{foo} a=b \tag*{*}`, `\Genfrac{}{}{.4pt}{0}{a}{b}`,
		`\chemfig{*6(-=-=-=)}`, `\Deep \mathscr{F}`, `\hdotsfor{3}`,
		`\allowbreak`, `% only a comment`,
		`\mathchoice{a}{b}{c}`, `\mathchoice{a}`,
		`\require{unknown}\sqrt{2}`, `\unit{\per}`, `\ang{1;2;3;4}`,
		`\numrange{1}`, `\qtyrange{1}{2}`, `\numlist{1;;3}`,
		`\leftroot{-2}\sqrt[3]{x}`, `\enclose{unknown}{x}`, `\bbox[badcolor]{x}`,
		`\bbox[border: url(data)]{x}`, `\enclose{circle}[bad=1]{x}`, `\scalebox{1e20}{x}`,
		`\color[RGB]{256,0,0}x`, `\textcolor[rgb]{0,0,NaN}{x}`, `\color[invalid]{gray}x`,
		`\begin{empheq}[box=\invalid]{equation}x\end{empheq}`,
		string([]byte{0xff}), "\x00x",
	} {
		if result, err := Render(t.Context(), src, "Fira Math", Display); err == nil || result != nil {
			t.Errorf("unsupported or incomplete input %s produced output", src)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Render(ctx, `\int_0^1 x^2\,dx`, "STIX Two", Display); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled render: %v", err)
	}
}

func TestFormulaTextUsesActualGlyphs(t *testing.T) {
	mixed, err := engineFor("Fira Math", []rune("中文한글"))
	if errors.Is(err, ErrTextFont) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"한글", "中文", "文中한글"} {
		engine, err := engineFor("Fira Math", []rune(s))
		if err != nil || engine != mixed {
			t.Fatalf("font covering %s not reused: %v", s, err)
		}
	}
	for _, src := range []string{`\unicode{x4E2D}\unicode{25991}`, `\text{中文한글}`} {
		if _, err := Render(t.Context(), src, "Fira Math", Display); err != nil {
			t.Errorf("%s: %v", src, err)
		}
	}
}

func TestGeneratedMatrixEntries(t *testing.T) {
	for src, want := range map[string]string{
		`\imat{3}`:        `1&0&0\\0&1&0\\0&0&1`,
		`\zmat{2}{3}`:     `0&0&0\\0&0&0`,
		`\xmat*{a}{2}{1}`: `a_{{1}}\\a_{{2}}`,
		`\xmat*{a}{2}{2}`: `a_{{1}{1}}&a_{{1}{2}}\\a_{{2}{1}}&a_{{2}{2}}`,
		`\pmat{y}`:        `0&-i\\i&0`,
		`\dmat{{a,b},c}`:  `{a,b}&\\&c`,
		`\admat{a,b,c}`:   `&&a\\&b&\\c&&`,
	} {
		got, err := prepareTeX(`\mqty(` + src + ")")
		if err != nil || got != `\begin{pmatrix}`+want+`\end{pmatrix}` {
			t.Errorf("%s: %s, %v", src, got, err)
		}
	}
}

func TestMathModeAndColors(t *testing.T) {
	const src = `\sum_{i=1}^n i`
	display, err := layout(t.Context(), src, "Fira Math", Display)
	if err != nil {
		t.Fatal(err)
	}
	inline, err := layout(t.Context(), src, "Fira Math", Inline)
	if err != nil {
		t.Fatal(err)
	}
	if display.Bounds().Height <= inline.Bounds().Height {
		t.Fatalf("limits not stacked: %v, %v", display.Bounds(), inline.Bounds())
	}
	colored, err := Render(t.Context(), `x+\textcolor{red}{y}`, "Fira Math", Inline)
	if err != nil || len(colored.Items) != 3 || colored.Items[0].Paint.HasExplicit || !colored.Items[2].Paint.HasExplicit || colored.Items[2].Paint.Explicit.R != 255 || colored.Items[2].Paint.Explicit.B != 0 {
		t.Fatalf("theme or explicit color missing: %v", err)
	}
}
