package desktop

import (
	"runtime"
	"strings"

	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// NativeVibrancy is the window material the shell paints its glass over.
// The reference's shell frost sits over a blurred desktop on macOS and
// Windows (crates/ui/src/theme.rs::window_background_appearance), so
// Windows takes Acrylic: Mica, MyGo's default there, tints with the
// wallpaper but never blurs what is behind the window.
func NativeVibrancy(surface string) mygo.Vibrancy {
	if strings.EqualFold(surface, "opaque") {
		return mygo.VibrancyNone
	}
	if runtime.GOOS == "windows" {
		return mygo.VibrancyAcrylic
	}
	return mygo.VibrancySidebar
}

// NativeVibrancy is this window's material, from the surface preference.
func (a *App) NativeVibrancy() mygo.Vibrancy {
	return NativeVibrancy(a.state.Settings.Appearance.Surface)
}

// frosted reports whether floating surfaces paint their backdrop blur: the
// window shows a material and the theme asks for frost.
func (a *App) frosted() bool {
	c := ui.Current()
	return design.Frost(a.palette, a.state.Settings.Appearance.Surface, ui.Untrack(c.Vibrancy().Get))
}

// frostedSurface paints a floating surface the way the reference's frost
// does: a backdrop blur under the surface's translucent tint, then its
// hairline (crates/ui/src/frost.rs, crates/ui/src/popover.rs). The blur is
// what the surface is for — the transcript under the composer, the page under
// a dialog — so the tint stays light enough to show it.
//
// Without a window material there is nothing to blur: the surface keeps the
// opaque fill and border the reference falls back to.
func (a *App) frostedSurface(el ui.Element, radius func() float32, tint, border func(bool) style.Color) ui.Element {
	vibrant := ui.Current().Vibrancy()
	surface := a.state.Settings.Appearance.Surface
	frost := func() bool { return design.Frost(a.palette, surface, vibrant.Get()) }
	// The hairline keeps the border's layout inset but paints with the
	// tint, above it, the way the reference's card draws its own edge.
	el = el.Style(style.BorderWidth(1), style.Dynamic(func() style.Attr {
		if frost() {
			return style.Of(style.Background(style.Transparent), style.BorderColor(style.Transparent))
		}
		return style.Of(style.Background(tint(vibrant.Get())), style.BorderColor(border(vibrant.Get())))
	})).MaterialFunc(func() ui.Material {
		if frost() {
			return glass.Blur{Radius: design.MenuBlur}
		}
		return nil
	})
	return el.Draw(func(p *ui.Painter, bounds ui.Rect) {
		if frost() {
			p.Fill(bounds, tint(true), radius())
			p.Border(bounds, border(true), 1, radius())
		}
	})
}

// frostedComposer is the composer pill's frosted fill and hairline
// (Theme::composer_surface_bg and composer_surface_border).
func (a *App) frostedComposer(el ui.Element, radius func() float32) ui.Element {
	surface := a.state.Settings.Appearance.Surface
	el.Style(designsystem.ComposerElevation(a.palette))
	return a.frostedSurface(el, radius,
		func(vibrant bool) style.Color { return design.ComposerSurface(a.palette, surface, vibrant) },
		func(vibrant bool) style.Color { return design.ComposerBorder(a.palette, surface, vibrant) })
}

// Reference attached headers use the input glass tint with rounded top corners,
// rather than adding a second independently blurred pill behind the composer.
func (a *App) attachedComposerSurface(el ui.Element) ui.Element {
	c := ui.Current()
	s := design.AttachedPanels()
	vibrant := c.Vibrancy()
	surface := a.state.Settings.Appearance.Surface
	return el.Style(style.Radius(s.Radius, s.Radius, 0, 0), style.BorderWidth(1),
		style.Background(func() style.Color { return design.ComposerSurface(a.palette, surface, vibrant.Get()) }),
		style.BorderColor(func() style.Color { return design.ComposerBorder(a.palette, surface, vibrant.Get()) }))
}

// floatingSurface is a popover's or dialog's frosted card: the shared popover
// tint over the backdrop blur, with the theme border.
func (a *App) floatingSurface(el ui.Element, radius float32) ui.Element {
	surface := a.state.Settings.Appearance.Surface
	return a.frostedSurface(el, func() float32 { return radius },
		func(vibrant bool) style.Color { return design.FloatingSurface(a.palette, surface, vibrant) },
		func(bool) style.Color { return a.palette.Border })
}
