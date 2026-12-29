// Package mathrender typesets TeX into self-contained vector outlines.
package mathrender

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/caelyreth/untie"
	"github.com/caelyreth/untie/display"
	"github.com/caelyreth/untie/geometry"
)

type Mode = untie.Mode

const (
	Inline  = untie.Inline
	Display = untie.Display
	Em      = 20
)

var limits = untie.Limits{
	MaxSourceBytes: 8192, MaxNesting: 64, MaxTokens: 16384, MaxNodes: 32768,
	MaxMacroExpansions: 2048, MaxExpandedTokens: 32768, MaxTableCells: 4096,
	MaxOutputItems: 16384, MaxPathSegments: 250000,
}

// A message cannot define commands or affect parsing of a later expression.
var definition = regexp.MustCompile(`\\(?:[egx]?def|(?:re)?newcommand|providecommand|let|futurelet|global|DeclareMathOperator|newenvironment)\b`)

type Formula struct {
	Width, Height float32
	Origin        geometry.Point
	Items         []display.Item
	Paths         []display.PathTemplate
}

// CacheBytes estimates the retained vector data. Repeated characters
// reference the same unscaled outline.
func (f *Formula) CacheBytes() int {
	size := 128*cap(f.Items) + 48*cap(f.Paths)
	for _, path := range f.Paths {
		size += 32 * cap(path.Segments)
	}
	return size
}

// Render consumes math content without its Markdown delimiters. Keep errors
// distinguishable from valid output so the caller can retain the original TeX.
func Render(ctx context.Context, source, family string, mode Mode) (formula *Formula, err error) {
	defer func() {
		if failure := recover(); failure != nil {
			formula = nil
			err = fmt.Errorf("math rendering failed: %v", failure)
		}
	}()
	box, err := layout(ctx, source, family, mode)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := box.Validate(); err != nil {
		return nil, err
	}
	bounds := box.Bounds()
	return &Formula{
		Width: bounds.Width + 2, Height: bounds.Height + 2,
		Origin: geometry.Point{X: 1 - bounds.X, Y: 1 - bounds.Y},
		Items:  box.Items, Paths: box.Paths,
	}, nil
}

func layout(ctx context.Context, source, family string, mode Mode) (*untie.Box, error) {
	if len(source) > limits.MaxSourceBytes || !utf8.ValidString(source) || strings.IndexByte(source, 0) >= 0 || strings.TrimSpace(source) == "" {
		return nil, errors.New("invalid math expression or input size")
	}
	source, err := prepareTeX(source)
	if err != nil {
		return nil, err
	}
	if mode == Inline && (strings.Contains(source, `\tag`) || strings.Contains(source, `\nonumber`) || strings.Contains(source, `\notag`)) {
		mode = Display
	}
	parsed := parserSource(source)
	expr, err := untie.ParseContext(ctx, parsed, untie.TeX, mode, untie.ParseOptions{
		Limits: limits, Macros: builtins, References: equationReferences(parsed),
	})
	if err != nil {
		return nil, err
	}
	root, err := expr.RootSnapshot()
	if err != nil {
		return nil, err
	}
	if err := checkDiagnostics(expr, root); err != nil {
		return nil, err
	}
	if strings.Contains(source, `\mathchoice`) {
		if err := resolveChoices(root, source, mode); err != nil {
			return nil, err
		}
	}
	decorations, symbols, err := prepareLayout(root, source)
	if err != nil {
		return nil, err
	}
	engine, err := engineFor(family, symbols)
	if err != nil {
		return nil, err
	}
	box, err := typeset(ctx, engine, root, mode)
	if err != nil {
		return nil, err
	}
	if adjusted, err := decorations.measureBaselines(box); err != nil {
		return nil, err
	} else if adjusted {
		box, err = typeset(ctx, engine, root, mode)
		if err != nil {
			return nil, err
		}
	}
	if len(box.Items) == 0 {
		return nil, errors.New("empty math output")
	}
	for _, item := range box.Items {
		if item.Paint.Role == display.RoleError || item.Paint.Role == display.RolePlaceholder {
			return nil, errors.New("math output contains a placeholder")
		}
	}
	if err := decorations.apply(box); err != nil {
		return nil, err
	}
	return box, nil
}
