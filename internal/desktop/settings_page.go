package desktop

import (
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func settingsPageViewport() ui.Element {
	return ui.ScrollView().Style(style.Grow(1), style.Align(style.Stretch)).Label(tr("Settings page viewport"))
}

func settingsPageContent() ui.Element {
	s := design.SettingsPage()
	// TODO(mygo 1.0): .MaxWidth(s.MaxWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(s.PaddingTop) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(s.Gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Column().Style(style.Width(style.Fill), style.MaxWidth(s.MaxWidth), style.AlignSelf(style.Center), style.Padding(s.PaddingTop, s.PaddingX, s.PaddingBottom, s.PaddingX), style.Gap(s.Gap), style.Justify(style.Start)).Label(tr("Settings page content"))
}

func settingsPageHeading(section string) ui.Element {
	return design.SettingsPage().Heading(tr(section), tr("Settings page heading")+": "+tr(section))
}
