package desktop

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/model"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (state *modelSettingsState) metadataVisibility() *ui.Signal[bool] {
	if state.metadataVisible == nil {
		state.metadataVisible = ui.NewSignal(false)
	}
	return state.metadataVisible
}

func (state *modelSettingsState) metadataUpdates() *ui.Signal[uint64] {
	if state.metadataRevision == nil {
		state.metadataRevision = ui.NewSignal(uint64(0))
	}
	return state.metadataRevision
}

func (state *modelSettingsState) refreshMetadata() {
	revision := state.metadataUpdates()
	revision.Set(revision.Peek() + 1)
}

func (a *App) modelMetadataFields() {
	state := &a.modelsUI
	draft := &state.draft
	revision := state.metadataUpdates()
	inputField := func(key, label string, value *string, change func()) {
		a.modelMetadataField(label, func() {
			content := ui.NewSignal(*value)
			ui.Watch(revision.Get, func(_, _ uint64) { content.Set(*value) })
			input := designsystem.TextInputSignal(content).OnChange(func() {
				*value = content.Peek()
				change()
			})
			if key == "id" {
				input.Placeholder(tr(label))
			}
			input.Element.Key(key).Style(style.Width(style.Fill), style.MinWidth(0)).Label(tr(label))
		})
	}
	option := func(key, title, label string, selected func() bool, change func(bool)) ui.Element {
		checked := ui.NewSignal(selected())
		ui.Watch(revision.Get, func(_, _ uint64) { checked.Set(selected()) })
		return designsystem.CheckboxOptionSignal(checked, title).Key(key).Label(label).
			OnChange(func() {
				change(checked.Peek())
				a.cancelModelMetadataLookup()
			})
	}
	type field struct {
		key, label string
		value      *string
	}
	pair := func(first, second field) {
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(16)).Children(func() {
			for _, f := range [...]field{first, second} {
				ui.Column().Style(style.Basis(260), style.Grow(1), style.MinWidth(0)).Children(func() {
					inputField(f.key, f.label, f.value, a.cancelModelMetadataLookup)
				})
			}
		})
	}
	ui.Column().Key("model-metadata-fields").Style(style.Width(style.Fill), style.Gap(16)).Children(func() {
		inputField("id", "Model ID", &draft.model.ID, a.lookupModelMetadata)
		pair(field{"context", "Context window", &draft.context}, field{"output", "Maximum output Token", &draft.output})
		pair(field{"input-price", "Input price per million tokens", &draft.inputPrice}, field{"output-price", "Output price per million tokens", &draft.outputPrice})
		a.modelMetadataField("Input types", func() {
			ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8)).Children(func() {
				for _, item := range []struct{ id, label string }{
					{"text", "Text"}, {"image", "Image"}, {"audio", "Audio"}, {"video", "Video"}, {"pdf", "PDF"},
				} {
					option("model-input:"+item.id, tr(item.label), tr(item.label),
						func() bool { return item.id == "text" || slices.Contains(draft.model.InputTypes, item.id) },
						func(checked bool) {
							draft.model.InputTypes = modelMetadataSelection(draft.model.InputTypes, item.id, checked, []string{"text", "image", "audio", "video", "pdf"})
						}).Disabled(item.id == "text")
				}
			})
		})
		a.modelMetadataField("Reasoning levels", func() {
			ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8)).Children(func() {
				for _, level := range configurableReasoningLevels {
					label := model.ReasoningLabel(level)
					option("model-reasoning:"+level, tr(label), fmt.Sprintf(a.t("Model reasoning %s"), label),
						func() bool { return slices.Contains(draft.model.ReasoningLevels, level) },
						func(checked bool) {
							draft.model.ReasoningLevels = modelMetadataSelection(draft.model.ReasoningLevels, level, checked, configurableReasoningLevels)
						})
				}
			})
		})
		ui.Show(func() bool {
			revision.Get()
			return a.state.ModelCatalog.State == contracts.CatalogLoading
		}, func() {
			ui.Text(tr("Loading model details…")).Key("model-metadata-loading").Style(style.Width(style.Fill), style.TextColor(a.palette.Muted))
		})
	})
}

func (a *App) modelMetadataField(label string, draw func()) {
	ui.Column().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		ui.Text(tr(label)).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
		draw()
	})
}

func modelMetadataSelection(current []string, id string, enabled bool, order []string) []string {
	result := []string{}
	for _, candidate := range order {
		if (candidate == id && enabled) || (candidate != id && slices.Contains(current, candidate)) {
			result = append(result, candidate)
		}
	}
	return result
}

func (a *App) cancelModelMetadataLookup() {
	draft := &a.modelsUI.draft
	if draft.lookupCancel != nil {
		draft.lookupCancel()
		draft.lookupCancel = nil
	}
	draft.lookup++
	draft.loading = false
	a.modelsUI.refreshMetadata()
}

func (a *App) lookupModelMetadata() {
	a.cancelModelMetadataLookup()
	draft := &a.modelsUI.draft
	if strings.TrimSpace(draft.model.ID) == "" {
		return
	}
	service, ok := a.service.(contracts.ModelMetadataService)
	if !ok {
		return
	}
	query := contracts.ModelQuery{ID: strings.TrimSpace(draft.model.ID)}
	var protocol model.Protocol
	for _, config := range a.state.CustomProviders {
		if config.Provider.ID == a.modelsUI.providerID {
			query.BaseURL, protocol = config.Provider.BaseURL, config.Provider.Protocol
		}
	}
	revision, key := draft.lookup, draft.key
	draft.loading = true
	window := a.win
	ctx, cancel := context.WithCancel(a.ctx)
	draft.lookupCancel = cancel
	a.modelsUI.refreshMetadata()
	a.backgroundTask(func() func() {
		defer cancel()
		if window != nil {
			timer := time.NewTimer(250 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return func() {}
			case <-timer.C:
			}
		}
		if ctx.Err() != nil {
			return func() {}
		}
		result, err := service.LookupModelMetadata(ctx, query)
		return func() {
			current := &a.modelsUI.draft
			if !a.modelsUI.metadataVisibility().Peek() || current.key != key || current.lookup != revision {
				return
			}
			current.loading = false
			current.lookupCancel = nil
			defer a.modelsUI.refreshMetadata()
			if err == nil && result.Found {
				if result.ContextWindow > 0 {
					current.context = strconv.Itoa(result.ContextWindow)
				}
				if result.MaxOutput > 0 {
					current.output = strconv.Itoa(result.MaxOutput)
				}
				current.model.InputTypes = slices.Clone(result.InputTypes)
				current.model.ReasoningLevels = slices.Clone(result.ReasoningLevels)
				if protocol == model.Messages {
					current.model.ReasoningLevels = slices.DeleteFunc(current.model.ReasoningLevels, func(s string) bool { return s == "minimal" })
				}
			}
		}
	})
}
