package desktop

import (
	"slices"
	"strconv"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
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

func (a *App) optimizerSettingsDialog(c *ui.Context) {
	p := &a.optimizerPrefs
	if !p.open {
		return
	}
	d := &p.draft
	a.settingsDialogWithFooter(c, "optimizer-settings-dialog", "Prompt optimization settings", &p.open, 620, func() {
		a.settingsRow(c, "Optimization model", "", func() {
			a.assistanceModelPicker(c, "Optimization model", d.ModelID, func(id string) { d.ModelID = id })
		})
		a.settingsRow(c, "Use recent conversation", "", func() {
			use := !d.ExcludeConversation
			a.controlSwitch(c.Key("use-conversation"), &use, tr(c, "Use recent conversation"), false, func(v bool) { d.ExcludeConversation = !v })
		})
		a.settingsRow(c, "Number of rewrites", "Each rewrite uses one model request.", func() {
			for n := 1; n <= 5; n++ {
				label := strconv.Itoa(n)
				controlNavButtonNatural(c.Key("count-"+label), label, d.ResultCount == n).Children(func() { ui.Text(c, label) }).OnClick(func() { d.ResultCount = n })
			}
		})
		a.settingsRow(c, "Choose a direction before optimizing", "", func() {
			a.controlSwitch(c.Key("choose-direction"), &d.ChoosePreset, tr(c, "Choose a direction before optimizing"), false, func(bool) {})
		})
		if !d.ChoosePreset {
			ui.Text(c, tr(c, "Rewrite guidance"))
			designsystem.TextArea(c.Key("rewrite-guidance"), &d.Guidance).FillWidth().Height(84).Label(tr(c, "Rewrite guidance"))
			return
		}
		for i := range d.Presets {
			ui.Column(c.Key("direction-" + strconv.Itoa(i))).FillWidth().Gap(4).Children(func() {
				resourceText(c, "direction-name", "Direction name", &d.Presets[i].Name)
				designsystem.TextArea(c.Key("direction-guidance"), &d.Presets[i].Guidance).FillWidth().Height(72).Label(tr(c, "Rewrite guidance"))
				textButton(c.Key("remove-direction"), tr(c, "Remove")).AlignSelf(ui.End).OnClick(func() { d.Presets = slices.Delete(d.Presets, i, i+1) })
			})
		}
		textButton(c.Key("add-direction"), tr(c, "Add direction")).OnClick(func() { d.Presets = append(d.Presets, contracts.OptimizePreset{}) })
	}, func() {
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
			textButton(c.Key("cancel-optimizer-settings"), tr(c, "Cancel")).OnClick(func() { p.open = false })
			primaryButton(c.Key("save-optimizer-settings"), tr(c, "Save")).OnClick(func() {
				a.state.Settings.PromptOptimizer = *d
				a.state.Settings.PromptOptimizer.Presets = slices.Clone(d.Presets)
				a.saveSettings()
				p.open = false
			})
		})
	})
}
