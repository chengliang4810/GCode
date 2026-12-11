package desktop

import (
	"gcode/internal/assets"
	"gcode/internal/design"
	"gcode/internal/providerlogo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func icon(name string, size float32) {
	aliases := map[string]string{"sidebar-minimalistic": "split-columns", "menu-dots": "more-horizontal", "filter": "sort", "branch": "git-branch", "code": "file-code"}
	if mapped, ok := aliases[name]; ok {
		name = mapped
	}
	svg := assets.Icon(name)
	if svg == nil {
		svg = assets.Glyph(name)
	}
	if svg != nil {
		glyph := ui.Icon(svg).Style(style.Width(size), style.Height(size))
		if name == "claude-mark" {
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			glyph.Style(style.TextColor(style.Hex("#D97757")))
		}
		if name == "muse-mark" {
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			glyph.Style(style.TextColor(style.Hex("#0081FB")))
		}
	}
}

// Shared by provider settings and the selected model in every composer.
func modelProviderIcon(size float32) {
	color := style.Palette.Text
	ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		x, y, s := r.X, r.Y, r.W
		path := (&ui.Path{}).MoveTo(x+s*.5, y+s*.04).LineTo(x+s*.9, y+s*.26).LineTo(x+s*.9, y+s*.73).
			LineTo(x+s*.5, y+s*.97).LineTo(x+s*.1, y+s*.73).LineTo(x+s*.1, y+s*.26).Close()
		p.StrokePath(path, 1.2, color)
		lines := (&ui.Path{}).MoveTo(x+s*.1, y+s*.26).LineTo(x+s*.5, y+s*.49).LineTo(x+s*.9, y+s*.26).
			MoveTo(x+s*.5, y+s*.49).LineTo(x+s*.5, y+s*.97).MoveTo(x+s*.3, y+s*.15).LineTo(x+s*.7, y+s*.38)
		p.StrokePath(lines, 1.1, color)
	})
}

func providerLogo(logo string, size float32) {
	if providerlogo.IsBuiltin(logo) {
		icon(logo, size)
		return
	}
	if logo != "" {
		image := loadMedia(logo)
		if image.svg != nil || image.bitmap != nil {
			drawMedia(image, size, size).Style(style.NoShrink(true))
			return
		}
	}
	modelProviderIcon(size)
}

func menuChoice(label string, selected bool, action func()) {
	// A menu row is a popup's inner row, so it keeps the popup's concentric
	// option radius rather than a page-local corner.
	// TODO(mygo 1.0): .Radius(design.Controls().OptionRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	b := ui.ButtonBase().Style(style.Width(style.Fill), style.Padding(7, 10), style.Radius(design.Controls().OptionRadius), style.Justify(style.Start)).Label(label)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if selected {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Style(style.Background(style.Palette.SurfacePressed))
	} else {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
	}
	b.Children(func() { ui.Text(label).Style(style.SingleLine(true)) })
	b.OnClick(action)
}

func sectionTitle(label string) {
	ui.Text(tr(label)).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(style.Palette.TextMuted), style.Margin(8, 0, 4, 0))
}

func (a *App) settingsCard(body func()) {
	// TODO(mygo 1.0): .Background(a.palette.Card) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(style.Width(style.Fill), style.Radius(12), style.Background(a.palette.Card)).Children(body)
}

func line() {
	// TODO(mygo 1.0): .Background(style.Palette.Border.Alpha(.6)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(style.Height(1), style.AlignSelf(style.Stretch), style.Margin(0, 16), style.Background(style.Palette.Border.Alpha(.6)))
}
