package workbench

import (
	"gcode/internal/i18n"
	localize "gcode/internal/i18n/view"

	"time"
)

func tr(message string) string { return localize.T(message) }

func date(at time.Time, layout string) string { return localize.Date(at, layout) }

func (s *State) t(message string) string {
	return i18n.In(s.snapshot.Settings.General.Language, message)
}

func (s *State) tabTitle(tab surface) string {
	switch tab.kind {
	case "goal":
		return s.t("Goal") + ": " + tab.title
	case "files", "changes", "history", "picker", "terminal", "background-tasks", "session-agents", "team":
		return s.t(tab.title)
	}
	return tab.title
}

// SetLanguage follows optimistic settings updates before backend ACKs.
func (s *State) SetLanguage(language string) {
	s.snapshot.Settings.General.Language = i18n.Normalize(language)
}
