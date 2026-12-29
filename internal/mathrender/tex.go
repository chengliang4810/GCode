package mathrender

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/caelyreth/untie"
	"github.com/caelyreth/untie/identity"
	"github.com/caelyreth/untie/ir"
)

// These are fixed TeX primitives for the renderer. The box commands reserve
// space in the surrounding expression, including in scripts and fractions.
var builtins = func() map[string]untie.Macro {
	commands := map[string]untie.Macro{
		"begingroup":       {Body: "{"},
		"endgroup":         {Body: "}"},
		"mathchoice":       {Body: `{{#1}{#2}{#3}{#4}}`, Args: 4},
		"mapsfrom":         {Body: `\mathrel{↤}`},
		"vline":            {Body: `\vert`},
		"bbox":             {Body: `\boxed{#1}`, Args: 1},
		"wideparen":        {Body: `\overparen{#1}`, Args: 1},
		"esssup":           {Body: `\operatorname*{ess\,sup}`},
		"essinf":           {Body: `\operatorname*{ess\,inf}`},
		"restr":            {Body: `\left.#1\right|_{#2}`, Args: 2},
		"vect":             {Body: `\overrightarrow{#1}`, Args: 1},
		"celsius":          {Body: `{}^\circ\mathrm{C}`},
		"micro":            {Body: `\mathrm{µ}`},
		"iddots":           {Body: `⋰`},
		"ointop":           {Body: `\mathop{\oint}`},
		"arrowvert":        {Body: `\vert`},
		"Arrowvert":        {Body: `\Vert`},
		"bracevert":        {Body: `\vert`},
		"mit":              {Body: `\it`},
		"oldstyle":         {Body: `\rm`},
		"Tiny":             {Body: `\tiny`},
		"SMALL":            {Body: `\scriptsize`},
		"Small":            {Body: `\footnotesize`},
		"HUGE":             {Body: `\Huge`},
		"stackbin":         {Body: `\mathbin{\overset{#1}{#2}}`, Args: 2},
		"overunderset":     {Body: `\overset{#1}{\underset{#2}{#3}}`, Args: 3},
		"goodbreak":        {Body: `\allowbreak`},
		"badbreak":         {Body: `\allowbreak`},
		"nonscript":        {},
		"framebox":         {Body: `\boxed{\text{#1}}`, Args: 1},
		"makebox":          {Body: `\text{#1}`, Args: 1},
		"strut":            {Body: `\vphantom{(}`},
		"skew":             {Body: `{{#2{#3\mkern#1mu}}\mkern-#1mu}`, Args: 3},
		"textbardbl":       {Body: "‖"},
		"nobreak":          {},
		"intertext":        {Body: `\text{#1}\\`, Args: 1},
		"shortintertext":   {Body: `\text{#1}\\`, Args: 1},
		"vcenter":          {Body: `\begin{matrix}#1\end{matrix}`, Args: 1},
		"vtop":             {Body: `\boxed{#1}`, Args: 1},
		"vbox":             {Body: `\boxed{#1}`, Args: 1},
		"prescript":        {Body: `{}^{#1}_{#2}{#3}`, Args: 3},
		"dd":               {Body: `\mathrm{d}`},
		"grad":             {Body: `\nabla`},
		"curl":             {Body: `\nabla\times`},
		"divergence":       {Body: `\nabla\cdot`},
		"laplacian":        {Body: `\nabla^2`},
		"vb":               {Body: `\mathbf{#1}`, Args: 1},
		"va":               {Body: `\vec{\mathbf{#1}}`, Args: 1},
		"vu":               {Body: `\hat{\mathbf{#1}}`, Args: 1},
		"vdot":             {Body: `\boldsymbol{\cdot}`},
		"cross":            {Body: `\times`},
		"vnabla":           {Body: `\boldsymbol{\nabla}`},
		"divsymbol":        {Body: `\div`},
		"real":             {Body: `\Re`},
		"imaginary":        {Body: `\Im`},
		"pv":               {Body: `\mathcal P`},
		"PV":               {Body: `\mathrm{P.V.}`},
		"flatfrac":         {Body: `{#1}/{#2}`, Args: 2},
		"qq":               {Body: `\quad\text{#1}\quad`, Args: 1},
		"qqstar":           {Body: `\text{#1}\quad`, Args: 1},
		"qc":               {Body: `,\quad`},
		"qcc":              {Body: `\quad\text{c.c.}\quad`},
		"expval":           {Body: `\left\langle#1\right\rangle`, Args: 1},
		"iiiint":           {Body: `\int\!\iiint`},
		"idotsint":         {Body: `\int\!\cdots\!\int`},
		"RR":               {Body: `\mathbb{R}`},
		"NN":               {Body: `\mathbb{N}`},
		"ZZ":               {Body: `\mathbb{Z}`},
		"QQ":               {Body: `\mathbb{Q}`},
		"CC":               {Body: `\mathbb{C}`},
		"Q":                {Body: `\mathbb{Q}`},
		"C":                {Body: `\mathbb{C}`},
		"i":                {Body: "ı"},
		"j":                {Body: "ȷ"},
		"angstrom":         {Body: `\mathrm{Å}`},
		"ointctrclockwise": {Body: `\mathop{∳}\nolimits`},
		"mathbbm":          {Body: `\mathbb{#1}`, Args: 1},
		"mathds":           {Body: `\mathbb{#1}`, Args: 1},
		"widebar":          {Body: `\overline{#1}`, Args: 1},
		"overarc":          {Body: `\overparen{#1}`, Args: 1},
		"order":            {Body: `\mathcal{O}\left(#1\right)`, Args: 1},
		"eval":             {Body: `\left.#1\right\rvert`, Args: 1},
		"pqty":             {Body: `\left(#1\right)`, Args: 1},
		"bqty":             {Body: `\left[#1\right]`, Args: 1},
		"Bqty":             {Body: `\left\{#1\right\}`, Args: 1},
		"vqty":             {Body: `\left|#1\right|`, Args: 1},
		"comm":             {Body: `\left[#1,#2\right]`, Args: 2},
		"acomm":            {Body: `\left\{#1,#2\right\}`, Args: 2},
		"innerproduct":     {Body: `\left\langle #1\middle|#2\right\rangle`, Args: 2},
		"outerproduct":     {Body: `\left|#1\right\rangle\!\left\langle #2\right|`, Args: 2},
		"mel":              {Body: `\left\langle #1\middle|#2\middle|#3\right\rangle`, Args: 3},
		"cancelto":         {Body: `{\cancel{#2}}^{#1}`, Args: 2},
		"expectation":      {Body: `\mel{#2}{#1}{#2}`, Args: 2},
		"abs":              {Body: `\left|#1\right|`, Args: 1},
		"norm":             {Body: `\left\lVert#1\right\rVert`, Args: 1},
		"floor":            {Body: `\left\lfloor#1\right\rfloor`, Args: 1},
		"ceil":             {Body: `\left\lceil#1\right\rceil`, Args: 1},
		"angln":            {Body: `\boxed{n}`},
		"angl":             {Body: `\boxed{#1}`, Args: 1},
		"phase":            {Body: `\boxed{#1}`, Args: 1},
		"mathreflectbox":   {Body: `\boxed{#1}`, Args: 1},
		"reflectbox":       {Body: `\boxed{\hbox{#1}}`, Args: 1},
	}
	for _, name := range []string{
		"widehat", "widecheck", "widetilde", "utilde", "hat", "check", "tilde", "vec",
		"overlinesegment", "underlinesegment", "overgroup", "undergroup", "overparen", "underparen",
		"overrightarrow", "overleftarrow", "overleftrightarrow", "overleftharpoon", "overrightharpoon",
		"underrightarrow", "underleftarrow", "underleftrightarrow",
	} {
		commands[name] = untie.Macro{Body: `\boxed{#1}`, Args: 1}
	}
	addMathTools(commands)
	addAlphabets(commands)
	for name, symbol := range doubleFences {
		class := `\mathopen`
		if name[0] == 'r' {
			class = `\mathclose`
		}
		commands[name] = untie.Macro{Body: class + "{" + symbol + "}"}
	}
	for name, symbol := range map[string]string{
		"sumint": "⨋", "intbar": "⨍", "dashint": "⨍", "intBar": "⨎", "ddashint": "⨎", "fint": "⨏",
		"cirfnint": "⨐", "awint": "⨑", "rppolint": "⨒", "scpolint": "⨓", "npolint": "⨔", "pointint": "⨕",
		"sqint": "⨖", "intlarhk": "⨗", "intx": "⨘", "intcap": "⨙", "intcup": "⨚", "upint": "⨛", "lowint": "⨜",
		"varoiint": "∯", "varointclockwise": "∲", "varointctrclockwise": "∳",
	} {
		commands[name] = untie.Macro{Body: `\mathop{` + symbol + `}\nolimits`}
	}
	for prefix, symbol := range map[string]string{"iint": "∬", "iiint": "∭", "oiint": "∬", "oiiint": "∭", "varoiint": "∬", "varoiiint": "∭"} {
		for _, direction := range []string{"clockwise", "ctrclockwise"} {
			commands[prefix+direction] = untie.Macro{Body: `\mathop{` + symbol + `}\nolimits`}
		}
	}
	for _, name := range []string{"rank", "diag", "tr", "Tr", "Res", "erf", "erfc", "sgn", "sech", "csch", "arccot", "arcsec", "arccsc", "arcsinh", "arccosh", "arctanh", "arsinh", "arcosh", "artanh", "asin", "acos", "atan", "acot", "asec", "acsc"} {
		commands[name] = untie.Macro{Body: `\operatorname{` + name + "}"}
	}
	for _, word := range strings.Fields("if then else otherwise unless given using assume since let for all even odd integer and or as in") {
		commands["q"+word] = untie.Macro{Body: `\quad\text{` + word + `}\quad`}
	}
	for name, symbol := range map[string]string{"sine": "sin", "cosine": "cos", "tangent": "tan", "cotangent": "cot", "secant": "sec", "cosecant": "csc"} {
		commands[name] = untie.Macro{Body: `\` + symbol}
		commands["hyp"+name] = untie.Macro{Body: `\` + symbol + "h"}
		commands["arc"+name] = untie.Macro{Body: `\arc` + symbol}
		commands["a"+name] = commands["a"+symbol]
	}
	for name, op := range map[string]string{"logarithm": "log", "naturallogarithm": "ln", "exponential": "exp", "Probability": "Pr", "determinant": "det"} {
		commands[name] = untie.Macro{Body: `\` + op}
	}
	for _, prefix := range []string{"p", "b", "v", "B", "V"} {
		commands[prefix+"mqty"] = untie.Macro{Body: matrixBody(prefix, "#1", false), Args: 1}
		if prefix != "B" && prefix != "V" {
			commands["s"+prefix+"mqty"] = untie.Macro{Body: matrixBody(prefix, "#1", true), Args: 1}
		}
	}
	for long, short := range map[string]string{
		"absolutevalue": "abs", "trace": "tr", "commutator": "comm", "anticommutator": "acomm",
		"ketbra": "outerproduct", "matrixelement": "mel", "expectationvalue": "expval",
		"vectorbold": "vb", "vectorarrow": "va", "vectorunit": "vu",
		"gradient": "grad", "gradientnabla": "vnabla", "dotproduct": "vdot", "cp": "cross", "crossproduct": "cross",
		"divisionsymbol": "divsymbol", "Trace": "Tr", "principalvalue": "pv", "Residue": "Res", "diffd": "dd",
		"qqtext": "qq", "qcomma": "qc", "ev": "expval", "dyad": "outerproduct", "op": "outerproduct",
		"ip": "innerproduct", "matrixel": "mel", "pb": "acomm", "poissonbracket": "acomm", "evaluated": "eval",
		"Pmqty": "pmqty", "sPmqty": "spmqty", "mdet": "vmqty", "matrixdeterminant": "vmqty", "smdet": "svmqty",
	} {
		commands[long] = commands[short]
	}
	return commands
}()

var unbracedSpace = regexp.MustCompile(`\\hspace\s*([+-]?(?:\d+(?:\.\d*)?|\.\d+)\s*(?:em|ex|mu|pt|px|mm|cm|in))`)
var shiftedRule = regexp.MustCompile(`\\rule\s*\[([^][{}]+)\]\s*(\{[^{}]*\}\s*\{[^{}]*\})`)

var bundledExtension = regexp.MustCompile(`\\require\s*\{(?:ams|amsmath|amssymb|amscd|bbox|boldsymbol|braket|bussproofs|cancel|cases|color|empheq|enclose|mathtools|mhchem|physics|siunitx|unicode)\}`)

func prepareTeX(source string) (string, error) {
	source, literals := protectLiterals(source)
	if definition.MatchString(source) {
		return "", errors.New("custom math commands are not supported")
	}
	if strings.Contains(source, `\require`) {
		source = bundledExtension.ReplaceAllString(source, " ")
	}
	if strings.Contains(source, "color") {
		var err error
		source, err = colorNotation(source)
		if err != nil {
			return "", err
		}
	}
	if strings.Contains(source, "'") {
		source = primePower.ReplaceAllStringFunc(source, combinePrimePower)
	}
	if strings.Contains(source, `\pu`) {
		source = physicalUnit.ReplaceAllStringFunc(source, physicalQuantity)
	}
	source = dimensionCommand.ReplaceAllStringFunc(source, normalizeDimension)
	if primitives.MatchString(source) {
		var err error
		source, err = plainNotation(source)
		if err != nil {
			return "", err
		}
	}
	if strings.Contains(source, `\chemfig`) {
		source = linearChain.ReplaceAllStringFunc(source, chainFormula)
	}
	if strings.Contains(source, `\ce{`) {
		source = chemistryNotation(source)
	}
	if strings.Contains(source, `\begin{prooftree}`) {
		var err error
		source, err = proofTrees(source)
		if err != nil {
			return "", err
		}
	}
	if strings.Contains(source, `\bond{`) {
		source = chemicalBonds.Replace(source)
	}
	if strings.Contains(source, `\rule`) {
		// The parser accepts but discards the optional vertical shift.
		source = shiftedRule.ReplaceAllString(source, `\raisebox{$1}{\(\rule$2\)}`)
	}
	if rowEnd.MatchString(source) {
		source = rowEnd.ReplaceAllString(source, `\\`)
	}
	if plainMatrix.MatchString(source) {
		var err error
		source, err = plainArrays(source)
		if err != nil {
			return "", err
		}
	}
	if strings.Contains(source, `cases*}`) {
		var err error
		source, err = textCases(source)
		if err != nil {
			return "", err
		}
	}
	if alignmentHelper.MatchString(source) {
		var err error
		source, err = alignmentNotation(source)
		if err != nil {
			return "", err
		}
	}
	if strings.Contains(source, `\begin{`) {
		var err error
		source, err = tableNotation(source)
		if err != nil {
			return "", err
		}
		source = environments.Replace(source)
	}
	if strings.Contains(source, `\mathmakebox`) || strings.Contains(source, `\makebox`) || strings.Contains(source, `\framebox`) {
		source = sizedMathBoxes(source)
	}
	if strings.Contains(source, `\unicode`) {
		source = unicodeHex.ReplaceAllString(source, `{\char"$1}`)
		source = unicodeDecimal.ReplaceAllString(source, `{\char$1}`)
	}
	if strings.Contains(source, `root{`) {
		source = adjustedRoot.ReplaceAllStringFunc(source, rootIndex)
	}
	source = physics(source, 0)
	if matrixGenerator.MatchString(source) {
		var err error
		source, err = generatedMatrices(source)
		if err != nil {
			return "", err
		}
	}
	if strings.Contains(source, `\hspace`) {
		source = unbracedSpace.ReplaceAllString(source, `\hspace{$1}`)
	}
	if strings.Contains(source, `\begin{CD}`) {
		var err error
		source, err = commutativeDiagrams(source)
		if err != nil {
			return "", err
		}
	}
	if strings.Contains(source, `\\`) {
		source = standaloneRows(source)
	}
	if len(literals) != 0 {
		source = strings.NewReplacer(literals...).Replace(source)
	}
	return source, nil
}

var environments = strings.NewReplacer(
	`\begin{displaymath}`, `{\displaystyle `, `\end{displaymath}`, `}`,
	`\begin{math}`, `{\textstyle `, `\end{math}`, `}`,
	`\begin{lgathered}`, `\begin{darray}{l}`, `\end{lgathered}`, `\end{darray}`,
	`\begin{rgathered}`, `\begin{darray}{r}`, `\end{rgathered}`, `\end{darray}`,
	`\begin{crampedsubarray}`, `\cramped{\begin{subarray}`, `\end{crampedsubarray}`, `\end{subarray}}`,
	`\begin{xalignat}`, `\begin{alignat}`, `\end{xalignat}`, `\end{alignat}`,
	`\begin{xalignat*}`, `\begin{alignat*}`, `\end{xalignat*}`, `\end{alignat*}`,
	`\begin{xxalignat}`, `\begin{alignat*}`, `\end{xxalignat}`, `\end{alignat*}`,
	`\begin{psmallmatrix*}`, `\left(\begin{smallmatrix*}`, `\end{psmallmatrix*}`, `\end{smallmatrix*}\right)`,
	`\begin{bsmallmatrix*}`, `\left[\begin{smallmatrix*}`, `\end{bsmallmatrix*}`, `\end{smallmatrix*}\right]`,
	`\begin{Bsmallmatrix*}`, `\left\{\begin{smallmatrix*}`, `\end{Bsmallmatrix*}`, `\end{smallmatrix*}\right\}`,
	`\begin{vsmallmatrix*}`, `\left|\begin{smallmatrix*}`, `\end{vsmallmatrix*}`, `\end{smallmatrix*}\right|`,
	`\begin{Vsmallmatrix*}`, `\left\Vert\begin{smallmatrix*}`, `\end{Vsmallmatrix*}`, `\end{smallmatrix*}\right\Vert`,
	`\begin{psmallmatrix}`, `\left(\begin{smallmatrix}`, `\end{psmallmatrix}`, `\end{smallmatrix}\right)`,
	`\begin{bsmallmatrix}`, `\left[\begin{smallmatrix}`, `\end{bsmallmatrix}`, `\end{smallmatrix}\right]`,
	`\begin{Bsmallmatrix}`, `\left\{\begin{smallmatrix}`, `\end{Bsmallmatrix}`, `\end{smallmatrix}\right\}`,
	`\begin{vsmallmatrix}`, `\left|\begin{smallmatrix}`, `\end{vsmallmatrix}`, `\end{smallmatrix}\right|`,
	`\begin{Vsmallmatrix}`, `\left\Vert\begin{smallmatrix}`, `\end{Vsmallmatrix}`, `\end{smallmatrix}\right\Vert`,
	`\begin{multlined}`, `\begin{multline}`, `\end{multlined}`, `\end{multline}`,
	`\begin{subequations}`, `{`, `\end{subequations}`, `}`,
	`\begin{aligned}`, `\begin{matrix}\displaystyle\begin{aligned}`, `\end{aligned}`, `\end{aligned}\end{matrix}`,
	`\begin{alignedat}`, `\begin{matrix}\displaystyle\begin{alignedat}`, `\end{alignedat}`, `\end{alignedat}\end{matrix}`,
	`\begin{gathered}`, `\begin{matrix}\displaystyle\begin{gathered}`, `\end{gathered}`, `\end{gathered}\end{matrix}`,
	`\begin{multline*}`, `\begin{multline}`, `\end{multline*}`, `\end{multline}`,
	`\begin{eqnarray}`, `\begin{array}{rcl}`, `\end{eqnarray}`, `\end{array}`,
	`\begin{eqnarray*}`, `\begin{array}{rcl}`, `\end{eqnarray*}`, `\end{array}`,
	`\begin{flalign}`, `\begin{align}`, `\end{flalign}`, `\end{align}`,
	`\begin{flalign*}`, `\begin{align*}`, `\end{flalign*}`, `\end{align*}`,
)

// The TeX frontend resolves mathchoice in the root mode. Keep all four
// groups until we know the style of their actual position in the tree.
func resolveChoices(root *ir.Formula, source string, mode Mode) error {
	var selectBranch func(ir.Node, ir.MathSize) error
	selectBranch = func(node ir.Node, size ir.MathSize) error {
		if local := node.NodeBase().Size; local != ir.SizeInherit {
			size = local
		}
		switch n := node.(type) {
		case *ir.Row:
			at := n.Span.Start
			if len(n.Items) == 4 && n.Items[0].NodeBase().Span == n.Span &&
				at >= 0 && at < len(source) && controlWord(source[at:]) == "mathchoice" {
				if size < ir.SizeDisplay || size > ir.SizeScriptScript {
					return errors.New("invalid mathchoice style")
				}
				branch, ok := n.Items[size-ir.SizeDisplay].(*ir.Row)
				if !ok || branch.Span != n.Span {
					return errors.New("invalid mathchoice arguments")
				}
				n.Items = branch.Items
			}
		case *ir.Style:
			if n.SetSize {
				size = n.NewSize
			}
		case *ir.Fraction, *ir.Table:
			size = min(size+1, ir.SizeScriptScript)
		}
		for _, child := range ir.Children(node) {
			childSize := size
			switch n := node.(type) {
			case *ir.Scripts:
				if child != n.BaseItem {
					childSize = min(max(size+1, ir.SizeScript), ir.SizeScriptScript)
				}
			case *ir.Radical:
				if child == n.Index {
					childSize = ir.SizeScriptScript
				}
			}
			if err := selectBranch(child, childSize); err != nil {
				return err
			}
		}
		return nil
	}
	size := ir.SizeText
	if mode == Display {
		size = ir.SizeDisplay
	}
	for _, tag := range root.Tags {
		if tag.Body != nil {
			if err := selectBranch(tag.Body, ir.SizeText); err != nil {
				return err
			}
		}
	}
	return selectBranch(root.Root, size)
}

// A grouping row hides the OpenType kerning table of a single script
// glyph. Keep styled groups and multi-symbol scripts intact.
func scriptGlyph(node ir.Node) ir.Node {
	child := node
	for {
		row, ok := child.(*ir.Row)
		if !ok || len(row.Items) != 1 || row.Base != ir.NewBase(ir.KindRow, row.Span) {
			break
		}
		child = row.Items[0]
	}
	if g, ok := child.(*ir.Glyph); ok {
		return g
	}
	return node
}

func missing(node ir.Node) bool {
	row, ok := node.(*ir.Row)
	return ok && len(row.Items) == 0 && row.Span.IsDetached()
}

func prepareLayout(root *ir.Formula, source string) (decorations, []rune, error) {
	var id identity.NodeID
	var marks decorations
	var symbols []rune
	record := func(text string) {
		for _, r := range text {
			if r >= utf8.RuneSelf && !unicode.IsSpace(r) && !unicode.In(r, unicode.Cf, unicode.Variation_Selector) {
				symbols = append(symbols, r)
			}
		}
	}
	var invalid error
	err := ir.WalkFormula(root, limits, func(node ir.Node) bool {
		if invalid != nil {
			return false
		}
		id++
		node.NodeBase().NodeID = id
		switch n := node.(type) {
		case *ir.Row:
			n.Items = marks.leadingSpaces(n.Items)
		case *ir.Fenced:
			n.Body = marks.leadingSpaces(n.Body)
		case *ir.Scripts:
			if row, ok := n.BaseItem.(*ir.Row); ok && len(row.Items) == 1 && row.Class == ir.ClassLarge {
				if g, ok := row.Items[0].(*ir.Glyph); ok && integralGlyph(g.Text) {
					n.BaseItem = g
				}
			}
			n.Top, n.Bottom = scriptGlyph(n.Top), scriptGlyph(n.Bottom)
			n.TopRight, n.BottomRight = scriptGlyph(n.TopRight), scriptGlyph(n.BottomRight)
			n.TopLeft, n.BottomLeft = scriptGlyph(n.TopLeft), scriptGlyph(n.BottomLeft)
			at := n.BaseItem.NodeBase().Span.End
			if at >= 0 && at < n.Span.End && strings.HasPrefix(strings.TrimLeft(source[at:n.Span.End], " \n\t\r"), `\displaylimits`) {
				n.Limits = ir.LimitsDisplay
			}
		case *ir.Fraction:
			if missing(n.Numerator) || missing(n.Denominator) {
				invalid = errors.New("incomplete fraction")
			} else if n.Bar && n.Span.Start >= 0 {
				invalid = marks.fraction(n, source[n.Span.Start:n.Span.End])
			}
		case *ir.Table:
			if n.Span.Start >= 0 {
				body := source[n.Span.Start:n.Span.End]
				if strings.Contains(body, `\cline`) || strings.Contains(body, `\multicolumn`) {
					marks = append(marks, decoration{node: n, command: body})
				}
			}
			if n.Role == ir.TableRoleCases {
				n.ColumnGap = ir.RawLength(ir.LengthEm, 700000)
			}
			if len(n.Rows) == 1 && len(n.Rows[0].Cells) == 1 && missing(n.Rows[0].Cells[0]) {
				invalid = errors.New("empty matrix")
			}
		case *ir.SizedDelimiter:
			if n.Span.Start >= 0 {
				if glyph := doubleFenceAt(source[n.Span.Start:]); glyph != "" {
					n.Text = glyph
				}
			}
			record(n.Text)
		case *ir.Glyph:
			if (n.Text == "∬" || n.Text == "∭") && n.Span.Start >= 0 {
				if cmd := controlWord(source[n.Span.Start:]); strings.HasSuffix(cmd, "clockwise") {
					marks = append(marks, decoration{node: n, command: cmd})
				}
			}
			if (n.Text == "[" || n.Text == "]") && n.Span.Start >= 0 {
				if glyph := doubleFenceAt(source[n.Span.Start:]); glyph != "" {
					n.Text = glyph
				}
			}
			record(n.Text)
			chooseVariant(n)
		case *ir.Text:
			record(n.Text)
		case *ir.Multiline:
			if n.Span.Start >= 0 {
				body := source[n.Span.Start:n.Span.End]
				if strings.HasPrefix(body, `\begin{multline}`) || strings.Contains(body, `\MoveEqLeft`) {
					marks = append(marks, decoration{node: n, command: body})
				}
			}
		case *ir.Box:
			if n.Span.Start < 0 || n.Span.Start >= len(source) {
				return true
			}
			command := controlWord(source[n.Span.Start:])
			if command == "bbox" || command == "enclose" || command == "scalebox" {
				invalid = marks.formatBox(n, source[n.Span.Start:], command)
				return invalid == nil
			}
			if command == "vbox" || command == "vtop" {
				marks.alignTable(n, command == "vbox")
				return true
			}
			if applyAlphabet(n, command) {
				return true
			}
			if strings.HasPrefix(command, "cramped") {
				style := ir.NewStyle(n.Body.NodeBase().Span, n.Body)
				style.SetCramped, style.Cramped = true, true
				n.HasBorder, n.Padding, n.Body = false, [4]ir.Length{}, style
				return true
			}
			if command == "overarc" || command == "wideparen" {
				command = "overparen"
			}
			if command == "vect" {
				command = "overrightarrow"
			}
			if command == "va" || command == "vectorarrow" {
				command = "vec"
			}
			if command == "vu" || command == "vectorunit" {
				command = "hat"
			}
			if n.HasBorder && marks.reserve(n, command) {
				return true
			}
			if n.HasBorder && n.Padding == [4]ir.Length{} {
				for i := range n.Padding {
					n.Padding[i] = ir.RawLength(ir.LengthEm, 220000)
				}
			}
		}
		return true
	})
	if err != nil {
		return nil, nil, err
	}
	return marks, symbols, invalid
}

func integralGlyph(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return (r >= '∫' && r <= '∳') || (r >= '⨋' && r <= '⨜')
}

// Mathematical script and fraktur alphabets have no Greek letters or
// digits. Likewise there are no mathematical italic digits.
func chooseVariant(g *ir.Glyph) {
	r, _ := utf8.DecodeRuneInString(g.Text)
	if integralGlyph(g.Text) {
		g.Class = ir.ClassLarge
	}
	if unicode.Is(unicode.Latin, r) {
		return
	}
	switch g.Variant {
	case ir.VariantScript, ir.VariantFraktur:
		g.Variant = ir.VariantAuto
	case ir.VariantBoldScript, ir.VariantBoldFraktur:
		g.Variant = ir.VariantBold
	case ir.VariantItalic:
		if unicode.IsDigit(r) {
			g.Variant = ir.VariantNormal
		}
	case ir.VariantBoldItalic:
		if unicode.IsDigit(r) {
			g.Variant = ir.VariantBold
		}
	}
}

func controlWord(s string) string {
	if len(s) == 0 || s[0] != '\\' {
		return ""
	}
	end := 1
	for end < len(s) && (s[end] >= 'a' && s[end] <= 'z' || s[end] >= 'A' && s[end] <= 'Z') {
		end++
	}
	return s[1:end]
}
