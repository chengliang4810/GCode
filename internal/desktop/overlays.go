package desktop

import (
	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"strings"
	"sync"
)

func (a *App) overlays() {
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep a.renameOpen in a *ui.Signal and pass it
	ui.DialogBase(&a.renameOpen, func(back, panel ui.Element) {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		back.Background(s.RGBA(0, 0, 0, .35))
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		panel.Width(400).Padding(24).Radius(12).Background(a.palette.Raised)
		ui.Column().Style(s.Gap(16)).Children(func() {
			ui.Text(tr("Rename session")).Style(s.FontSize(design.TextSize(design.TextXL)), s.FontWeight(600))
			designsystem.TextInput(&a.renameText).Label(tr("Session name")).AutoFocus()
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				textButton(tr("Cancel")).OnClick(func() { a.renameOpen = false })
				textButton(tr("Rename")).OnClick(func() {
					title := a.renameText
					a.dispatch(contracts.Command{Kind: "session.update", Session: &contracts.SessionUpdate{ID: a.renameID, Title: &title}})
					a.renameOpen = false
				})
			})
		})
	})
	a.newProjectDialog()
	a.commandPalette()

	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.errorText != "" {
		opened := true
		// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep opened in a *ui.Signal and pass it
		ui.DialogBase(&opened, func(back, panel ui.Element) {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			back.Background(s.RGBA(0, 0, 0, .35))
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
			panel.Width(440).Padding(24).Radius(12).Background(a.palette.Raised)
			ui.Column().Style(s.Gap(16)).Children(func() {
				ui.Text(tr("Unable to complete the operation")).Style(s.FontWeight(600))
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(a.errorText).Selectable().Style(s.TextColor(a.palette.Muted))
				textButton(tr("Dismiss")).OnClick(func() { a.errorText = "" })
			})
		})
		if !opened {
			a.errorText = ""
		}
	}
}

var artifactCache sync.Map

var artifactThemeIDs = sync.OnceValue(func() []string {
	variants := design.Themes()
	ids := make([]string, len(variants))
	for i, variant := range variants {
		ids[i] = variant.ID
	}
	return ids
})

func (a *App) artifactView(artifact contracts.Artifact, kind string) {
	c := ui.Current()
	if kind == "math" {
		if a.state.Settings.Appearance.RenderMath {
			a.mathView(artifact.Source)
		} else {
			fence := strings.Repeat("`", 3)
			markdown.View(fence+"math\n"+artifact.Source+"\n"+fence, &a.md)
		}
		return
	}
	for _, id := range artifactThemeIDs() {
		suffix := "-" + id + ".svg"
		if strings.HasSuffix(artifact.AssetRef, suffix) {
			artifact.AssetRef = strings.TrimSuffix(artifact.AssetRef, suffix) + "-" + a.palette.ID + ".svg"
			break
		}
	}
	var svg *ui.SVG
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if cached, ok := artifactCache.Load(artifact.AssetRef); ok {
		svg = cached.(*ui.SVG)
	} else if data, err := assets.Read(strings.TrimPrefix(artifact.AssetRef, "asset://")); err == nil {
		if parsed, err := ui.ParseSVG(data); err == nil {
			svg = parsed
			artifactCache.Store(artifact.AssetRef, parsed)
		}
	}
	// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
	services := c.Services()
	show := func() {
		if svg != nil {
			w, h := float32(artifact.Width), float32(artifact.Height)
			ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill)).Children(func() {
				reserve, _ := a.infoVisibility()
				columnWidth := max(float32(0), min(float32(a.state.Settings.Appearance.TranscriptWidth), a.chatWidth-reserve)-48)
				if kind == "diagram" {
					columnWidth = max(0, columnWidth-24)
				}
				// TODO(mygo 1.0): .Width(max(w, columnWidth)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				row := ui.Row().Style(s.Width(max(w, columnWidth)), s.Justify(s.Center))
				row.Children(func() {
					// TODO(mygo 1.0): .Size(w) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Image(svg).Fit(ui.Contain).Style(s.Width(w), s.Height(h)).Label(artifact.Source).Menu(func(menu *ui.Menu) {
						menu.Item(tr("Copy")).OnClick(func() {
							services.WriteClipboard(artifact.Source)
						})
					}).OnClick(func() {
						if kind == "diagram" {
							a.openImage(artifact.AssetRef)
						}
					})
				})
			})
		} else {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Preview unavailable")).Style(s.TextColor(a.palette.Muted))
		}
	}
	key := "diagram-source:" + artifact.Source
	// TODO(mygo 1.0): .Border(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(a.palette.Card) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Width(s.Fill), s.Radius(10), s.BorderWidth(1), s.BorderColor(a.palette.Border), s.Background(a.palette.Card)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(4, 10), s.Align(s.Center)).Children(func() {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("mermaid")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			ui.Spacer()
			glyph, label := "file-code", "Show source"
			if a.expanded[key] {
				glyph, label = "eye", "Show diagram"
			}
			inlineIconButton(glyph, tr(label)).OnClick(func() { a.expanded[key] = !a.expanded[key] })
			inlineIconButton("copy", tr("Copy diagram source")).OnClick(func() { services.WriteClipboard(artifact.Source) })
		})
		ui.Column().Style(s.Width(s.Fill), s.Padding(12)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.expanded[key] {
				// TODO(mygo 1.0): .FontSize(float32(a.state.Settings.Appearance.CodeFontSize)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(artifact.Source).Style(s.Font("Geist Mono"), s.FontSize(float32(a.state.Settings.Appearance.CodeFontSize))).Selectable()
			} else {
				show()
			}
		})
	})
}
