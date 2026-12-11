package view

import (
	"time"

	"gcode/internal/i18n"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/ui"
)

func language() string {
	if locale := ui.Current().Locale(); locale != "" {
		return locale
	}
	return i18n.English
}

// T translates an interface message using the window's language.
func T(message string, args ...any) string {
	return i18n.In(language(), message, args...)
}

func Date(at time.Time, layout string) string {
	return i18n.Date(language(), at, layout)
}
