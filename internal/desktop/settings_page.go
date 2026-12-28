package desktop

import (
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func settingsPageViewport() ui.Element {
	return designsystem.PageScrollViewport(ui.NewScrollState()).Style(style.Grow(1), style.Align(style.Stretch)).Label(tr("Settings page viewport"))
}

func settingsPageContent() ui.Element {
	s := design.SettingsPage()
	return ui.Column().Style(style.Width(style.Fill), style.MaxWidth(s.MaxWidth), style.AlignSelf(style.Center), style.Padding(s.PaddingTop, s.PaddingX, s.PaddingBottom, s.PaddingX), style.Gap(s.Gap), style.Justify(style.Start)).Label(tr("Settings page content"))
}

func settingsPageHeading(section string) ui.Element {
	return design.SettingsPage().Heading(tr(section), tr("Settings page heading")+": "+tr(section))
}
