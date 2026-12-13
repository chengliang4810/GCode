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
	open  *ui.Signal[bool]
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
	a.optimizerPrefs.draft = a.optimizerSettings()
	resourceEditorVisibility(&a.optimizerPrefs.open).Set(true)
}

func (a *App) optimizerSettingsDialog() {
	p := &a.optimizerPrefs
	visible := resourceEditorVisibility(&p.open)
	d := &p.draft
	a.drawSettingsDialogSignal("optimizer-settings-dialog", "Prompt optimization settings", visible, 620, false, "", func() {
		a.settingsRow("Optimization model", "", func() {
			a.assistanceModelPicker("Optimization model", d.ModelID, func(id string) { d.ModelID = id })
		})
		a.settingsRow("Use recent conversation", "", func() {
			use := !d.ExcludeConversation
			a.controlSwitch(&use, tr("Use recent conversation"), false, func(v bool) { d.ExcludeConversation = !v }).Key("use-conversation")
		})
		a.settingsRow("Number of rewrites", "Each rewrite uses one model request.", func() {
			count := ui.NewSignal(d.ResultCount)
			ui.DynamicOn(count.Get, func(current int) {
				for n := 1; n <= 5; n++ {
					label := strconv.Itoa(n)
					controlNavButtonNatural(label, current == n).Key("count-" + label).Children(func() { ui.Text(label) }).OnClick(func() {
						d.ResultCount = n
						count.Set(n)
					})
				}
			})
		})
		choosing := ui.NewSignal(d.ChoosePreset)
		a.settingsRow("Choose a direction before optimizing", "", func() {
			a.controlSwitch(&d.ChoosePreset, tr("Choose a direction before optimizing"), false, func(value bool) { choosing.Set(value) }).Key("choose-direction")
		})
		count := ui.NewSignal(len(d.Presets))
		ui.Dynamic(func() {
			if !choosing.Get() {
				ui.Text(tr("Rewrite guidance"))
				designsystem.TextArea(&d.Guidance).Element.Key("rewrite-guidance").Style(style.Width(style.Fill), style.Height(84)).Label(tr("Rewrite guidance"))
				return
			}
			for i := range count.Get() {
				ui.Column().Key("direction-"+strconv.Itoa(i)).Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
					resourceText("direction-name", "Direction name", &d.Presets[i].Name)
					designsystem.TextArea(&d.Presets[i].Guidance).Element.Key("direction-guidance").Style(style.Width(style.Fill), style.Height(72)).Label(tr("Rewrite guidance"))
					textButton(tr("Remove")).Key("remove-direction-" + strconv.Itoa(i)).Style(style.AlignSelf(style.End)).OnClick(func() {
						d.Presets = slices.Delete(d.Presets, i, i+1)
						count.Set(len(d.Presets))
					})
				})
			}
			textButton(tr("Add direction")).Key("add-direction").OnClick(func() {
				d.Presets = append(d.Presets, contracts.OptimizePreset{})
				count.Set(len(d.Presets))
			})
		})
	}, func() {
		ui.Row().Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(8)).Children(func() {
			textButton(tr("Cancel")).Key("cancel-optimizer-settings").OnClick(func() { visible.Set(false) })
			primaryButton(tr("Save")).Key("save-optimizer-settings").OnClick(func() {
				a.state.Settings.PromptOptimizer = *d
				a.state.Settings.PromptOptimizer.Presets = slices.Clone(d.Presets)
				a.saveSettings()
				visible.Set(false)
			})
		})
	})
}
