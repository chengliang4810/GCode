package designsystem

import (
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// WorkspaceCard clips the content without changing its measured size. The
// outline is painted last so a terminal or editor cannot cover it.
func WorkspaceCard(key string, tokens design.Tokens, surface string) ui.Element {
	vibrancy := ui.Current().Vibrancy()
	return ui.Box().Key(key).Style(
		s.MinWidth(0), s.MinHeight(0), s.Overflow(s.Clip), s.Radius(design.WorkspaceShellRadius),
		s.Background(func() s.Color {
			color := tokens.Card
			if tokens.Dark {
				color = tokens.Background
			}
			if design.Frost(tokens, surface, vibrancy.Get()) {
				return color.Alpha(.68)
			}
			return color
		}),
	).DrawOver(func(p *ui.Painter, r ui.Rect) {
		p.Border(r, tokens.Border, design.WorkspaceShellBorder, design.WorkspaceShellRadius)
	})
}
