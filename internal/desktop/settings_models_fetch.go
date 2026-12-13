package desktop

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/model"
	"gcode/internal/modelcatalog"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type fetchedModelRow struct {
	ID                  string
	Configured, Checked bool
	Draft               runtimeModelDraft
}

func (s *modelSettingsState) fetchVisibility() *ui.Signal[bool] {
	if s.fetchVisible == nil {
		s.fetchVisible = ui.NewSignal(false)
		s.fetchRevision = ui.NewSignal(uint64(0))
		s.fetchSelection = ui.NewSignal(uint64(0))
	}
	return s.fetchVisible
}

func (s *modelSettingsState) refreshFetch() {
	s.fetchVisibility()
	s.fetchRevision.Set(s.fetchRevision.Peek() + 1)
}

func (s *modelSettingsState) refreshFetchSelection() {
	s.fetchSelection.Set(s.fetchSelection.Peek() + 1)
}

// Open before dispatch so network latency and failures are visible in the dialog.
func (a *App) fetchProviderModels(providerID string) {
	if a.modelSettingsBusy() {
		return
	}
	a.dismissModelFetch()
	state := &a.modelsUI
	for _, config := range a.state.CustomProviders {
		if config.Provider.ID == providerID && config.ModelFetch != nil {
			state.fetchSeen = config.ModelFetch.ProviderID + config.ModelFetch.StartedAt.String()
		}
	}
	state.fetchLoading = true
	state.fetchVisibility().Set(true)
	state.refreshFetch()
	a.dispatch(contracts.Command{Kind: "provider.models.fetch", ID: providerID})
}

// Only consume a new terminal result for an explicitly opened dialog.
func (a *App) syncModelFetchDialog() {
	state := &a.modelsUI
	if !state.fetchVisibility().Peek() || a.section != "Model settings" {
		return
	}
	for _, config := range a.state.CustomProviders {
		fetch := config.ModelFetch
		if config.Provider.ID != state.inlineID || fetch == nil || fetch.State == "fetching" {
			continue
		}
		signature := fetch.ProviderID + fetch.StartedAt.String()
		if state.fetchSeen == signature {
			return
		}
		defer state.refreshFetch()
		state.fetchSeen = signature
		state.fetchLoading = false
		state.fetchError = ""
		if fetch.State != "ready" {
			state.fetchError = fetch.Error
			return
		}
		state.fetchVersion = contracts.ProviderConfigurationVersion(config.Provider, config.HasAPIKey)
		state.fetchRows = make([]fetchedModelRow, 0, len(fetch.Models))
		for _, id := range fetch.Models {
			index := slices.IndexFunc(config.Provider.Models, func(m model.Model) bool { return m.ID == id })
			m := model.Model{ID: id, ContextWindow: 200000, MaxOutput: 12800, InputTypes: []string{"text"}}
			if index >= 0 {
				m = config.Provider.Models[index]
			}
			state.fetchRows = append(state.fetchRows, fetchedModelRow{
				ID: id, Configured: index >= 0, Checked: true, Draft: draftRuntimeModel(m),
			})
		}
		a.lookupFetchedModelMetadata(config.Provider)
		return
	}
}

func (a *App) dismissModelFetch() {
	state := &a.modelsUI
	if state.fetchCancel != nil {
		state.fetchCancel()
		state.fetchCancel = nil
	}
	state.fetchRequest++
	state.fetchVisibility().Set(false)
	state.fetchLoading, state.fetchMetadataLoading = false, false
	state.fetchRows, state.fetchError, state.fetchValidation = nil, "", ""
	state.refreshFetch()
}

// Reuse the host's catalog service. One cancellable worker keeps large lists
// bounded; all draft writes are published back on the window thread.
func (a *App) lookupFetchedModelMetadata(provider model.Provider) {
	state := &a.modelsUI
	service, ok := a.service.(contracts.ModelMetadataService)
	if !ok {
		return
	}
	ids := make([]string, len(state.fetchRows))
	for i, row := range state.fetchRows {
		if !row.Configured {
			ids[i] = row.ID
		}
	}
	if !slices.ContainsFunc(ids, func(id string) bool { return id != "" }) {
		return
	}
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	state.fetchCancel, state.fetchMetadataLoading = cancel, true
	request := state.fetchRequest
	baseURL, protocol := provider.BaseURL, provider.Protocol
	a.backgroundTask(func() func() {
		defer cancel()
		results := make([]modelcatalog.Metadata, len(ids))
		errors := make([]error, len(ids))
		var workers sync.WaitGroup
		jobs := make(chan int)
		for range min(4, len(ids)) {
			workers.Go(func() {
				for i := range jobs {
					if ctx.Err() == nil && ids[i] != "" {
						results[i], errors[i] = service.LookupModelMetadata(ctx, modelcatalog.Query{ID: ids[i], BaseURL: baseURL})
					}
				}
			})
		}
		for i := range ids {
			jobs <- i
		}
		close(jobs)
		workers.Wait()
		return func() {
			current := &a.modelsUI
			if !current.fetchVisibility().Peek() || current.fetchRequest != request {
				return
			}
			current.fetchMetadataLoading, current.fetchCancel = false, nil
			defer current.refreshFetch()
			for i, result := range results {
				row := &current.fetchRows[i]
				if row.Configured {
					continue
				}
				if errors[i] != nil || !result.Found {
					continue
				}
				if result.ContextWindow > 0 {
					row.Draft.context = strconv.Itoa(result.ContextWindow)
				}
				if result.MaxOutput > 0 {
					row.Draft.output = strconv.Itoa(result.MaxOutput)
				}
				row.Draft.model.InputTypes = slices.Clone(result.InputTypes)
				row.Draft.model.ReasoningLevels = slices.Clone(result.ReasoningLevels)
				if protocol == model.Messages {
					row.Draft.model.ReasoningLevels = slices.DeleteFunc(row.Draft.model.ReasoningLevels, func(s string) bool { return s == "minimal" })
				}
			}
		}
	})
}

func (a *App) modelFetchDialog() {
	state := &a.modelsUI
	visible := state.fetchVisibility()
	ui.Watch(visible.Get, func(open, _ bool) {
		if !open && (state.fetchCancel != nil || state.fetchLoading || state.fetchRows != nil) {
			a.dismissModelFetch()
		}
	})
	a.drawSettingsDialogSignal("model-fetch-dialog", "Fetched models", visible, 1080, false, "", func() {
		ui.Dynamic(func() {
			state.fetchRevision.Get()
			// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			switch {
			case state.fetchLoading:
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("Fetching models…")).Key("fetch-models-loading").Style(style.Width(style.Fill), style.TextColor(a.palette.Muted))
			case state.fetchError != "":
				// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr(state.fetchError)).Key("fetch-models-error").Style(style.Width(style.Fill), style.TextColor(a.palette.Readable(a.palette.Danger)))
			case len(state.fetchRows) == 0:
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("The provider returned no models.")).Style(style.Width(style.Fill), style.TextColor(a.palette.Muted))
			default:
				a.modelFetchSelection()
				if state.fetchMetadataLoading {
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(tr("Loading model details…")).Key("fetch-metadata-loading").Style(style.Width(style.Fill), style.TextColor(a.palette.Muted))
				}
				for i := range state.fetchRows {
					// TODO(mygo 1.0): modelFetchRow no longer takes a context: give the key to the element it makes with .Key
					a.modelFetchRow(&state.fetchRows[i])
				}
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if state.fetchValidation != "" {
				// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(state.fetchValidation).Style(style.Width(style.Fill), style.TextColor(a.palette.Readable(a.palette.Danger)))
			}
		})
	}, func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
			selected := func() int {
				state.fetchRevision.Get()
				state.fetchSelection.Get()
				return a.selectedFetchedModelCount()
			}
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			selectedFormat := tr("%d selected")
			ui.Text(func() string { return fmt.Sprintf(selectedFormat, selected()) }).Style(style.Grow(1), style.TextColor(a.palette.Muted))
			ui.Show(func() bool { state.fetchRevision.Get(); return state.fetchError != "" }, func() {
				secondaryButton(tr("Retry")).Key("retry-fetch").OnClick(func() { a.fetchProviderModels(state.inlineID) })
			})
			textButton(tr("Cancel")).Key("cancel-fetch").OnClick(a.dismissModelFetch)
			primaryButton(tr("Save")).Key("confirm-fetch").Label(tr("Save models")).
				Disabled(func() bool {
					return selected() == 0 || state.fetchLoading || state.fetchMetadataLoading || state.fetchError != "" || a.modelSettingsBusy()
				}).
				OnClick(a.confirmFetchModels)
		})
	})
}

func (a *App) selectedFetchedModelCount() int {
	count := 0
	for _, row := range a.modelsUI.fetchRows {
		if row.Checked {
			count++
		}
	}
	return count
}

func (a *App) modelFetchSelection() {
	state := &a.modelsUI
	allChecked := func() bool {
		return len(state.fetchRows) > 0 && a.selectedFetchedModelCount() == len(state.fetchRows)
	}
	all := ui.NewSignal(allChecked())
	ui.Watch(state.fetchSelection.Get, func(_, _ uint64) { all.Set(allChecked()) })
	designsystem.CheckboxSignal(all, tr("Select all models")).Key("fetched-select-all").OnChange(func() {
		for i := range state.fetchRows {
			state.fetchRows[i].Checked = all.Peek()
		}
		state.refreshFetchSelection()
	})
}

func (a *App) modelFetchRow(row *fetchedModelRow) {
	state := &a.modelsUI
	disabled := state.fetchMetadataLoading || a.modelSettingsBusy()
	ui.Row().Key("fetched-row:"+row.ID).Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12), style.Padding(8, 0), style.BorderColor(a.palette.Border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		checked := ui.NewSignal(row.Checked)
		ui.Watch(state.fetchSelection.Get, func(_, _ uint64) { checked.Set(row.Checked) })
		designsystem.CheckboxSignal(checked, "").Key("fetched-model-" + row.ID).Label(row.ID).Style(style.NoShrink(true)).
			OnChange(func() { row.Checked = checked.Peek(); state.refreshFetchSelection() })
		ui.Text(row.ID).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
		ui.Text(tr("Context")).Style(style.NoShrink(true), style.TextColor(a.palette.Muted), style.FontSize(design.TextSize(design.TextBase)))
		designsystem.TextInput(&row.Draft.context).Element.Key("fetched-context-"+row.ID).Style(style.Width(136), style.NoShrink(true)).
			Label(fmt.Sprintf(tr("Context window for %s"), row.ID)).Disabled(disabled)
		image := slices.Contains(row.Draft.model.InputTypes, "image")
		designsystem.CheckboxOption(&image, tr("Image")).Key("fetched-input-" + row.ID + ":image").Style(style.NoShrink(true)).
			Label(fmt.Sprintf(tr("%s input for %s"), tr("Image"), row.ID)).Disabled(disabled).OnChange(func() {
			row.Draft.model.InputTypes = modelMetadataSelection(row.Draft.model.InputTypes, "image", image, []string{"text", "image", "audio", "video", "pdf"})
		})
	})
}

func (a *App) confirmFetchModels() {
	state := &a.modelsUI
	defer state.refreshFetch()
	if state.fetchLoading || state.fetchMetadataLoading || state.fetchError != "" || a.modelSettingsBusy() {
		return
	}
	for _, config := range a.state.CustomProviders {
		if config.Provider.ID != state.inlineID {
			continue
		}
		if state.fetchVersion != contracts.ProviderConfigurationVersion(config.Provider, config.HasAPIKey) {
			state.fetchValidation = a.t("The model changed; reopen the editor.")
			return
		}
		provider := model.CloneProvider(config.Provider)
		for _, row := range state.fetchRows {
			if !row.Checked {
				continue
			}
			contextWindow, contextErr := parseTokenLimit(row.Draft.context)
			output, outputErr := parseTokenLimit(row.Draft.output)
			if contextErr != "" || outputErr != "" {
				state.fetchValidation = row.ID + ": " + a.t("Token limits must be nonnegative integers")
				return
			}
			m := row.Draft.model
			m.ContextWindow, m.MaxOutput = contextWindow, output
			index := slices.IndexFunc(provider.Models, func(saved model.Model) bool { return saved.ID == row.ID })
			if index >= 0 {
				// Only the two exposed fields change on an existing model.
				provider.Models[index].ContextWindow = contextWindow
				inputs := append([]string{"text"}, provider.Models[index].InputTypes...)
				provider.Models[index].InputTypes = modelMetadataSelection(inputs, "image", slices.Contains(m.InputTypes, "image"), []string{"text", "image", "audio", "video", "pdf"})
			} else {
				provider.Models = append(provider.Models, m)
			}
		}
		// Keep the draft open on synchronous validation/queue failure.
		if a.submitProviderSettings(provider, state.fetchVersion) {
			a.dismissModelFetch()
		} else {
			state.fetchValidation = state.inlineError
		}
		return
	}
	state.fetchError = a.t("The provider no longer exists.")
}
