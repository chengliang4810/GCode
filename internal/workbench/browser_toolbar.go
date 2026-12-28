package workbench

import (
	web "gcode/internal/browser"

	"github.com/egoist/mygo/ui"
)

func (s *State) navigateFromToolbar(b *browser, n web.Navigation) {
	if n == web.Back && !b.data.CanGoBack || n == web.Forward && !b.data.CanGoForward ||
		n == web.Reload && b.data.URL == "" && b.file == "" {
		return
	}
	b.setPaused(true)
	b.requestBodyFocus()
	if n == web.Reload && (b.view == nil || b.file != "") {
		s.navigateBrowser(b)
		return
	}
	if err := s.navigatePage(b, n); err != nil {
		b.data.Error = err.Error()
		b.changed()
	}
}

func (s *State) browserShortcuts(pane ui.Element, b *browser) {
	reload := func() { s.navigateFromToolbar(b, web.Reload) }
	back := func() { s.navigateFromToolbar(b, web.Back) }
	forward := func() { s.navigateFromToolbar(b, web.Forward) }
	pane.OnShortcut(ui.Cmd, ui.KeyR, reload).OnShortcut(0, ui.KeyF5, reload).
		OnShortcut(ui.Alt, ui.KeyLeft, back).OnShortcut(ui.Alt, ui.KeyRight, forward).
		OnShortcut(0, ui.KeyBack, back).OnShortcut(0, ui.KeyForward, forward).
		OnShortcut(ui.Cmd, ui.KeyEqual, func() { b.adjustZoom(10) }).
		OnShortcut(ui.Cmd|ui.Shift, ui.KeyEqual, func() { b.adjustZoom(10) }).
		OnShortcut(ui.Cmd, ui.KeyMinus, func() { b.adjustZoom(-10) }).
		OnShortcut(ui.Cmd, ui.Key0, func() { b.adjustZoom(0) })
	pane.OnKey(func(k ui.KeyEvent) bool {
		if k.Key != ui.KeyEscape || k.Mods != 0 {
			return false
		}
		switch {
		case b.annotation != nil:
			b.stopAnnotation()
			b.changed()
		case b.actions != nil && b.actions.finding.Peek():
			s.closeBrowserFind(b)
		case b.data.Loading && b.view != nil:
			s.navigateFromToolbar(b, web.Stop)
		default:
			return false
		}
		return true
	})
	if b.personalEnvironment() {
		pane.OnShortcut(ui.Cmd, ui.KeyT, func() { s.openBrowserIn("", b.environment) }).
			OnShortcut(ui.Cmd, ui.KeyW, func() { s.closeTab(s.tabIndex("browser", b.data.ID)) }).
			OnShortcut(ui.Cmd, ui.KeyF, b.openFind).
			OnShortcut(ui.Cmd|ui.Shift, ui.KeyR, b.reloadWithoutCache).
			OnShortcut(ui.Ctrl, ui.KeyF5, b.reloadWithoutCache)
	}
}

func (s *State) browserNavigation(b *browser) {
	act := func(n web.Navigation) { s.navigateFromToolbar(b, n) }
	browserActionButton(b, "back", "arrow-left", "Back").
		Disabled(func() bool { b.revision.Get(); return !b.data.CanGoBack }).
		OnClick(func() { act(web.Back) })
	browserActionButton(b, "forward", "arrow-right", "Forward").
		Disabled(func() bool { b.revision.Get(); return !b.data.CanGoForward }).
		OnClick(func() { act(web.Forward) })
	ui.DynamicOn(func() bool { b.revision.Get(); return b.data.Loading && b.view != nil }, func(loading bool) {
		if loading {
			browserActionButton(b, "stop", "stop", "Stop loading").OnClick(func() { act(web.Stop) })
			return
		}
		browserActionButton(b, "reload", "refresh", "Reload page").
			Disabled(func() bool { b.revision.Get(); return b.data.URL == "" && b.file == "" }).
			OnClick(func() { act(web.Reload) })
	})
}

func (s *State) browserControlButton(b *browser) {
	switch {
	case b.automated:
		ui.DynamicOn(func() bool { b.revision.Get(); return b.paused }, func(paused bool) {
			if paused {
				browserActionButton(b, "release", "cursor", "Return control to Agent").OnClick(func() { b.setPaused(false) })
			} else {
				browserActionButton(b, "takeover", "bot", "Take control from Agent").OnClick(func() { b.setPaused(true) })
			}
		})
	case b.remote:
		browserActionButton(b, "remote", "smartphone", "Remote device tab").Disabled(true)
	case b.personalEnvironment():
		ui.Show(func() bool { b.revision.Get(); return b.shared }, func() {
			browserActionButton(b, "unshare", "smartphone", "Stop sharing tab").OnClick(b.stopSharing)
		})
	}
}
