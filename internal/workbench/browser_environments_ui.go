package workbench

import (
	"strings"

	"gcode/internal/assets"
	"gcode/internal/design"
	"gcode/internal/designsystem"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (s *State) browserEnvironmentButton(b *browser) {
	if !b.personalEnvironment() || s.BrowserEnvironments == nil {
		return
	}
	e := s.browserEnvironmentStore()
	labels := browserEnvironmentLabels()
	dialog := ui.NewSignal(environmentDialog{})
	current := func() browserEnvironment {
		for _, item := range e.items.Get() {
			if item.ID == b.environment {
				return item
			}
		}
		if b.environment != "" {
			return browserEnvironment{ID: b.environment, Name: labels.failed}
		}
		return browserEnvironment{Name: tr("Default")}
	}
	ui.DynamicOn(current, func(item browserEnvironment) {
		designsystem.InlineIconButton(labels.title + " — " + item.Name).Key("browser-environments:" + b.data.ID).
			OnClick(func() { dialog.Set(environmentDialog{action: environmentList}) }).Children(func() {
			environmentGlyph("key-minimalistic", item.Color)
		})
	})
	viewport := ui.Current().Size()
	closeDialog := func() { dialog.Set(environmentDialog{}) }
	open := func(id string) {
		closeDialog()
		if id != b.environment && s.browsers[b.data.ID] == b && s.hasBrowserEnvironment(id) {
			s.openBrowserIn(b.data.URL, id)
		}
	}
	p := s.palette()
	designsystem.DialogFor(dialog, p, func(d environmentDialog, panel ui.Element) {
		title := labels.title
		switch d.action {
		case environmentEdit:
			title = labels.create
			if d.item.ID != "" {
				title = labels.edit
			}
		case environmentDelete:
			title = labels.remove + " — " + d.item.Name
		case environmentClear:
			title = labels.clear + " — " + d.item.Name
		}
		panel.Key("browser-environment-dialog").Label(title).Style(style.Gap(10),
			style.Width(func() float32 { return max(1, min(420, viewport.Get().Width-32)) }),
			style.MaxHeight(func() float32 { return max(1, viewport.Get().Height-32) }))
		ui.Text(title).Style(style.Width(style.Fill))
		if d.action == environmentList {
			e.renderEnvironmentList(labels, dialog, current, open)
			return
		}
		if d.action == environmentDelete || d.action == environmentClear {
			message := labels.clearWarning
			if d.action == environmentDelete {
				message = labels.deleteWarning
			}
			designsystem.ScrollViewport(ui.NewScrollState()).Key("browser-environment-warning").Style(style.Width(style.Fill),
				style.MaxHeight(func() float32 { return max(1, viewport.Get().Height-200) })).Children(func() { ui.Text(message) })
		}
		name, color := ui.NewSignal(d.item.Name), ui.NewSignal(d.item.Color)
		failure := ui.NewSignal("")
		draft := func() browserEnvironment {
			return browserEnvironment{ID: d.item.ID, Name: strings.TrimSpace(name.Get()), Color: color.Get()}
		}
		invalid := func() bool { return d.action == environmentEdit && !validEnvironment(draft(), e.items.Get()) }
		disabled := func() bool { return e.busy.Get() || invalid() }
		submit := func() {
			if disabled() || dialog.Peek() != d {
				return
			}
			failure.Set("")
			s.applyEnvironment(d, draft(), func(saved browserEnvironment, err error) {
				if err != nil {
					if dialog.Peek() != d || s.browsers[b.data.ID] != b {
						s.Error = labels.failed + " — " + err.Error()
						return
					}
					failure.Set(err.Error())
					return
				}
				if dialog.Peek() != d {
					return
				}
				if d.action == environmentEdit && d.item.ID == "" {
					open(saved.ID)
					return
				}
				closeDialog()
			})
		}
		action := labels.clearAction
		if d.action == environmentDelete {
			action = tr("Delete")
		}
		if d.action == environmentEdit {
			action = tr("Save")
			if d.item.ID == "" {
				action = tr("Create")
			}
			input := designsystem.TextInputSignal(name).Placeholder(tr("Name")).OnSubmit(submit)
			input.Element.Key("environment-name").Label(tr("Name")).AutoFocus().Style(style.Width(style.Fill)).
				Disabled(e.busy.Get).Invalid(invalid).Description(labels.invalidName)
			ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6)).Children(func() {
				for i, hex := range browserEnvironmentColors {
					selected := func() bool { return color.Get() == hex }
					designsystem.InlineIconButton(labels.colors[i]).Key("environment-color:" + hex).Selected(selected).
						Disabled(e.busy.Get).OnClick(func() { color.Set(hex) }).Children(func() {
						ui.DynamicOn(selected, func(active bool) {
							if active {
								environmentGlyph("check", hex)
							} else {
								environmentGlyph("globe", hex)
							}
						})
					})
				}
			})
		}
		ui.Text(func() string {
			if failure.Get() != "" {
				return labels.failed + " — " + failure.Get()
			}
			if name.Get() != "" && invalid() {
				return labels.invalidName
			}
			return ""
		}).Role(ui.RoleAlert).Style(style.TextColor(style.Palette.Danger), style.Width(style.Fill), style.SingleLine(true)).TooltipTruncated()
		ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Wrap(true)).Children(func() {
			ui.Spacer()
			designsystem.TextButton(tr("Cancel"), designsystem.ButtonPlain).Key("environment-cancel").Disabled(e.busy.Get).OnClick(closeDialog)
			if d.action == environmentEdit {
				designsystem.TextButton(action, designsystem.ButtonPrimary).Key("environment-confirm").Disabled(disabled).OnClick(submit)
			} else {
				designsystem.HoldDelete(action, disabled, submit).Key("environment-confirm")
			}
		})
	})
}

func (e *BrowserEnvironments) renderEnvironmentList(labels environmentLabels, dialog *ui.Signal[environmentDialog], current func() browserEnvironment, open func(string)) {
	active := ui.Untrack(current).ID
	viewport := ui.Current().Size()
	designsystem.ScrollViewport(ui.NewScrollState()).Key("browser-environment-content").Style(style.Width(style.Fill), style.Gap(8),
		style.MaxHeight(func() float32 { return max(1, viewport.Get().Height-164) })).Children(func() {
		if e.loadErr != nil {
			ui.Text(labels.failed).Role(ui.RoleAlert).Tooltip(e.loadErr.Error())
		}
		ui.Text(labels.open)
		row := func(item browserEnvironment) {
			selected := item.ID == active
			ui.Row().Style(designsystem.RowExit(), style.Width(style.Fill), style.Align(style.Center), style.Gap(4)).Children(func() {
				designsystem.Button(item.Name, designsystem.ButtonPlain).Key("environment-open:"+item.ID).
					Style(style.Grow(1), style.MinWidth(0)).Selected(selected).Disabled(e.busy.Get).
					OnClick(func() { open(item.ID) }).Children(func() {
					environmentGlyph("globe", item.Color)
					ui.Text(item.Name).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true)).TooltipTruncated()
					if selected {
						environmentGlyph("check", "")
					}
				})
				if item.ID == "" {
					return
				}
				designsystem.InlineIconButton(labels.edit + " — " + item.Name).Key("environment-edit:" + item.ID).
					Disabled(e.busy.Get).OnClick(func() { dialog.Set(environmentDialog{environmentEdit, item}) }).
					Children(func() { environmentGlyph("pen", "") })
				designsystem.InlineIconButton(labels.remove + " — " + item.Name).Key("environment-delete:" + item.ID).
					Disabled(e.busy.Get).OnClick(func() { dialog.Set(environmentDialog{environmentDelete, item}) }).
					Children(func() { environmentGlyph("trash-bin-minimalistic", "") })
			})
		}
		row(browserEnvironment{Name: tr("Default")})
		ui.For(e.items.Get, func(item browserEnvironment) string { return item.ID }, row)
	})
	ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6)).Children(func() {
		designsystem.TextButton(labels.create, designsystem.ButtonPrimary).Key("environment-create").
			Disabled(func() bool { return e.loadErr != nil || e.busy.Get() }).OnClick(func() {
			dialog.Set(environmentDialog{environmentEdit, browserEnvironment{Color: e.nextColor()}})
		})
		designsystem.TextButton(labels.clear, designsystem.ButtonPlain).Key("environment-clear").
			Disabled(e.busy.Get).OnClick(func() { dialog.Set(environmentDialog{environmentClear, current()}) })
		designsystem.TextButton(tr("Close"), designsystem.ButtonPlain).Key("environment-close").OnClick(func() { dialog.Set(environmentDialog{}) })
	})
}

func environmentGlyph(icon, color string) {
	size := design.Controls().IconSize
	glyph := ui.Icon(assets.Icon(icon)).Style(style.Width(size), style.Height(size))
	if color != "" {
		glyph.Style(style.TextColor(style.Hex(color)))
	}
}
