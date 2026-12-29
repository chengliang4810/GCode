package mathrender

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/caelyreth/untie"
	"github.com/caelyreth/untie/display"
	"github.com/caelyreth/untie/geometry"
	"github.com/caelyreth/untie/identity"
	"github.com/caelyreth/untie/ir"
	"github.com/caelyreth/untie/source"
)

var doubleFences = map[string]string{
	"llbracket": "⟦", "rrbracket": "⟧", "lBrack": "⟦", "rBrack": "⟧",
	"llparenthesis": "⦇", "rrparenthesis": "⦈", "llangle": "⟪", "rrangle": "⟫",
	"lAngle": "⟪", "rAngle": "⟫",
}

var sizedDoubleFence = regexp.MustCompile(`\\(?:left|right|middle|[bB]igg?[lmr]?)\s*(\\[lr][a-zA-Z]+|[⟦⟧⦇⦈⟪⟫])`)

func doubleFenceAt(s string) string {
	cmd := controlWord(s)
	if cmd == "left" || cmd == "right" || cmd == "middle" || strings.HasPrefix(cmd, "big") || strings.HasPrefix(cmd, "Big") {
		s = strings.TrimLeft(s[len(cmd)+1:], " \r\n\t")
		cmd = controlWord(s)
	}
	r, _ := utf8.DecodeRuneInString(s)
	if strings.ContainsRune("⟦⟧⦇⦈⟪⟫", r) {
		return string(r)
	}
	return doubleFences[cmd]
}

// The parser accepts ordinary brackets for all size commands. Restore the
// double glyph in the parsed node before resolving OpenType variants.
func parseDoubleFence(s string) string {
	glyph := doubleFenceAt(s)
	if glyph == "" {
		return s
	}
	part := sizedDoubleFence.FindStringSubmatch(s)[1]
	bracket := "["
	if strings.Contains("⟧⦈⟫", glyph) {
		bracket = "]"
	}
	return strings.TrimSuffix(s, part) + bracket + strings.Repeat(" ", len(part)-1)
}

// Untie accepts these delimiters after \big but reports them as ordinary
// glyphs after \left and \right. Only resolve errors at actual fence nodes.
var verticalDelimiters = map[string]string{
	"/": "/", `\backslash`: `\`, `\uparrow`: "↑", `\downarrow`: "↓", `\updownarrow`: "↕",
	`\Uparrow`: "⇑", `\Downarrow`: "⇓", `\Updownarrow`: "⇕",
}

func checkDiagnostics(expr *untie.Expr, root *ir.Formula) error {
	var pending map[source.Range]untie.Diagnostic
	for _, d := range expr.Diagnostics() {
		if d.Severity != untie.SeverityError {
			continue
		}
		if d.Code != source.CodeInvalidValue || verticalDelimiters[string(d.Range.Slice(expr.Source()))] == "" {
			return d
		}
		if pending == nil {
			pending = make(map[source.Range]untie.Diagnostic)
		}
		pending[d.Range] = d
	}
	if len(pending) == 0 {
		return nil
	}
	err := ir.WalkFormula(root, limits, func(node ir.Node) bool {
		if fence, ok := node.(*ir.Fenced); ok {
			for _, edge := range []ir.Node{fence.Open, fence.Close} {
				if glyph, ok := edge.(*ir.Glyph); ok {
					if _, found := pending[glyph.Span]; found {
						glyph.Text = verticalDelimiters[glyph.Text]
						delete(pending, glyph.Span)
					}
				}
			}
		}
		return true
	})
	for _, d := range pending {
		return d
	}
	return err
}

type stretchTarget struct {
	frame identity.NodeID
	em    float32
}

// Some math fonts do not provide every size, or lack a usable assembly for
// tall delimiters. In that case, lay out the original glyphs at their natural
// advance and fit their outlines to the enclosing frame.
func typeset(ctx context.Context, engine *untie.Engine, root *ir.Formula, mode Mode) (*display.Box, error) {
	render := func() (*display.Box, error) {
		return engine.LayoutFormulaContextWithOptions(ctx, root, mode, untie.Style{Size: Em}, untie.LayoutOptions{Recovery: untie.RecoveryStrict})
	}
	box, err := render()
	if !errors.Is(err, untie.ErrInsufficientStretch) && !errors.Is(err, untie.ErrInvalidInput) {
		return box, err
	}
	targets := make(map[identity.NodeID]stretchTarget)
	walkErr := ir.WalkFormula(root, limits, func(node ir.Node) bool {
		switch n := node.(type) {
		case *ir.Fenced:
			n.Sizing = ir.AbsoluteDelimiterSizing(ir.Length{})
			for _, edge := range []ir.Node{n.Open, n.Close} {
				if edge != nil {
					targets[edge.NodeBase().NodeID] = stretchTarget{frame: n.NodeID}
				}
			}
		case *ir.SizedDelimiter:
			if n.Sizing.Value.Unit == ir.LengthEm {
				targets[n.NodeID] = stretchTarget{frame: n.NodeID, em: float32(n.Sizing.Value.Value) / 1e6}
				n.Sizing = ir.AbsoluteDelimiterSizing(ir.Length{})
			}
		}
		return true
	})
	if walkErr != nil || len(targets) == 0 {
		return nil, err
	}
	box, err = render()
	if err != nil {
		return nil, err
	}
	areas := hitAreas(box)
	for i := range box.Items {
		it := &box.Items[i]
		target, ok := targets[it.NodeID]
		if !ok || it.Kind != display.ItemGlyphPath || it.Bound.Height <= 0 {
			continue
		}
		frame := areas[target.frame]
		if target.em > 0 {
			height := target.em * it.Em
			frame.Y += (frame.Height - height) / 2
			frame.Height = height
		}
		if frame.Height <= it.Bound.Height {
			continue
		}
		path := box.Paths[it.PathIndex]
		path.Segments = slices.Clone(path.Segments)
		scale := frame.Height / it.Bound.Height
		for i := range path.Segments {
			for j := range path.Segments[i].Points {
				path.Segments[i].Points[j].Y *= scale
			}
		}
		path.Bound.Y *= scale
		path.Bound.Height *= scale
		it.PathIndex = len(box.Paths)
		box.Paths = append(box.Paths, path)
		it.At.Y = frame.Y - path.Bound.Y*it.Em
		it.Bound.Y, it.Bound.Height = frame.Y, frame.Height
		box.Overflow = max(box.Overflow, -box.Ascent-frame.Y, frame.Y+frame.Height-box.Descent)
	}
	return box, nil
}

func hitAreas(box *display.Box) map[identity.NodeID]geometry.Rect {
	areas := make(map[identity.NodeID]geometry.Rect, len(box.Hits))
	for _, hit := range box.Hits {
		areas[hit.NodeID] = hit.Area
	}
	return areas
}
