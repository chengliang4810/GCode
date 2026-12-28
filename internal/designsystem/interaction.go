package designsystem

import (
	"time"

	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// DragLift changes only the copy under the pointer.
func DragLift() s.Attr {
	scale := float32(1.025)
	if mountedPreferences().ReduceMotion {
		scale = 1
	}
	return s.Of(s.Scale(scale), s.Opacity(1), s.Background(s.Palette.Surface),
		s.Radius(design.Controls().ButtonRadius),
		s.Shadow(s.BoxShadow{Y: design.OverlayShadowY, Blur: design.OverlayShadowBlur,
			Spread: design.OverlayShadowSpread, Color: s.RGBA(0, 0, 0, .2)}))
}

// Menu sets the in-window menu geometry before its submenus inherit it.
func Menu(m *ui.Menu) {
	tokens := design.Controls()
	m.Style(menuMotion(), s.Radius(tokens.PopupRadius), s.Padding(tokens.PopupPadding)).
		ItemStyle(s.Radius(tokens.OptionRadius))
}

// RowMotion closes the space left by removed rows, including in virtual lists.
func RowMotion() ui.Animation {
	return ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseInOut}
}

// RowExit lets keyed rows leave the focus order at once and release their space
// as the clip closes. Rebuilding an entire page does not animate its children.
func RowExit() s.Attr {
	if mountedPreferences().ReduceMotion {
		return s.Of()
	}
	return s.Of(ui.Animate(&ui.Transition{
		Animation: RowMotion(),
		Position:  true, Opacity: true,
	}), s.Exit(s.Opacity(0), s.Collapse(true)))
}

type tabMark struct{ index *ui.Signal[int] }

// TabMark is a single moving background or underline for a native tab list.
func TabMark(index *ui.Signal[int], i int, paint func(*ui.Painter, ui.Rect)) {
	ui.Show(func() bool { return index.Get() == i }, func() {
		mark := ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Bottom(0), s.Right(0))
		if !mountedPreferences().ReduceMotion {
			mark.Style(ui.Animate(&ui.Transition{
				Match: tabMark{index}, ScaleContent: true,
				Animation: ui.Animation{Duration: 180 * time.Millisecond, Ease: easeOut},
			}))
		}
		mark.Draw(paint)
	})
}
