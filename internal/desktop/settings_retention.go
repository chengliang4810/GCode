package desktop

import (
	"strconv"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) retentionSettings() {
	g := &a.state.Settings.General
	a.retentionRow("auto-archive", "Auto-archive inactive chats", "", "", &g.AutoArchiveAfter)
	line()
	a.retentionRow("auto-delete", "Delete archived chats after", "", "Permanently deletes chats and their unshared files, counting from the archive date. Pinned chats are kept.", &g.AutoDeleteAfter)
}

func retentionLabel(value string) string {
	switch days := contracts.RetentionDays(value); days {
	case 0:
		return tr("Never")
	case 1:
		return tr("1 day")
	default:
		return tr("%d days", days)
	}
}

func (a *App) retentionRow(key, title, description, warning string, value *string) {
	selected := ui.NewSignal(*value)
	visible := ui.NewSignal(false)
	draft := ui.NewSignal("")
	message := ui.NewSignal("")
	save := func(next string) {
		selected.Set(next)
		if *value != next {
			*value = next
			a.saveSettings()
		}
	}
	a.settingsRow(title, description, func() {
		choice := designsystem.SelectSignal(selected)
		shown := func() string { return retentionLabel(selected.Get()) }
		choice.Trigger.Key(key + "-choice").Label(tr("Choose ") + tr(title)).Value(shown).Style(style.MinWidth(124)).OnChange(func() {
			next := selected.Peek()
			if next == "" || next != "custom" && warning == "" {
				save(next)
				return
			}
			selected.Set(*value)
			if next == "custom" {
				next = *value
			}
			draft.Set(strings.TrimSuffix(next, "d"))
			message.Set("")
			visible.Set(true)
		}).Children(func() {
			ui.Text(shown).Style(style.Grow(1), style.SingleLine(true))
			icon("alt-arrow-down", 13)
		})
		choice.Popup(func(panel ui.Element) {
			designsystem.SelectPopup(panel, choice.Trigger).Style(style.MinWidth(160)).Children(func() {
				designsystem.ScrollViewport(ui.NewScrollState()).Style(style.MaxHeight(280)).Children(func() {
					for _, option := range []string{"", "3d", "7d", "14d", "30d", "90d", "custom"} {
						label := retentionLabel(option)
						if option == "custom" {
							label = tr("Custom…")
						}
						designsystem.SelectItem(choice.Item(option)).Key(key + "-" + option).Label(label).Children(func() {
							ui.Text(label).Style(style.Grow(1))
							ui.Show(func() bool { return selected.Get() == option }, func() { icon("check", 13) })
						})
					}
				})
			})
		})
	})
	confirm := func() {
		days, err := strconv.Atoi(strings.TrimSpace(draft.Peek()))
		next := strconv.Itoa(days) + "d"
		if err != nil || contracts.RetentionDays(next) == 0 {
			message.Set(tr("Enter a whole number from 1 to 36500."))
			return
		}
		visible.Set(false)
		save(next)
	}
	a.drawSettingsDialogContent(key+"-dialog", func() string { return tr(title) }, visible, 420, func() bool { return false }, message.Get, func() {
		if warning != "" {
			ui.Text(tr(warning))
		}
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			field := designsystem.TextInputSignal(draft)
			field.Element.Key(key+"-days").Label(tr("Days")).Style(style.Grow(1), style.MinWidth(0)).AutoFocus()
			ui.Text(tr("Days"))
		})
	}, func() {
		ui.Row().Style(style.Gap(8), style.Width(style.Fill)).Children(func() {
			ui.Spacer()
			textButton(tr("Cancel")).OnClick(func() { visible.Set(false) })
			saveButton := primaryButton
			if warning != "" {
				saveButton = dangerButton
			}
			saveButton(tr("Save")).Key(key + "-save").OnClick(confirm)
		})
	})
}
