package desktop

import (
	"context"
	"errors"
	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/i18n/service"
	localize "gcode/internal/i18n/view"
	"gcode/internal/transcript"
	"github.com/egoist/mygo"

	"strings"
	"time"
)

func tr(message string, args ...any) string { return localize.T(message, args...) }

func date(at time.Time, layout string) string { return localize.Date(at, layout) }

func (a *App) workedFor(milliseconds int64) string {
	return a.t("Worked for ") + i18n.Duration(a.state.Settings.General.Language, milliseconds)
}

func (a *App) t(message string) string { return i18n.In(a.state.Settings.General.Language, message) }

func (a *App) settingOptionText(label, value, text string) string {
	switch label {
	case "Conversation font", "Interface font", "Terminal font", "Code & diff font", "Math font", "Light theme", "Dark theme":
		return text
	case "Thread naming model":
		if value != "first-message" && value != "current-model" {
			return text
		}
	}
	return tr(text)
}

func (a *App) sidebarHeaderText(row sidebarRow) string {
	if row.ProjectID != "" || strings.HasPrefix(row.Key, "session-group:") || strings.HasPrefix(row.Key, "device:") {
		return row.Header
	}
	return a.t(row.Header)
}

func (a *App) paletteRowTitle(row paletteRow) string {
	if row.command == "" {
		return row.title
	}
	if row.command == "theme:light" {
		return a.t("Switch to light theme")
	}
	if row.command == "theme:dark" {
		return a.t("Switch to dark theme")
	}
	return a.t(row.title)
}

func (a *App) syncNativeLanguage() {
	a.workspace.SetLanguage(a.state.Settings.General.Language)
	if a.win != nil && mygo.App.Locale() != i18n.Native(a.state.Settings.General.Language) {
		mygo.App.SetLocale(i18n.Native(a.state.Settings.General.Language))
	}
}

func (a *App) activitySummary(summary contracts.ActivitySummary) string {
	return transcript.SummaryLabel(a.state.Settings.General.Language, summary)
}

func (a *App) annotationLabel(index uint32) string {
	return i18n.In(a.state.Settings.General.Language, "Annotation %d", index)
}

func (a *App) deviceDisplayName(device contracts.Device) string {
	if device.Current && device.Name == "This device" {
		return a.t("This device")
	}
	return device.Name
}

func (a *App) serviceError(err error) string {
	if err == nil {
		return ""
	}
	if message := service.ErrorMessage(a.state.Settings.General.Language, err); message != "" {
		return message
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return a.t("The operation timed out. Try again.")
	}
	return err.Error()
}
