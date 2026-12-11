package desktop

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
)

func (a *App) worktreeBranchPrefixSetting() {
	c := ui.Current()
	const key = "worktree-branch-prefix"
	value := &a.state.Settings.General.WorktreeBranchPrefix
	owner := ui.Column().Key(key).Style(s.Width(144), s.NoShrink(true))
	type branchPrefixDraft struct {
		saved string
		text  string
	}
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	draft := ui.Local(owner, "draft", func() branchPrefixDraft {
		return branchPrefixDraft{saved: *value, text: *value}
	})
	if draft.saved != *value {
		draft.saved, draft.text = *value, *value
	}
	owner.Children(func() {
		commit := func() {
			prefix := strings.TrimSpace(draft.text)
			if len(prefix) > 1 {
				prefix = strings.TrimSuffix(prefix, "/")
			}
			if err := contracts.ValidateWorktreeBranchPrefix(prefix); err != nil {
				draft.text = *value
				a.notification(toastError, a.t("Use letters, digits, hyphens, underscores and slash-separated segments for the branch prefix."))
				return
			}
			draft.saved, draft.text = prefix, prefix
			if prefix != *value {
				*value = prefix
				a.saveSettings()
			}
		}
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		input := designsystem.TextInput(c.Key(key+"-input"), &draft.text).
			Label(tr("Edit worktree branch prefix")).Placeholder(contracts.DefaultWorktreeBranchPrefix).FillWidth()
		a.settingsInputCommit(input, commit).OnSubmit(commit)
	})
}

func (a *App) settingsPositiveInteger(key, label string, value int, save func(int)) {
	c := ui.Current()
	owner := ui.Column().Key(key).Style(s.Width(88), s.NoShrink(true))
	type numberDraft struct {
		value int
		text  string
	}
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	draft := ui.Local(owner, "draft", func() numberDraft {
		return numberDraft{value: value, text: strconv.Itoa(value)}
	})
	if draft.value != value {
		draft.value, draft.text = value, strconv.Itoa(value)
	}
	owner.Children(func() {
		commit := func() {
			number, err := strconv.Atoi(strings.TrimSpace(draft.text))
			draft.text = strconv.Itoa(value)
			if err != nil || number < 1 {
				a.notification(toastError, a.t("Enter a whole number of at least 1."))
				return
			}
			if number != value {
				draft.value, draft.text = number, strconv.Itoa(number)
				save(number)
			}
		}
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		input := designsystem.TextInput(c.Key(key+"-input"), &draft.text).FillWidth().Label(tr(label))
		a.settingsInputCommit(input, commit).OnSubmit(commit)
	})
}

func (a *App) flushSettingsEdits() {
	commit := a.pendingSettingsInputCommit
	a.pendingSettingsInputCommit = nil
	if a.section == "Personalization" && a.agentsDraft != a.agentsSaved {
		a.saveGlobalAgentsDraft()
		return
	}
	if commit != nil {
		commit()
	}
}

// A section change can remove a focused editor before its blur is rendered.
// Remember the latest edited field so navigation can commit it explicitly.
func (a *App) settingsInputCommit(input ui.Element, commit func()) ui.Element {
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	dirty := ui.Local(input, "settings-input-dirty", func() bool { return false })
	flush := func() {
		if !*dirty {
			return
		}
		*dirty = false
		commit()
	}
	if !input.FocusWithin() {
		flush()
	}
	return input.OnChange(func() {
		*dirty = true
		a.pendingSettingsInputCommit = flush
	})
}
