package desktop

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	"gcode/internal/i18n"
)

func (a *App) worktreeBranchPrefixSetting() {
	const key = "worktree-branch-prefix"
	value := &a.state.Settings.General.WorktreeBranchPrefix
	ui.Column().Key(key).Style(s.Width(144), s.NoShrink(true)).Children(func() {
		draft := ui.NewSignal(*value)
		commit := func() {
			prefix := strings.TrimSpace(draft.Peek())
			if len(prefix) > 1 {
				prefix = strings.TrimSuffix(prefix, "/")
			}
			if err := contracts.ValidateWorktreeBranchPrefix(prefix); err != nil {
				draft.Set(*value)
				a.notification(toastError, a.t("Use letters, digits, hyphens, underscores and slash-separated segments for the branch prefix."))
				return
			}
			draft.Set(prefix)
			if prefix != *value {
				*value = prefix
				a.saveSettings()
			}
		}
		input := designsystem.TextInputSignal(draft).Placeholder(contracts.DefaultWorktreeBranchPrefix)
		field := input.Element.Key(key + "-input").Label(tr("Edit worktree branch prefix")).Style(s.Width(s.Fill))
		input.OnSubmit(a.settingsInputCommit(field, commit))
	})
}

func (a *App) promptLanguageSetting() {
	const key = "prompt-language"
	value := &a.state.Settings.General.PromptLanguage
	ui.Column().Key(key).Style(s.Width(180), s.NoShrink(true)).Children(func() {
		draft := ui.NewSignal(*value)
		commit := func() {
			language := strings.TrimSpace(draft.Peek())
			draft.Set(language)
			if language != *value {
				*value = language
				a.saveSettings()
			}
		}
		placeholder := "中文"
		if i18n.Normalize(a.state.Settings.General.Language) == i18n.English {
			placeholder = "English"
		}
		input := designsystem.TextInputSignal(draft).Placeholder(placeholder)
		field := input.Element.Key(key + "-input").Label(tr("Edit prompt language")).Style(s.Width(s.Fill))
		input.OnSubmit(a.settingsInputCommit(field, commit))
	})
}

func (a *App) settingsPositiveInteger(key, label string, value int, save func(int)) {
	ui.Column().Key(key).Style(s.Width(88), s.NoShrink(true)).Children(func() {
		draft := ui.NewSignal(strconv.Itoa(value))
		commit := func() {
			number, err := strconv.Atoi(strings.TrimSpace(draft.Peek()))
			if err != nil || number < 1 {
				draft.Set(strconv.Itoa(value))
				a.notification(toastError, a.t("Enter a whole number of at least 1."))
				return
			}
			draft.Set(strconv.Itoa(number))
			if number != value {
				value = number
				save(number)
			}
		}
		input := designsystem.TextInputSignal(draft)
		field := input.Element.Key(key + "-input").Style(s.Width(s.Fill)).Label(tr(label))
		input.OnSubmit(a.settingsInputCommit(field, commit))
	})
}

type settingsInputEdit struct {
	commit func()
}

func (a *App) flushSettingsEdits() {
	edit := a.pendingSettingsInputCommit
	a.pendingSettingsInputCommit = nil
	if a.section == "Personalization" && (a.agentsSaving || a.agentsDraft != a.agentsSaved) {
		a.saveGlobalAgentsDraft()
		return
	}
	if edit != nil {
		edit.commit()
	}
}

// Navigation can remove a field before focus leaves it. Keep its pending
// commit until blur, submission, or the explicit section-change flush.
func (a *App) settingsInputCommit(input ui.Element, commit func()) func() {
	edit := &settingsInputEdit{commit: commit}
	flush := func() {
		if a.pendingSettingsInputCommit == edit {
			a.pendingSettingsInputCommit = nil
			edit.commit()
		}
	}
	input.OnChange(func() {
		a.pendingSettingsInputCommit = edit
	}).OnFocusLeave(flush)
	ui.OnCleanup(func() {
		if a.pendingSettingsInputCommit == edit {
			a.pendingSettingsInputCommit = nil
		}
	})
	return flush
}
