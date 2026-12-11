package view

import (
	"gcode/internal/i18n"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/ui"
	"time"
)

type scopeKey struct{}

// Set stores only the language string in the root's frame-safe widget state.
// It keeps render helpers independent of global language and of saved UI contexts.
func Set(language string) {
	c := ui.Current()
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	*ui.Local(c.Root(), scopeKey{}, func() string { return i18n.English }) = i18n.Normalize(language)
	c.Root().Lang(i18n.Native(language))
}

// T is for explicitly identified interface text. Standalone widget fixtures keep
// English until their owner supplies settings with Set.
func T(message string, args ...any) string {
	c := ui.Current()
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	language := *ui.Local(c.Root(), scopeKey{}, func() string { return i18n.English })
	return i18n.In(language, message, args...)
}

func Date(at time.Time, layout string) string {
	c := ui.Current()
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	language := *ui.Local(c.Root(), scopeKey{}, func() string { return i18n.English })
	// TODO(mygo 1.0): Date reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	return i18n.Date(at, layout)
}
