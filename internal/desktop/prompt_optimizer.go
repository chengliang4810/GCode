package desktop

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

type rewriteCandidate struct {
	text, failure string
	done          bool
}

type promptRewrite struct {
	sessionID         string
	epoch             uint64
	side              *sideComposerState
	original          string
	conversation      string
	model             contracts.ModelSelection
	settings          contracts.PromptOptimizerSettings
	choosing, open    bool
	selected, pending int
	candidates        []rewriteCandidate
	cancel            context.CancelFunc
}

func (a *App) cancelRewrite() {
	if a.rewrite != nil && a.rewrite.cancel != nil {
		a.rewrite.cancel()
	}
	a.rewrite = nil
}

func (a *App) rewriteDraft(s *promptRewrite) *string {
	if s.side != nil {
		if a.sideComposers[s.sessionID] == s.side {
			return &s.side.Draft
		}
		return nil
	}
	if a.sessionID != s.sessionID || a.draftEpoch != s.epoch {
		return nil
	}
	return &a.draft
}

func (a *App) startRewrite(p composerSurfaceProps) {
	if a.rewrite != nil {
		return
	}
	if strings.TrimSpace(*p.draft) == "" {
		a.notification(toastInfo, a.t("Write a draft before optimizing it."))
		return
	}
	settings := a.optimizerSettings()
	s := &promptRewrite{sessionID: p.controls.sessionID, epoch: a.draftEpoch, side: p.controls.side, original: *p.draft,
		model: contracts.ModelSelection{ModelID: p.controls.modelID, Reasoning: p.controls.reasoning}, settings: settings}
	if !settings.ExcludeConversation {
		s.conversation = contracts.RewriteConversation(a.state.Messages[s.sessionID])
	}
	a.rewrite = s
	if settings.ChoosePreset {
		s.settings.Presets = slices.DeleteFunc(s.settings.Presets, func(v contracts.OptimizePreset) bool {
			return strings.TrimSpace(v.Name) == "" || strings.TrimSpace(v.Guidance) == ""
		})
		if len(s.settings.Presets) == 0 {
			a.notification(toastInfo, a.t("Add an optimization direction in settings."))
			a.cancelRewrite()
			return
		}
		s.choosing, s.open = true, true
		return
	}
	a.generateRewrites(s, settings.Guidance)
}

func (a *App) generateRewrites(s *promptRewrite, guidance string) {
	service, ok := a.service.(contracts.PromptAssistanceService)
	if !ok {
		a.notification(toastError, a.t("Prompt assistance is unavailable."))
		a.cancelRewrite()
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	s.cancel = cancel
	count := s.settings.Count()
	s.choosing, s.open, s.pending, s.selected = false, count > 1, count, -1
	s.candidates = make([]rewriteCandidate, count)
	input := contracts.PromptAssistanceRequest{Kind: contracts.OptimizeDraft, SessionID: s.sessionID, Model: s.model, Draft: s.original, Guidance: guidance, Conversation: s.conversation}
	window := a.win
	for index := range count {
		a.backgroundTask(func() func() {
			var stream func(string) error
			if count > 1 && window != nil {
				var updated time.Time
				stream = func(value string) error {
					if ctx.Err() != nil {
						return ctx.Err()
					}
					if time.Since(updated) >= 60*time.Millisecond {
						updated = time.Now()
						window.Update(func() {
							if a.rewrite == s && !s.candidates[index].done {
								s.candidates[index].text = value
							}
						})
					}
					return nil
				}
			}
			out, err := service.AssistPrompt(ctx, input, stream)
			return func() {
				if a.rewrite != s {
					return
				}
				if a.rewriteDraft(s) == nil {
					a.cancelRewrite()
					return
				}
				candidate := &s.candidates[index]
				candidate.done = true
				candidate.text = out.Text
				if err != nil {
					candidate.failure = err.Error()
				}
				s.pending--
				if s.pending != 0 {
					return
				}
				s.cancel()
				s.cancel = nil
				if s.selected < 0 {
					s.selected = slices.IndexFunc(s.candidates, func(v rewriteCandidate) bool { return v.failure == "" && v.text != "" })
				}
				if s.selected < 0 {
					a.notification(toastError, a.t("Could not optimize the draft.")+" "+s.candidates[0].failure)
					a.cancelRewrite()
				} else if count == 1 && *a.rewriteDraft(s) == s.original {
					a.applyRewrite(s)
				} else {
					s.open = true
				}
			}
		})
	}
}

func (a *App) applyRewrite(s *promptRewrite) {
	draft := a.rewriteDraft(s)
	if draft != nil && s.selected >= 0 {
		candidate := s.candidates[s.selected]
		if !candidate.done || candidate.failure != "" || candidate.text == "" {
			return
		}
		*draft = candidate.text
		if s.side != nil {
			s.side.FocusPending = true
		} else {
			a.focusComposer = true
			a.saveMessageDraft(s.sessionID, *draft)
		}
	}
	a.cancelRewrite()
}

func (a *App) optimizeButton(c *ui.Context, p composerSurfaceProps) {
	if _, ok := a.service.(contracts.PromptAssistanceService); !ok {
		return
	}
	s := a.rewrite
	active := s != nil && s.side == p.controls.side && s.sessionID == p.controls.sessionID
	label := "Optimize prompt"
	glyph := "magic-stick-3"
	if active {
		label, glyph = "Cancel optimization", "close"
	}
	button := iconButton(c.Key(p.keyPrefix+"optimize-prompt"), glyph, tr(c, label)).Disabled(s != nil && !active)
	button.OnClick(func() {
		if active {
			a.cancelRewrite()
		} else {
			a.startRewrite(p)
		}
	}).
		ContextMenu(func(menu *ui.Menu) {
			if menu.Item(tr(c, "Prompt optimization settings")).Chosen() {
				a.showOptimizerSettings()
			}
		})
}

func (a *App) rewriteDialog(c *ui.Context) {
	s := a.rewrite
	if s == nil || !s.open {
		return
	}
	title := "Choose a rewrite"
	if s.choosing {
		title = "Choose an optimization direction"
	}
	a.settingsDialogWithFooter(c, "prompt-rewrite-dialog", title, &s.open, 680, func() {
		if s.choosing {
			for i, preset := range s.settings.Presets {
				controlNavButtonNatural(c.Key("preset-"+strconv.Itoa(i)), preset.Name, s.selected == i).FillWidth().Children(func() {
					ui.Text(c, preset.Name).Wrap()
				}).OnClick(func() { s.selected = i })
			}
			ui.Text(c, s.settings.Presets[s.selected].Guidance).FillWidth().Wrap().TextColor(a.palette.Muted)
			return
		}
		if draft := a.rewriteDraft(s); draft != nil && *draft != s.original {
			ui.Text(c, tr(c, "Your draft changed. Choose a rewrite to replace it.")).FillWidth().Wrap()
		}
		for i, item := range s.candidates {
			label := fmt.Sprintf(a.t("Rewrite %d"), i+1)
			controlNavButtonNatural(c.Key("rewrite-"+strconv.Itoa(i)), label, s.selected == i).FillWidth().Disabled(!item.done || item.failure != "" || item.text == "").Children(func() {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Text(c, label)
					if !item.done && item.text == "" {
						ui.Spinner(c).Label(tr(c, "Generating a rewrite"))
					}
					if item.failure != "" {
						ui.Text(c, item.failure).FillWidth().Wrap()
					} else if item.text != "" {
						ui.Text(c, contracts.DisplayPrompt(item.text)).FillWidth().Wrap()
					}
				})
			}).OnClick(func() { s.selected = i })
		}
	}, func() {
		ui.Row(c).FillWidth().Wrap().Gap(8).Children(func() {
			textButton(c.Key("configure-optimizer"), tr(c, "Settings")).OnClick(a.showOptimizerSettings)
			ui.Spacer(c).Grow(1)
			textButton(c.Key("cancel-optimization"), tr(c, "Cancel")).OnClick(a.cancelRewrite)
			if s.choosing {
				primaryButton(c.Key("generate-rewrites"), tr(c, "Optimize prompt")).OnClick(func() { a.generateRewrites(s, s.settings.Presets[s.selected].Guidance) })
			} else {
				primaryButton(c.Key("use-rewrite"), tr(c, "Use this rewrite")).Disabled(s.selected < 0).OnClick(func() { a.applyRewrite(s) })
			}
		})
	})
	if a.rewrite == s && !s.open && (s.choosing || len(s.candidates) > 1 || s.pending == 0) {
		a.cancelRewrite()
	}
}
