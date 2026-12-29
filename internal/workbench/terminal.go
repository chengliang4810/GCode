package workbench

import (
	"fmt"
	"io"
	"strings"
	"sync"

	"gcode/internal/contracts"
	"gcode/internal/design"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type terminalView struct {
	meta       contracts.Terminal
	native     *terminal.Terminal
	err        string
	ready      ui.Signal[bool]
	appearance string
	resource   closeSlot
	focusBody  bool
	selected   ui.Signal[bool]
}

// closeSlot owns a resource even before its asynchronous UI delivery runs.
// Closing a tab/window therefore closes a late loader result exactly once.
type closeSlot struct {
	mu     sync.Mutex
	closed bool
	value  io.Closer
}

func (s *closeSlot) install(value io.Closer) bool {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = value.Close()
		return false
	}
	s.value = value
	s.mu.Unlock()
	return true
}

func (s *closeSlot) close() {
	s.mu.Lock()
	s.closed = true
	value := s.value
	s.value = nil
	s.mu.Unlock()
	if value != nil {
		_ = value.Close()
	}
}

func (s *State) openTerminal(meta contracts.Terminal) {
	if s.closed.Load() {
		return
	}
	// One terminal has at most one view (section 9): the host may focus the
	// leaf or workspace that already shows it and refuse a second one.
	if s.terminals[meta.ID] == nil && s.OnTerminalOpen != nil && !s.OnTerminalOpen(meta.ID) {
		return
	}
	if s.terminals[meta.ID] != nil {
		s.choose("terminal", meta.ID, meta.Title)
		return
	}
	v := &terminalView{meta: meta, focusBody: true}
	s.terminals[meta.ID] = v
	s.choose("terminal", meta.ID, meta.Title)
	if s.win == nil {
		v.fail("A native window is required to display the terminal.")
		return
	}
	service, ok := s.backend.(contracts.TerminalService)
	if !ok {
		v.fail("terminal streaming is unavailable")
		return
	}
	win := s.win
	font := design.TerminalFont(s.snapshot.Settings.Appearance.TerminalFont)
	fontSize := float32(s.snapshot.Settings.Appearance.TerminalFontSize)
	if fontSize <= 0 {
		fontSize = 13
	}
	go func() {
		if s.closed.Load() {
			return
		}
		conn, err := service.OpenTerminal(s.ctx, meta.ID)
		if err != nil {
			win.Update(func() {
				if !s.closed.Load() && s.terminals[meta.ID] == v {
					v.fail(err.Error())
				}
			})
			return
		}
		if s.closed.Load() {
			_ = conn.Close()
			return
		}
		options := terminal.Options{Conn: conn, Font: terminal.Font{Family: font, Size: fontSize}, NoBlink: true, NoClipboardWrite: true, Scrollback: 4 * 1024 * 1024}
		options.CopyVisibleOnly = true
		options.OnSelectionChange = func(state terminal.SelectionState) {
			v.selected.Set(state.Selected && !state.Selecting && v.native != nil && strings.TrimSpace(v.native.Selection().Text) != "")
		}
		options.OnClear = func(terminal.Clear) bool {
			win.Update(func() {
				if !s.closed.Load() && s.terminals[meta.ID] == v {
					s.command(contracts.UpdateTerminal{Action: contracts.TerminalClear, ID: meta.ID})
				}
			})
			return true
		}
		native, err := terminal.New(options)
		if native != nil && !v.resource.install(native) {
			return
		}
		if err != nil {
			_ = conn.Close()
		}
		win.Update(func() {
			if s.closed.Load() || s.terminals[meta.ID] != v {
				v.resource.close()
				return
			}
			if err != nil {
				v.fail(err.Error())
				return
			}
			v.native = native
			s.configureTerminal(v)
			v.ready.Set(true)
		})
	}()
}

func (v *terminalView) fail(message string) {
	v.err = message
	v.ready.Set(true)
}

func (s *State) configureTerminal(v *terminalView) {
	if v.native == nil {
		return
	}
	a := s.snapshot.Settings.Appearance
	p := s.palette()
	key := fmt.Sprintf("%s:%s:%s:%s:%g", p.ID, a.Mode, a.Accent, a.TerminalFont, a.TerminalFontSize)
	if v.appearance == key {
		return
	}
	v.appearance = key
	theme := &terminal.Theme{Foreground: p.TerminalForeground, Background: p.TerminalBackground, Selection: p.TerminalSelection, Cursor: p.Caret, Palette: p.ANSI}
	v.native.SetTheme(theme, theme)
	font := design.TerminalFont(a.TerminalFont)
	size := float32(a.TerminalFontSize)
	if size <= 0 {
		size = 13
	}
	v.native.SetFont(terminal.Font{Family: font, Size: size})
}

func (v *terminalView) close() {
	v.resource.close()
	v.native = nil
}

func (s *State) terminalView(id string) {
	v := s.terminals[id]
	if v == nil {
		return
	}
	p := s.palette()
	if v.meta.StorageError != "" {
		ui.Text(v.meta.StorageError).Key("terminal.storage.error").Style(style.TextColor(p.Readable(p.Danger))).Selectable()
	}
	ui.DynamicOn(v.ready.Get, func(ready bool) {
		if !ready {
			ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Children(func() { ui.Spinner() })
			return
		}
		if v.err != "" {
			ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(12), style.Padding(20)).Children(func() {
				ui.Text(tr("Unable to open terminal")).Style(style.FontSize(design.TextSize(design.TextLarge)))
				ui.Text(v.err).Style(style.TextColor(p.Muted), style.MaxWidth(460))
			})
			return
		}
		if v.native != nil {
			ui.Show(v.selected.Get, func() {
				ui.Box().Style(style.Position(style.Absolute), style.Top(4), style.Right(12), style.ZIndex(1)).Children(func() {
					s.quoteHandle("terminal-quote:"+id, "Drag selected output to chat", func() any {
						selection := v.native.Selection()
						if strings.TrimSpace(selection.Text) == "" || selection.Selecting {
							return nil
						}
						return QuoteDrag{Text: quoteBlock(tr("Terminal")+" — "+v.meta.Title, selection.Text)}
					})
				})
			})
			body := terminal.View(v.native).Key("terminal-body:"+id).Style(style.Grow(1), style.Width(style.Fill))
			if v.focusBody {
				body.AutoFocus()
				v.focusBody = false
			}
		}
	})
}
