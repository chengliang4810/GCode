package desktop

import (
	"errors"

	"gcode/internal/contracts"
	"gcode/internal/remote"
)

// Only the serial job worker reads the preceding write's committed revision.
// The UI keeps its own redacted copy until the receipt or a newer host update.
type settingsWrite struct {
	previous  *settingsWrite
	id        string
	visible   contracts.Settings
	committed uint64
	settled   bool
}

func (a *App) saveSettings() {
	a.saveSettingsWithID("")
}

func (a *App) saveSettingsWithID(id string) {
	a.syncComposerSendPreference()
	update := contracts.UpdateSettings{ID: id, Settings: &a.state.Settings}.Clone()
	a.state.Settings = a.state.Settings.ClientView()
	a.syncNativeAppearance()
	a.refreshAppearanceIfChanged()
	a.syncNativeLanguage()
	write := &settingsWrite{id: id, previous: a.pendingSettings, visible: update.Settings.ClientView()}
	a.dispatchJob(appJob{Operation: update, settings: write})
	a.refreshBackground()
}

func (a *App) executeSettingsWrite(write *settingsWrite, update contracts.UpdateSettings) error {
	draft := *update.Settings
	if previous := write.previous; previous != nil {
		if previous.committed == 0 || previous.visible.Revision != draft.Revision {
			return contracts.ErrSettingsChanged
		}
		draft.Revision = previous.committed
	}
	update.Settings = &draft
	if err := a.service.UpdateSettings(a.ctx, update); err != nil {
		return err
	}
	write.committed = draft.Revision + 1
	return nil
}

func (a *App) finishSettingsWrite(write *settingsWrite, err error) bool {
	if write.settled {
		return false
	}
	write.settled = true
	var conflict *remote.SettingsConflict
	if errors.As(err, &conflict) && conflict.Current.Revision > a.authoritativeSettings.Revision {
		a.authoritativeSettings = copySettings(conflict.Current.ClientView())
	} else if err == nil && write.committed > a.authoritativeSettings.Revision {
		confirmed := copySettings(write.visible)
		confirmed.Revision = write.committed
		confirmed.Normalize()
		a.authoritativeSettings = confirmed
	}
	if err == nil && write.id != "" && write.id == a.pendingWidths.request {
		a.pendingWidths = paneWidthChanges{}
	}
	if a.pendingSettings == write {
		a.pendingSettings = nil
		visible := a.authoritativeSettings
		// A full queue rejects the newest edit before the previous job finishes.
		if previous := write.previous; err != nil && previous != nil && !previous.settled {
			a.pendingSettings = previous
			visible = previous.visible
		}
		a.state.Settings = copySettings(visible)
		a.pendingWidths.apply(&a.state.Settings)
		a.syncNativeAppearance()
		a.syncNativeLanguage()
		a.refreshBackground()
		if a.runtimeUI.subagentRevision != nil {
			a.runtimeUI.refreshSubagent()
		}
	}
	write.previous = nil
	return true
}
