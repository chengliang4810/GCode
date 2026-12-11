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
	state.fetchDialogOpen, state.fetchLoading = true, true
	a.dispatch(contracts.Command{Kind: "provider.models.fetch", ID: providerID})
}

// Only consume a new terminal result for an explicitly opened dialog.
func (a *App) syncModelFetchDialog() {
	state := &a.modelsUI
	if !state.fetchDialogOpen || a.section != "Model settings" {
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
		state.fetchSeen = signature
		state.fetchLoading = false
		state.fetchError = ""
		if fetch.State != "ready" {
			state.fetchError = fetch.Error
			return
		}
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
	state.fetchDialogOpen, state.fetchLoading, state.fetchMetadataLoading = false, false, false
	state.fetchRows, state.fetchError, state.fetchValidation = nil, "", ""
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
			if !current.fetchDialogOpen || current.fetchRequest != request {
				return
			}
			current.fetchMetadataLoading, current.fetchCancel = false, nil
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
	if !state.fetchDialogOpen {
		if state.fetchCancel != nil || state.fetchLoading || state.fetchRows != nil {
			a.dismissModelFetch()
		}
		return
	}
	a.settingsDialogWithFooter("model-fetch-dialog", "Fetched models", &state.fetchDialogOpen, 1080, func() {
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
	}, func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
			selected := a.selectedFetchedModelCount()
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Textf(tr("%d selected"), selected).Style(style.Grow(1), style.TextColor(a.palette.Muted))
			if state.fetchError != "" {
				// TODO(mygo 1.0): secondaryButton no longer takes a context: give the key to the element it makes with .Key
				secondaryButton(tr("Retry")).OnClick(func() { a.fetchProviderModels(state.inlineID) })
			}
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Cancel")).OnClick(a.dismissModelFetch)
			// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
			primaryButton(tr("Save")).Label(tr("Save models")).
				Disabled(selected == 0 || state.fetchLoading || state.fetchMetadataLoading || state.fetchError != "" || a.modelSettingsBusy()).
				OnClick(a.confirmFetchModels)
		})
	})
	// Escape, backdrop and the shared close button also cancel pending metadata.
	if !state.fetchDialogOpen {
		a.dismissModelFetch()
	}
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
	c := ui.Current()
	state := &a.modelsUI
	all := len(state.fetchRows) > 0
	for _, row := range state.fetchRows {
		all = all && row.Checked
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	designsystem.Checkbox(c.Key("fetched-select-all"), &all, tr("Select all models")).OnClick(func() {
		for i := range state.fetchRows {
			state.fetchRows[i].Checked = all
		}
	})
}

func (a *App) modelFetchRow(row *fetchedModelRow) {
	c := ui.Current()
	disabled := a.modelsUI.fetchMetadataLoading || a.modelSettingsBusy()
	// TODO(mygo 1.0): .BorderColor(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12), style.Padding(8, 0), style.BorderColor(a.palette.Border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		designsystem.Checkbox(c.Key("fetched-model-"+row.ID), &row.Checked, "").Label(row.ID).Shrink(0)
		ui.Text(row.ID).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("Context")).Style(style.NoShrink(true), style.TextColor(a.palette.Muted), style.FontSize(design.TextSize(design.TextBase)))
		designsystem.TextInput(c.Key("fetched-context-"+row.ID), &row.Draft.context).Width(136).Shrink(0).
			Label(fmt.Sprintf(tr("Context window for %s"), row.ID)).Disabled(disabled)
		image := slices.Contains(row.Draft.model.InputTypes, "image")
		designsystem.CheckboxOption(c.Key("fetched-input-"+row.ID+":image"), &image, tr("Image")).Shrink(0).
			Label(fmt.Sprintf(tr("%s input for %s"), tr("Image"), row.ID)).Disabled(disabled).OnClick(func() {
			row.Draft.model.InputTypes = modelMetadataSelection(row.Draft.model.InputTypes, "image", image, []string{"text", "image", "audio", "video", "pdf"})
		})
	})
}

func (a *App) confirmFetchModels() {
	state := &a.modelsUI
	if state.fetchLoading || state.fetchMetadataLoading || state.fetchError != "" || a.modelSettingsBusy() {
		return
	}
	for _, config := range a.state.CustomProviders {
		if config.Provider.ID != state.inlineID {
			continue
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
		if a.submitProviderSettings(provider) {
			a.dismissModelFetch()
		} else {
			state.fetchValidation = state.inlineError
		}
		return
	}
	state.fetchError = a.t("The provider no longer exists.")
}
