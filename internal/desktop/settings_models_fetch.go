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
		s.fetchValidation = ui.NewSignal("")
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

func (a *App) modelFetchSource(id string) *contracts.ProviderConfiguration {
	if a.providerRequestBlocked(id) || a.modelsUI.fetchLoading {
		return nil
	}
	for i := range a.state.CustomProviders {
		config := &a.state.CustomProviders[i]
		if config.Provider.ID != id {
			continue
		}
		if !config.CanFetchModels() {
			return nil
		}
		return config
	}
	return nil
}

func (a *App) fetchProviderModels(providerID string) {
	config := a.modelFetchSource(providerID)
	if config == nil {
		return
	}
	a.dismissModelFetch()
	state := &a.modelsUI
	if fetch := config.ModelFetch; fetch != nil {
		state.fetchSeen = fetch.ProviderID + fetch.StartedAt.String()
	}
	state.fetchVersion = contracts.ProviderConfigurationVersion(config.Provider, config.HasAPIKey)
	state.fetchLoading = true
	state.fetchVisibility().Set(true)
	state.refreshFetch()
	a.dispatch(contracts.FetchProviderModels{ID: providerID})
}

// Only consume a new terminal result for an explicitly opened dialog.
func (a *App) syncModelFetchDialog() {
	state := &a.modelsUI
	if !state.fetchVisibility().Peek() || !state.fetchLoading || a.section != "Model settings" {
		return
	}
	for _, config := range a.state.CustomProviders {
		fetch := config.ModelFetch
		if config.Provider.ID != state.inlineID {
			continue
		}
		if state.fetchVersion != contracts.ProviderConfigurationVersion(config.Provider, config.HasAPIKey) {
			a.dismissModelFetch()
			return
		}
		if fetch == nil || fetch.State == "fetching" {
			return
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
		state.fetchProviderID = config.Provider.ID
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
	a.dismissModelFetch()
}

func (a *App) dismissModelFetch() {
	state := &a.modelsUI
	if state.fetchPendingID != "" {
		return
	}
	if state.fetchCancel != nil {
		state.fetchCancel()
		state.fetchCancel = nil
	}
	state.fetchRequest++
	state.fetchSeen, state.fetchProviderID = "", ""
	state.fetchVisibility().Set(false)
	state.fetchLoading, state.fetchMetadataLoading = false, false
	state.fetchRows, state.fetchError = nil, ""
	state.fetchValidation.Set("")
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
		results := make([]contracts.ModelMetadata, len(ids))
		errors := make([]error, len(ids))
		var workers sync.WaitGroup
		jobs := make(chan int)
		for range min(4, len(ids)) {
			workers.Go(func() {
				for i := range jobs {
					if ctx.Err() == nil && ids[i] != "" {
						results[i], errors[i] = service.LookupModelMetadata(ctx, contracts.ModelQuery{ID: ids[i], BaseURL: baseURL})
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
	busy := func() bool {
		state.providerUpdates().Get()
		return state.fetchPendingID != ""
	}
	ui.Watch(visible.Get, func(open, _ bool) {
		if !open && (state.fetchCancel != nil || state.fetchLoading || state.fetchRows != nil) {
			a.dismissModelFetch()
		}
	})
	a.drawSettingsDialogContent("model-fetch-dialog", func() string { return tr("Fetched models") }, visible, 1080, busy, state.fetchValidation.Get, func() {
		ui.Dynamic(func() {
			state.fetchRevision.Get()
			switch {
			case state.fetchLoading:
				ui.Text(tr("Fetching models…")).Key("fetch-models-loading").Style(style.Width(style.Fill), style.TextColor(a.palette.Muted))
			case state.fetchError != "":
				ui.Text(tr(state.fetchError)).Key("fetch-models-error").Style(style.Width(style.Fill), style.TextColor(a.palette.Readable(a.palette.Danger)))
			case len(state.fetchRows) == 0:
				ui.Text(tr("The provider returned no models.")).Style(style.Width(style.Fill), style.TextColor(a.palette.Muted))
			default:
				a.modelFetchSelection()
				if state.fetchMetadataLoading {
					ui.Text(tr("Loading model details…")).Key("fetch-metadata-loading").Style(style.Width(style.Fill), style.TextColor(a.palette.Muted))
				}
				for i := range state.fetchRows {
					a.modelFetchRow(&state.fetchRows[i])
				}
			}
		})
	}, func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
			selected := func() int {
				state.fetchRevision.Get()
				state.fetchSelection.Get()
				return a.selectedFetchedModelCount()
			}
			selectedFormat := tr("%d selected")
			ui.Text(func() string { return fmt.Sprintf(selectedFormat, selected()) }).Style(style.Grow(1), style.TextColor(a.palette.Muted))
			ui.Show(func() bool { state.fetchRevision.Get(); return state.fetchError != "" }, func() {
				secondaryButton(tr("Retry")).Key("retry-fetch").
					Disabled(func() bool { return a.modelFetchSource(state.inlineID) == nil }).
					OnClick(func() { a.fetchProviderModels(state.inlineID) })
			})
			textButton(tr("Cancel")).Key("cancel-fetch").OnClick(a.dismissModelFetch)
			primaryButton(tr("Save")).Key("confirm-fetch").Label(tr("Save models")).
				Disabled(func() bool {
					state.providerUpdates().Get()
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
	if !state.fetchVisibility().Peek() || state.fetchLoading || state.fetchMetadataLoading || state.fetchError != "" || a.modelSettingsBusy() || a.selectedFetchedModelCount() == 0 {
		return
	}
	for _, config := range a.state.CustomProviders {
		if config.Provider.ID != state.fetchProviderID {
			continue
		}
		if state.fetchVersion != contracts.ProviderConfigurationVersion(config.Provider, config.HasAPIKey) {
			state.fetchValidation.Set(a.t("The model changed; reopen the editor."))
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
				state.fetchValidation.Set(row.ID + ": " + a.t("Token limits must be nonnegative integers"))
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
		a.saveFetchedModels(provider)
		return
	}
	state.fetchValidation.Set(a.t("The provider no longer exists."))
}

func (a *App) saveFetchedModels(provider model.Provider) {
	state := &a.modelsUI
	provider.APIKey = ""
	command := contracts.SaveProvider{
		ID: contracts.NewID("fetch-save"), Version: state.fetchVersion,
		Provider: &contracts.ProviderInput{Provider: provider, PreserveKey: true},
	}
	if err := command.Validate(); err != nil {
		state.fetchValidation.Set(a.serviceError(err))
		return
	}
	state.fetchPendingID = command.ID
	state.fetchValidation.Set("")
	state.refreshProviders()
	a.dispatchWithResult(command, func(err error) bool {
		if state.fetchPendingID != command.ID {
			return true
		}
		state.fetchPendingID = ""
		state.refreshProviders()
		if err != nil {
			state.fetchValidation.Set(a.serviceError(err))
		} else {
			a.dismissModelFetch()
		}
		return true
	})
}
