package desktop

import (
	"context"
	"strconv"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

type promptPrediction struct {
	turn      string
	cancel    context.CancelFunc
	choices   []string
	dismissed bool
}

func (a *App) clearPrediction(id string) {
	if current := a.predictions[id]; current != nil {
		if current.cancel != nil {
			current.cancel()
		}
		delete(a.predictions, id)
	}
}

func (a *App) observePromptPrediction(event contracts.Event) {
	id := event.SessionID
	switch event.Kind {
	case "run.started", "session.deleted":
		a.clearPrediction(id)
	case "run.finished":
		if !a.state.Settings.General.PromptPrediction || !a.sessionScopeContains(id) || (id != a.sessionID && a.sideComposers[id] == nil) {
			return
		}
		if prev := a.predictions[id]; prev != nil && prev.turn == event.RunID {
			return
		}
		a.clearPrediction(id)
		service, ok := a.service.(contracts.PromptAssistanceService)
		if !ok || event.RunID == "" {
			return
		}
		ctx, cancel := context.WithCancel(a.ctx)
		state := &promptPrediction{turn: event.RunID, cancel: cancel}
		if a.predictions == nil {
			a.predictions = make(map[string]*promptPrediction)
		}
		a.predictions[id] = state
		in := contracts.PromptAssistanceRequest{Kind: contracts.PredictNextPrompt, SessionID: id, TurnID: event.RunID}
		a.backgroundTask(func() func() {
			defer cancel()
			response, err := service.AssistPrompt(ctx, in, nil)
			return func() {
				if a.predictions[id] != state {
					return
				}
				state.cancel = nil
				if err == nil && a.state.Settings.General.PromptPrediction {
					state.choices = response.Suggestions
				}
			}
		})
	}
}

func (a *composerController) hasStagedContent() bool {
	if a.side != nil {
		return len(a.side.Attachments) > 0 || a.side.Importing > 0
	}
	return len(a.attachments) > 0 || len(a.annotations) > 0 || a.attachmentImports[a.attachmentScope()] > 0
}

func (a *App) inlinePrediction(p composerSurfaceProps) string {
	if p.controls == nil || p.controls.side != nil && a.sideComposers[p.controls.sessionID] != p.controls.side {
		return ""
	}
	state := a.predictions[p.controls.sessionID]
	if state == nil || !a.state.Settings.General.PromptPrediction || p.running {
		return ""
	}
	if *p.draft != "" || p.controls.hasStagedContent() || p.controls.prompt.state.Composing {
		state.dismissed = true
	}
	if state.dismissed || len(state.choices) == 0 {
		return ""
	}
	return state.choices[0]
}

func (a *App) predictionBubbles(c *ui.Context, p composerSurfaceProps) {
	state := a.predictions[p.controls.sessionID]
	if state == nil || !a.state.Settings.General.PromptPrediction || p.running {
		return
	}
	if state.cancel != nil {
		ui.Spinner(c.Key("predicting-next-message")).Label(tr(c, "Predicting the next message")).AlignSelf(ui.Start)
	}
	if len(state.choices) < 2 || p.controls.hasStagedContent() {
		return
	}
	ui.Column(c.Key("prompt-suggestions")).FillWidth().Gap(4).Children(func() {
		for i, suggestion := range state.choices[1:] {
			textButton(c.Key("suggestion-"+strconv.Itoa(i+2)), suggestion).AlignSelf(ui.Start).MaxWidth(max(120, p.widthHint-16)).
				Tooltip(tr(c, "Send this suggestion")).Disabled(p.sendBlockReason != "" || p.sending).OnClick(func() {
				draft := *p.draft
				if p.onSend(suggestion) {
					*p.draft = draft
					if p.controls.side == nil && draft != "" {
						a.drafts[p.controls.sessionID] = draft
						a.saveMessageDraft(p.controls.sessionID, draft)
					}
					a.clearPrediction(p.controls.sessionID)
				}
			})
		}
	})
}

func (a *App) predictionSettings(c *ui.Context) {
	g := &a.state.Settings.General
	a.settingsCard(c, func() {
		a.settingsRow(c, "Input prediction", "Suggest follow-ups after a reply. If a model fails, up to three configured models can be tried.", func() {
			a.settingsToggle(c, "Input prediction", &g.PromptPrediction, func() {
				if !g.PromptPrediction {
					for id := range a.predictions {
						a.clearPrediction(id)
					}
				}
			})
		})
		if !g.PromptPrediction {
			return
		}
		line(c)
		a.settingsRow(c, "Prediction model", "", func() {
			a.assistanceModelPicker(c, "Prediction model", g.PredictionModel.ModelID, func(id string) {
				g.PredictionModel = contracts.ModelSelection{ModelID: id}
				a.saveSettings()
			})
		})
		for _, m := range a.state.Models {
			if m.ID != g.PredictionModel.ModelID || len(m.ReasoningLevels) == 0 {
				continue
			}
			opts := []settingOption{{"", "Lowest available"}}
			for _, lvl := range m.ReasoningLevels {
				opts = append(opts, settingOption{lvl, lvl})
			}
			line(c)
			a.settingsRow(c, "Prediction reasoning", "", func() { a.settingsChoice(c, "Prediction reasoning", &g.PredictionModel.Reasoning, opts, nil) })
			break
		}
	})
}

func (a *App) assistanceModelPicker(c *ui.Context, label, value string, save func(string)) {
	a.renderSettingsModelPicker(c, value, 200, settingsModelPicker{
		label: tr(c, label), providers: a.state.Providers, models: a.state.Models,
		choices: []settingOption{{"", "Current conversation model"}}, selectID: save,
	})
}
