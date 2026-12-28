package linkui

import (
	i18nview "gcode/internal/i18n/view"
	"gcode/internal/linktarget"
	"github.com/egoist/mygo/ui"
)

// MarkdownMenu supplies the same host-aware actions to links rendered by
// MyGo itself, including links mixed with HTML, images or footnotes.
func MarkdownMenu(cfg Config) func(*ui.Menu, string) {
	build := linkMenu(cfg)
	return func(menu *ui.Menu, raw string) {
		if destination, ok := cfg.ExplicitDestination(raw); ok {
			build(menu, destination)
			return
		}
		menu.EditItems()
	}
}

func linkMenu(cfg Config) func(*ui.Menu, Destination) {
	clipboard := ui.Current().Clipboard()
	copyLink, copyPath := i18nview.T("Copy link address"), i18nview.T("Copy path")
	openLabel, external := i18nview.T("Open in GCode"), i18nview.T("Open in external browser")
	folder, app := i18nview.T("Show in folder"), i18nview.T("Open in default app")
	preference := i18nview.T("Open web links in GCode")
	return func(menu *ui.Menu, destination Destination) {
		label := copyLink
		if destination.Kind == linktarget.File {
			label = copyPath
		}
		menu.Item(label).OnClick(func() {
			clipboard.SetText(targetText(destination))
		})
		menu.Item(openLabel).Disabled(cfg.Open == nil).OnClick(func() {
			open(destination, cfg, true)
		})
		switch destination.Kind {
		case linktarget.Web, linktarget.Mail:
			if destination.Kind == linktarget.Web && cfg.OpenOnHost != nil {
				menu.Item(i18nview.T("Open on remote host")).OnClick(func() {
					cfg.OpenOnHost(destination.Raw)
				})
			}
			menu.Item(external).Disabled(cfg.OpenExternal == nil).OnClick(func() {
				cfg.OpenExternal(destination.Raw)
			})
			if destination.Kind == linktarget.Web && cfg.SetInternal != nil {
				menu.Separator()
				menu.Item(preference).Checked(cfg.internal()).OnClick(func() {
					cfg.SetInternal(!cfg.internal())
				})
			}
		case linktarget.File:
			if destination.Local {
				menu.Item(app).Disabled(cfg.OpenExternal == nil).OnClick(func() {
					cfg.OpenExternal(destination.Raw)
				})
				menu.Item(folder).Disabled(cfg.Reveal == nil).OnClick(func() {
					cfg.Reveal(destination.Raw)
				})
			}
		}
		menu.Separator()
		menu.EditItems()
	}
}
