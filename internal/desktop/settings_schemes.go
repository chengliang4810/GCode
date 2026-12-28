package desktop

import (
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"strings"
)

func (a *App) colorSchemesSettings() {
	query := ui.NewSignal("")
	search := designsystem.TextInputSignal(query).Placeholder(tr("Search themes"))
	search.Element.Key("scheme-search").Label(tr("Search themes")).Style(style.Width(style.Fill))
	size := ui.Current().Size()
	catalog := design.Schemes()
	ui.Dynamic(func() {
		q := strings.ToLower(strings.TrimSpace(query.Get()))
		cols := 4
		if size.Get().Width < 1024 || design.TextSize(13) > 16 {
			cols = 3
		}
		if size.Get().Width < 760 {
			cols = 2
		}
		anyMatch := false
		for _, dark := range []bool{true, false} {
			title, glyph, id := "Light themes", "sun", "gcode-light"
			if dark {
				title, glyph, id = "Dark themes", "moon", "gcode-dark"
			}
			t := design.Palette(id, dark)
			def := design.Scheme{ID: id, Name: tr("Default (built-in)"), Dark: dark}
			def.Swatches[0], def.Swatches[1], def.Swatches[2] = t.Background, t.Accent, t.Success
			def.Swatches[3], def.Swatches[4], def.Swatches[5] = t.Danger, t.ANSI[5], t.Text
			var list []design.Scheme
			for _, scheme := range append([]design.Scheme{def}, catalog...) {
				if scheme.Dark == dark && (strings.Contains(strings.ToLower(scheme.Name), q) || strings.Contains(scheme.ID, q)) {
					list = append(list, scheme)
				}
			}
			if len(list) == 0 {
				continue
			}
			anyMatch = true
			ui.Column().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
				ui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					icon(glyph, 16)
					ui.Text(tr(title)).Style(style.FontWeight(600), style.FontSize(design.TextSize(13)))
				})
				for i := 0; i < len(list); i += cols {
					ui.Row().Style(style.Width(style.Fill), style.Gap(10)).Children(func() {
						for j := 0; j < cols; j++ {
							if i+j >= len(list) {
								ui.Box().Style(style.Grow(1), style.Basis(0))
								continue
							}
							scheme := list[i+j]
							p := &a.state.Settings.Appearance
							value, mode := &p.LightThemeID, "light"
							if dark {
								value, mode = &p.DarkThemeID, "dark"
							}
							selected := *value == scheme.ID || (*value == "" && scheme.ID == id)
							tile := controlSchemeTile(scheme, selected, a.palette)
							tile.OnClick(func() {
								*value = scheme.ID
								p.ThemeID = ""
								if a.palette.Dark != dark {
									p.Mode = mode
								}
								a.saveThemeFrom(tile)
							})
						}
					})
				}
			})
		}
		if !anyMatch {
			ui.Text(tr("No matching themes"))
		}
	})
}
