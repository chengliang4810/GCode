package desktop

import (
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type memoryPageState struct {
	pageRevision *ui.Signal[uint64]
	busy         *ui.Signal[bool]
}

func (s *memoryPageState) refreshPage() {
	if s.pageRevision != nil {
		s.pageRevision.Update(func(n uint64) uint64 { return n + 1 })
	}
}

func (a *App) memoryPage() {
	s := &a.memoryUI
	if s.pageRevision == nil {
		s.pageRevision = ui.NewSignal(uint64(0))
		s.busy = ui.NewSignal(false)
	}
	ui.Show(func() bool {
		s.pageRevision.Get()
		return !a.state.Memory.Restricted
	}, a.memorySettings)
}

func (a *App) memorySettings() {
	s := &a.memoryUI
	scope := ui.NewSignal(memoryScope{projectID: a.projectID})
	query := ui.NewSignal("")
	dialog := &memoryDialog{open: ui.NewSignal(false), message: ui.NewSignal("")}
	ui.Dynamic(func() {
		s.pageRevision.Get()
		a.memorySwitches()
	})
	ui.Row().Key("memory-toolbar").Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(8)).Children(func() {
		ui.Column().Style(style.Basis(184), style.MinWidth(0), style.Grow(1)).Children(func() {
			a.memoryScopeSelect("memory-scope", scope, true)
		})
		search := designsystem.TextInputSignal(query).Placeholder(tr("Search memories"))
		search.Element.Key("memory-search").Label(tr("Search memories")).Style(style.Basis(180), style.Grow(2), style.MinWidth(0))
		target := func(selected memoryScope) string {
			if !selected.all {
				return selected.projectID
			}
			return a.projectID
		}
		buttonWithIcon(tr("Add memory"), "plus", designsystem.ButtonPrimary).Key("memory-add").Disabled(func() bool {
			return a.memoryWriteDisabled(target(scope.Get()))
		}).OnClick(func() {
			dialog.show(contracts.SaveMemory, contracts.MemoryEntry{ProjectID: target(scope.Peek())}, nil)
		})
	})
	ui.Dynamic(func() {
		s.pageRevision.Get()
		filter := scope.Get()
		term := strings.ToLower(strings.TrimSpace(query.Get()))
		entries := filter.entries(a.state.Memory.Entries, term)
		a.memoryList(entries, filter, term, dialog)
	})
	a.memoryDialogs(dialog, scope, query)
}

func (a *App) memoryWriteDisabled(projectID string) bool {
	a.memoryUI.pageRevision.Get()
	if !a.state.Memory.Enabled || a.memoryUI.busy.Get() {
		return true
	}
	if projectID == "" {
		return false
	}
	a.sidebarUI.updates().Get()
	return !a.hasProject(projectID)
}

func (a *App) memorySwitches() {
	enabled, capture := a.state.Memory.Enabled, a.state.Memory.AutoCapture
	a.settingsCard(func() {
		a.settingsRow("Use memory across conversations", "Relevant memories may be sent to the model. Turning this off keeps saved memories.", func() {
			a.controlSwitch(&enabled, tr("Enable memory"), false, func(on bool) {
				a.memoryAction(contracts.EditMemory{Action: contracts.ToggleMemory, Enabled: on}, nil)
			}).Key("memory-enabled").Disabled(a.memoryUI.busy.Get)
		})
		line()
		a.settingsRow("Remember preferences automatically", "Save preferences from your messages for future conversations.", func() {
			a.controlSwitch(&capture, tr("Enable automatic memory capture"), false, func(on bool) {
				a.memoryAction(contracts.EditMemory{Action: contracts.ToggleMemoryCapture, Enabled: on}, nil)
			}).Key("memory-auto-capture").Disabled(func() bool { return a.memoryWriteDisabled("") })
		})
	})
}

func (a *App) memoryAction(command contracts.EditMemory, done func(error)) {
	s := &a.memoryUI
	if s.busy.Peek() || a.state.Memory.Restricted {
		return
	}
	s.busy.Set(true)
	scope, generation := a.captureSessionScope()
	a.backgroundTask(func() func() {
		err := command.Apply(a.ctx, a.service)
		snapshot, snapshotErr := a.service.Snapshot(a.ctx, scope...)
		return func() {
			if snapshotErr == nil && a.sessionGenerationCurrent(generation, scope) {
				a.apply(snapshot)
			}
			s.busy.Set(false)
			if done != nil {
				done(err)
			} else if err != nil {
				a.notification(toastError, a.serviceError(err))
			}
			if err != nil {
				s.refreshPage()
			} else if snapshotErr != nil {
				a.notification(toastWarning, a.t("Memory saved, but the list could not be refreshed."))
			}
		}
	})
}

type memoryScope struct {
	projectID string
	all       bool
}

func (scope memoryScope) entries(all []contracts.MemoryEntry, query string) []contracts.MemoryEntry {
	var matches []contracts.MemoryEntry
	for _, entry := range all {
		if !scope.all && entry.ProjectID != scope.projectID {
			continue
		}
		if query == "" || strings.Contains(strings.ToLower(entry.Content), query) {
			matches = append(matches, entry)
		}
	}
	return matches
}

func (a *App) memoryScopeName(scope memoryScope) string {
	switch {
	case scope.all:
		return tr("All memories")
	case scope.projectID == "":
		return tr("Global")
	}
	for _, project := range a.state.Projects {
		if project.ID != scope.projectID {
			continue
		}
		duplicate := slices.ContainsFunc(a.state.Projects, func(other contracts.Project) bool {
			return other.ID != project.ID && other.Name == project.Name
		})
		if duplicate || project.Name == tr("Global") || project.Name == tr("All memories") {
			return project.Name + " (" + project.Path + ")"
		}
		return project.Name
	}
	return tr("Project %s", scope.projectID)
}

func (a *App) memoryScopeSelect(key string, selected *ui.Signal[memoryScope], filter bool) {
	choice := designsystem.SelectSignal(selected)
	shown := func() string {
		a.sidebarUI.updates().Get()
		return a.memoryScopeName(selected.Get())
	}
	choice.Trigger.Key(key).Label(tr("Memory scope")).Value(shown).Disabled(a.memoryUI.busy.Get).
		Style(style.Width(style.Fill), style.MinWidth(0)).Children(func() {
		ui.Text(shown).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true)).TooltipTruncated()
		icon("alt-arrow-down", 13)
	})
	choice.Popup(func(panel ui.Element) {
		designsystem.SelectPopup(panel, choice.Trigger).Style(style.MaxWidth(360)).Children(func() {
			designsystem.ScrollViewport(ui.NewScrollState()).Style(style.MaxHeight(280)).Children(func() {
				option := func(scope memoryScope, path string) {
					label := a.memoryScopeName(scope)
					item := designsystem.SelectItem(choice.Item(scope)).Label(label)
					if path != "" {
						item.Tooltip(path)
					}
					item.Children(func() {
						ui.Text(label).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true)).TooltipTruncated()
						ui.Show(func() bool { return scope == selected.Get() }, func() { icon("check", 13) })
					})
				}
				if filter {
					option(memoryScope{all: true}, "")
				}
				option(memoryScope{}, "")
				seen := map[string]bool{"": true}
				for _, project := range a.state.Projects {
					seen[project.ID] = true
					option(memoryScope{projectID: project.ID}, project.Path)
				}
				if filter {
					for _, entry := range a.state.Memory.Entries {
						if id := entry.ProjectID; !seen[id] {
							seen[id] = true
							option(memoryScope{projectID: id}, "")
						}
					}
				}
			})
		})
	})
}

func (a *App) memoryList(entries []contracts.MemoryEntry, scope memoryScope, term string, dialog *memoryDialog) {
	ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
		ui.Text(tr("Saved memories (%d)", len(entries))).Style(style.TextColor(style.Palette.TextMuted), style.Grow(1), style.NoShrink(true))
		label := tr("Clear global memories")
		if scope.all {
			label = tr("Clear all memories")
		} else if scope.projectID != "" {
			label = tr("Clear project memories")
		}
		clear := textButton(label).Key("memory-clear").Disabled(func() bool {
			return len(entries) == 0 || term != "" || a.memoryUI.busy.Get()
		}).OnClick(func() {
			action := contracts.ClearMemory
			if scope.all {
				action = contracts.ClearAllMemory
			}
			dialog.show(action, contracts.MemoryEntry{ProjectID: scope.projectID}, entries)
		})
		if term != "" {
			clear.Tooltip(tr("Clear the search before deleting memories in bulk."))
		}
	})
	a.settingsCard(func() {
		if len(entries) == 0 {
			label := tr("No saved memories")
			if term != "" {
				label = tr("No matching memories")
			}
			ui.Text(label).Style(style.Width(style.Fill), style.Padding(16), style.TextColor(style.Palette.TextMuted))
			return
		}
		a.memoryRows(entries, dialog)
	})
}

func (a *App) memoryRows(entries []contracts.MemoryEntry, dialog *memoryDialog) {
	const batch = 20
	for i, entry := range entries[:min(batch, len(entries))] {
		if i > 0 {
			line()
		}
		a.memoryRow(entry, dialog)
	}
	if len(entries) > batch {
		more := ui.NewSignal(false)
		line()
		ui.Show(more, func() { a.memoryRows(entries[batch:], dialog) }, func() {
			textButton(tr("Show more")).Key("memory-more").Style(style.AlignSelf(style.Center)).OnClick(func() { more.Set(true) })
		})
	}
}

func (a *App) memoryRow(entry contracts.MemoryEntry, dialog *memoryDialog) {
	busy := a.memoryUI.busy.Get
	ui.Column().Key("memory-row-"+entry.ID).Style(style.Width(style.Fill), style.Padding(10, 14), style.Gap(6)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(func() string {
					a.sidebarUI.updates().Get()
					return a.memoryScopeName(memoryScope{projectID: entry.ProjectID})
				}).Style(style.MinWidth(0), style.SingleLine(true), style.FontWeight(500)).TooltipTruncated()
				ui.Text(memorySourceLabel(entry.Source)).Style(style.TextColor(style.Palette.TextMuted), style.FontSize(design.TextSize(design.TextBase)))
				if !entry.UpdatedAt.IsZero() {
					ui.Text(date(entry.UpdatedAt.Local(), "Jan 2, 2006 15:04")).Style(style.TextColor(style.Palette.TextMuted))
				}
			})
			if entry.SessionID != "" && a.hasSession(entry.SessionID) {
				iconButton("chat-round-line", tr("Open source conversation")).Key("memory-source-" + entry.ID).Disabled(busy).OnClick(func() {
					a.openTaskConversation(entry.SessionID)
				})
			}
			iconButton("pen", tr("Edit memory")).Key("memory-edit-" + entry.ID).Disabled(func() bool {
				return a.memoryWriteDisabled(entry.ProjectID)
			}).OnClick(func() {
				dialog.show(contracts.SaveMemory, entry, nil)
			})
			iconButton("trash-bin-minimalistic", tr("Delete memory")).Key("memory-delete-" + entry.ID).Disabled(busy).OnClick(func() {
				dialog.show(contracts.DeleteMemory, entry, nil)
			})
		})
		ui.Text(entry.Content).Style(style.Width(style.Fill), style.LineHeight(1.5)).Selectable()
	})
}

func memorySourceLabel(source contracts.MemorySource) string {
	switch source {
	case contracts.MemoryUser:
		return tr("Requested by you")
	case contracts.MemoryPreference:
		return tr("Automatic preference")
	case contracts.MemoryModel:
		return tr("Saved by the model")
	default:
		return tr("Added manually")
	}
}
