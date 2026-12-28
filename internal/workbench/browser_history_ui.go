package workbench

import (
	"fmt"
	"math"
	"strings"

	"gcode/internal/assets"
	"gcode/internal/design"
	"gcode/internal/designsystem"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (s *State) historyFor(b *browser) *BrowserHistory {
	if b.file != "" || b.automated || b.remote {
		return nil
	}
	return s.BrowserHistory
}

func (s *State) browserAddressHistory(b *browser, in *ui.TextInputElement, focused *ui.Signal[bool]) func() {
	open := ui.NewSignal(false)
	confirm := ui.NewSignal(false)
	selected := ui.NewSignal(-1)
	rows := ui.NewSignalFunc([]browserVisit(nil), nil)
	refresh := func(index int) {
		h := s.historyFor(b)
		if h == nil {
			open.Set(false)
			return
		}
		items, showClear := h.suggestions(b.address.Peek(), b.data.URL)
		rows.Set(items)
		selected.Set(min(index, len(items)-1))
		open.Set(len(items) != 0 || showClear)
	}
	submit := func() {
		open.Set(false)
		s.navigateBrowser(b)
	}
	pick := func(v browserVisit) {
		b.address.Set(v.URL)
		submit()
	}
	forget := func(v browserVisit) {
		if h := s.historyFor(b); h != nil {
			h.forget(v.URL)
			refresh(selected.Peek())
		}
	}
	in.OnFocus(func(on bool) {
		focused.Set(on)
		if on && !confirm.Peek() {
			in.SetTextSelection(0, math.MaxInt)
			refresh(-1)
		}
	})
	in.OnFocusLeave(func() { open.Set(false) })
	in.OnChange(func() {
		b.addressError.Set("")
		refresh(-1)
	}).OnSubmit(submit)
	in.OnTextKey(func(k ui.TextKey) bool {
		if k.Mods == ui.Cmd && k.Key == ui.KeyL {
			in.SetTextSelection(0, math.MaxInt)
			refresh(-1)
			return true
		}
		if !open.Peek() {
			if k.Mods != 0 || k.Key != ui.KeyDown && k.Key != ui.KeyUp {
				return false
			}
			refresh(-1)
		}
		items, i := rows.Peek(), selected.Peek()
		if !open.Peek() || len(items) == 0 {
			return false
		}
		switch {
		case k.Mods == 0 && k.Key == ui.KeyDown:
			selected.Set((i+2)%(len(items)+1) - 1)
		case k.Mods == 0 && k.Key == ui.KeyUp:
			selected.Set((i+len(items)+1)%(len(items)+1) - 1)
		case i >= 0 && k.Mods == 0 && k.Key == ui.KeyEnter:
			pick(items[i])
		case i >= 0 && k.Mods == ui.Shift && (k.Key == ui.KeyBackspace || k.Key == ui.KeyDelete):
			forget(items[i])
		default:
			return false
		}
		return true
	})

	size, viewport := in.Size(), ui.Current().Size()
	ui.PopoverBase(in.Element, open, func(panel ui.Element) {
		designsystem.SelectPopup(panel, in.Element).Key("browser-history:" + b.data.ID).KeepFocus().
			Label(tr("Browsing history")).Style(style.Width(func() float32 {
			return min(max(280, size.Get().Width), max(0, viewport.Get().Width-16))
		})).Children(func() {
			list := ui.List(rows.Get, func(v browserVisit) string { return v.URL }, func(v browserVisit, row ui.ListRow) {
				ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
					ui.DynamicOn(func() bool { return selected.Get() == row.Index() }, func(active bool) {
						browserHistoryChoice(v, active, pick)
					})
					label := fmt.Sprintf(tr("Remove from history: %s"), v.URL)
					designsystem.InlineIconButton(label).Key("browser-history-remove:" + v.URL).
						OnClick(func() { forget(v) }).Children(func() {
						ui.Icon(assets.Icon("close")).Style(style.Width(design.Controls().IconSize), style.Height(design.Controls().IconSize))
					})
				})
			}).KeepFocus()
			list.Style(style.Width(style.Fill), style.MaxHeight(func() float32 {
				return max(0, min(320, viewport.Get().Height-120))
			}))
			ui.Watch(selected.Get, func(i, _ int) {
				if i >= 0 {
					list.ScrollTo(i, style.Start)
				}
			})
			designsystem.TextButton(tr("Clear browsing history"), designsystem.ButtonPlain).
				Key("browser-history-clear:" + b.data.ID).OnClick(func() {
				open.Set(false)
				confirm.Set(true)
			})
		})
	}, ui.Placement{Side: ui.SideBottom, Align: style.Start, Offset: 6, EdgeMargin: 8})

	designsystem.Dialog(confirm, s.palette(), func(panel ui.Element) {
		panel.Style(style.Padding(20), style.Gap(12), style.MinWidth(280), style.MaxWidth(560))
		title := tr("Clear browsing history on this device?")
		panel.Label(title).Style(style.MaxWidth(func() float32 { return max(0, viewport.Get().Width-32) }))
		ui.Text(title).Style(style.Width(style.Fill))
		ui.Row().Style(style.Justify(style.End), style.Wrap(true)).Children(func() {
			designsystem.TextButton(tr("Cancel"), designsystem.ButtonPlain).AutoFocus().OnClick(func() { confirm.Set(false) })
			designsystem.TextButton(tr("Clear browsing history"), designsystem.ButtonDanger).Key("browser-history-confirm:" + b.data.ID).OnClick(func() {
				if h := s.historyFor(b); h != nil {
					h.clear()
				}
				confirm.Set(false)
			})
		})
	})
	return submit
}

func browserHistoryChoice(v browserVisit, active bool, pick func(browserVisit)) {
	title := strings.TrimSpace(v.Title)
	designsystem.PromptChoice(active).Key("browser-history-visit:"+v.URL).
		Style(style.Grow(1), style.MinWidth(0)).Label(v.URL).Description(title).AccessSelected(active).
		OnClick(func() { pick(v) }).Children(func() {
		if title != "" {
			ui.Text(title).Style(style.SingleLine(true), style.MinWidth(0), style.Shrink(1))
		}
		ui.Text(v.URL).Style(style.SingleLine(true), style.MinWidth(0), style.Shrink(1)).TruncateMiddle()
	})
}
