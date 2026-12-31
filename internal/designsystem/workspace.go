package designsystem

import (
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// WorkspaceCard clips the content without changing its measured size. The
// outline is painted last so a terminal or editor cannot cover it.
func WorkspaceCard(key string, tokens design.Tokens, surface string, active func() bool) ui.Element {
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
		line := tokens.Border
		if active != nil && active() {
			line = tokens.BorderStrong
		}
		p.Border(r, line, design.WorkspaceShellBorder, design.WorkspaceShellRadius)
	})
}

// WidthGrip uses the same geometry and hover feedback as a vertical workspace divider.
func WidthGrip(key, label string, tokens design.Tokens) ui.Element {
	return ui.Box().Key(key).Label(label).Role(ui.RoleSplitter).Focusable().Style(
		s.Width(design.WorkspaceHandleHit), s.Height(design.WorkspaceHandleLength), s.Cursor(s.CursorResizeEW),
		s.Align(s.Center), s.Justify(s.Center),
		s.Opacity(0), s.Hover(s.Opacity(1)), s.Focused(s.Opacity(1)), s.Pressed(s.Opacity(1)),
	).Children(func() {
		ui.Box().PassThrough(true).Style(s.Width(design.WorkspaceHandleWidth), s.Height(s.Fill), s.Radius(design.WorkspaceHandleWidth/2), s.Background(tokens.Accent))
	})
}
