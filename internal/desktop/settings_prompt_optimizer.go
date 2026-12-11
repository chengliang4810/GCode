package desktop

import (
	"slices"
	"strconv"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type optimizerPreferences struct {
	open  bool
	draft contracts.PromptOptimizerSettings
}

func (a *App) optimizerSettings() contracts.PromptOptimizerSettings {
	s := a.state.Settings.PromptOptimizer
	s.ResultCount = s.Count()
	s.Presets = slices.Clone(s.Presets)
	if s.Presets == nil {
		for _, item := range []contracts.OptimizePreset{
			{Name: "Clearer", Guidance: "Clarify the goal and remove ambiguity."},
			{Name: "More specific", Guidance: "Make the expected result concrete using only details already supplied."},
			{Name: "Structured", Guidance: "Organize the context, task and expected result."},
		} {
			s.Presets = append(s.Presets, contracts.OptimizePreset{Name: a.t(item.Name), Guidance: a.t(item.Guidance)})
		}
	}
	return s
}

func (a *App) showOptimizerSettings() {
	a.cancelRewrite()
	a.optimizerPrefs = optimizerPreferences{open: true, draft: a.optimizerSettings()}
}

func (a *App) optimizerSettingsDialog() {
	p := &a.optimizerPrefs
	if !p.open {
		return
	}
	d := &p.draft
	a.settingsDialogWithFooter("optimizer-settings-dialog", "Prompt optimization settings", &p.open, 620, func() {
		a.settingsRow("Optimization model", "", func() {
			a.assistanceModelPicker("Optimization model", d.ModelID, func(id string) { d.ModelID = id })
		})
		a.settingsRow("Use recent conversation", "", func() {
			use := !d.ExcludeConversation
			// TODO(mygo 1.0): controlSwitch no longer takes a context: give the key to the element it makes with .Key
			a.controlSwitch(&use, tr("Use recent conversation"), false, func(v bool) { d.ExcludeConversation = !v })
		})
		a.settingsRow("Number of rewrites", "Each rewrite uses one model request.", func() {
			for n := 1; n <= 5; n++ {
				label := strconv.Itoa(n)
				// TODO(mygo 1.0): controlNavButtonNatural no longer takes a context: give the key to the element it makes with .Key
				controlNavButtonNatural(label, d.ResultCount == n).Children(func() { ui.Text(label) }).OnClick(func() { d.ResultCount = n })
			}
		})
		a.settingsRow("Choose a direction before optimizing", "", func() {
			// TODO(mygo 1.0): controlSwitch no longer takes a context: give the key to the element it makes with .Key
			a.controlSwitch(&d.ChoosePreset, tr("Choose a direction before optimizing"), false, func(bool) {})
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if !d.ChoosePreset {
			ui.Text(tr("Rewrite guidance"))
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			designsystem.TextArea(&d.Guidance).Element.Key("rewrite-guidance").Style(style.Width(style.Fill), style.Height(84)).Label(tr("Rewrite guidance"))
			return
		}
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i := range d.Presets {
			ui.Column().Key("direction-"+strconv.Itoa(i)).Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
				resourceText("direction-name", "Direction name", &d.Presets[i].Name)
				designsystem.TextArea(&d.Presets[i].Guidance).Element.Key("direction-guidance").Style(style.Width(style.Fill), style.Height(72)).Label(tr("Rewrite guidance"))
				// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
				textButton(tr("Remove")).Style(style.AlignSelf(style.End)).OnClick(func() { d.Presets = slices.Delete(d.Presets, i, i+1) })
			})
		}
		// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
		textButton(tr("Add direction")).OnClick(func() { d.Presets = append(d.Presets, contracts.OptimizePreset{}) })
	}, func() {
		ui.Row().Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(8)).Children(func() {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Cancel")).OnClick(func() { p.open = false })
			// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
			primaryButton(tr("Save")).OnClick(func() {
				a.state.Settings.PromptOptimizer = *d
				a.state.Settings.PromptOptimizer.Presets = slices.Clone(d.Presets)
				a.saveSettings()
				p.open = false
			})
		})
	})
}
