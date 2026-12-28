package desktop

import (
	"slices"
	"strings"
	"unicode/utf8"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type memoryDialog struct {
	open    *ui.Signal[bool]
	message *ui.Signal[string]
	action  contracts.EditMemoryAction
	entry   contracts.MemoryEntry
	entries []contracts.MemoryEntry
	scope   *ui.Signal[memoryScope]
	text    *ui.Signal[string]
}

func (d *memoryDialog) show(action contracts.EditMemoryAction, entry contracts.MemoryEntry, entries []contracts.MemoryEntry) {
	d.action, d.entry, d.entries = action, entry, entries
	d.scope = ui.NewSignal(memoryScope{projectID: entry.ProjectID, all: action == contracts.ClearAllMemory})
	d.text = ui.NewSignal(entry.Content)
	d.message.Set("")
	d.open.Set(true)
}

func (d *memoryDialog) title() string {
	switch d.action {
	case contracts.DeleteMemory:
		return tr("Delete memory")
	case contracts.ClearAllMemory:
		return tr("Clear all memories")
	case contracts.ClearMemory:
		return tr("Clear memories")
	}
	if d.entry.ID == "" {
		return tr("Add memory")
	}
	return tr("Edit memory")
}

func (a *App) memoryDialogs(d *memoryDialog, filter *ui.Signal[memoryScope], query *ui.Signal[string]) {
	busy := a.memoryUI.busy
	ui.Watch(d.open.Get, func(open, _ bool) {
		if open {
			return
		}
		if busy.Peek() {
			d.open.Set(true)
			return
		}
		d.entry, d.entries = contracts.MemoryEntry{}, nil
		if d.text != nil {
			d.text.Set("")
		}
		d.message.Set("")
	})
	a.drawSettingsDialogContent("memory-dialog", d.title, d.open, 520, busy.Get, d.message.Get, func() {
		if d.action == contracts.SaveMemory {
			a.memoryEditor(d)
			return
		}
		scope := a.memoryScopeName(d.scope.Peek())
		switch d.action {
		case contracts.DeleteMemory:
			ui.Text(tr("Delete this memory from “%s”? This cannot be undone.", scope)).Style(style.Width(style.Fill))
			ui.Text(d.entry.Content).Style(style.Width(style.Fill), style.LineHeight(1.5)).Selectable()
		case contracts.ClearMemory:
			ui.Text(tr("Delete every memory in “%s” (%d)? Other scopes are kept. This cannot be undone.", scope, len(d.entries))).Style(style.Width(style.Fill))
		case contracts.ClearAllMemory:
			ui.Text(tr("Delete all global and project memories (%d)? This cannot be undone.", len(d.entries))).Style(style.Width(style.Fill))
		}
	}, func() {
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8), style.Justify(style.End)).Children(func() {
			cancel := textButton(tr("Cancel")).Key("memory-cancel").Disabled(busy.Get).OnClick(func() { d.open.Set(false) })
			submit := func() { a.submitMemory(d, filter, query) }
			if d.action == contracts.SaveMemory {
				primaryButton(tr("Save")).Key("memory-save").Disabled(func() bool {
					text := d.text.Get()
					return a.memoryWriteDisabled(d.scope.Get().projectID) || strings.TrimSpace(text) == "" || utf8.RuneCountInString(text) > contracts.MaxMemoryRunes
				}).OnClick(submit)
				return
			}
			cancel.AutoFocus()
			dangerButton(tr("Confirm delete")).Key("memory-confirm-delete").Disabled(busy.Get).OnClick(submit)
		})
	})
}

func (a *App) memoryEditor(d *memoryDialog) {
	if d.entry.ID == "" {
		a.memoryScopeSelect("memory-editor-scope", d.scope, false)
	} else {
		ui.Text(a.memoryScopeName(d.scope.Peek())).Style(style.Width(style.Fill), style.FontWeight(500))
	}
	ui.Text(func() string {
		if d.scope.Get().projectID == "" {
			return tr("Global memories can be used in any project. Do not include secrets.")
		}
		return tr("Only this project can use this memory. Do not include secrets.")
	}).Style(style.Width(style.Fill), style.TextColor(style.Palette.TextMuted))
	input := designsystem.TextAreaSignal(d.text).Placeholder(tr("One fact or preference"))
	input.OnChange(func() { d.message.Set("") })
	input.Element.Key("memory-content").Label(tr("Memory content")).AutoFocus().Disabled(a.memoryUI.busy.Get).
		Style(style.Width(style.Fill), style.Height(144))
	designsystem.Counter(func() string {
		return tr("%d / %d characters", utf8.RuneCountInString(d.text.Get()), contracts.MaxMemoryRunes)
	}).Style(style.AlignSelf(style.End), style.Dynamic(func() style.Attr {
		if utf8.RuneCountInString(d.text.Get()) > contracts.MaxMemoryRunes {
			return style.TextColor(a.palette.Readable(a.palette.Danger))
		}
		return style.TextColor(style.Palette.TextMuted)
	}))
}

func (a *App) submitMemory(d *memoryDialog, filter *ui.Signal[memoryScope], query *ui.Signal[string]) {
	scope := d.scope.Peek()
	current := a.state.Memory.Entries
	if d.entry.ID != "" && !slices.Contains(current, d.entry) ||
		d.entries != nil && !slices.Equal(scope.entries(current, ""), d.entries) {
		d.message.Set(a.t("The memories have changed. Close this dialog and review the latest entries."))
		return
	}
	command := contracts.EditMemory{Action: d.action, ID: d.entry.ID, ProjectID: scope.projectID}
	command.Expected = command.Version(current)
	if command.Action == contracts.SaveMemory {
		command.Content = strings.TrimSpace(d.text.Peek())
	}
	a.memoryAction(command, func(err error) {
		if err != nil {
			d.message.Set(a.t(a.serviceError(err)))
			return
		}
		if command.Action == contracts.SaveMemory && command.ID == "" {
			filter.Set(scope)
			query.Set("")
		}
		d.open.Set(false)
	})
}
