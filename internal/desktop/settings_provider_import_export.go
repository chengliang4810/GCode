package desktop

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	"gcode/internal/model"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// A provider configuration travels as one JSON object: the exported provider
// itself. Importing it always mints a new provider ID, so a file can be
// imported twice without overwriting the configuration it came from.
const providerJSONSample = `{
  "name": "Example provider",
  "protocol": "openai-chat",
  "baseUrl": "https://api.example.com/v1",
  "apiKey": "",
  "models": [
    { "id": "example-model" }
  ]
}`

// The exported JSON is a small text file; refuse absurd imports instead of
// copying an unbounded document into the dialog.
const providerJSONMaxBytes = 1 << 20

type providerImportState struct {
	open      bool
	dialog    providerJSONDialogState
	text      string
	id        string
	pendingID string
	errorText string
	loading   bool
}

type providerExportState struct {
	open       bool
	dialog     providerJSONDialogState
	providerID string
	json       string
	errorText  string
	loading    bool
	request    uint64
}

type providerJSONDialogState struct {
	visible  *ui.Signal[bool]
	revision *ui.Signal[uint64]
}

func (s *providerJSONDialogState) visibility(open bool) *ui.Signal[bool] {
	if s.visible == nil {
		s.visible = ui.NewSignal(open)
		s.revision = ui.NewSignal(uint64(0))
	}
	return s.visible
}

func (s *providerJSONDialogState) update() {
	if s.revision != nil {
		s.revision.Set(s.revision.Peek() + 1)
	}
}

func (a *App) openProviderImport() {
	dialog := a.providerImport.dialog
	a.providerImport = providerImportState{
		open: true, dialog: dialog,
		id:   "provider-" + rand.Text(),
		text: providerJSONSample,
	}
	a.providerImport.dialog.visibility(true).Set(true)
	a.providerImport.dialog.update()
}

func (a *App) dismissProviderImport() {
	dialog := a.providerImport.dialog
	a.providerImport = providerImportState{dialog: dialog}
	a.providerImport.dialog.visibility(false).Set(false)
	a.providerImport.dialog.update()
}

// command validates the pasted JSON as a provider configuration. The ID in the
// document is ignored: the import owns the new identity.
func (s *providerImportState) command() (contracts.SaveProvider, error) {
	var provider model.Provider
	if err := decodeSettingsImport(s.text, &provider); err != nil {
		return contracts.SaveProvider{}, err
	}
	provider = model.CloneProvider(provider)
	provider.ID = s.id
	provider.Name = strings.TrimSpace(provider.Name)
	provider.BaseURL = strings.TrimSpace(provider.BaseURL)
	provider.APIKey = strings.TrimSpace(provider.APIKey)
	if provider.Protocol == "" {
		provider.Protocol = model.Chat
	}
	if provider.Name == "" {
		return contracts.SaveProvider{}, errors.New("provider name is required")
	}
	if err := provider.Validate(); err != nil {
		return contracts.SaveProvider{}, err
	}
	return contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}}, nil
}

func (a *App) saveProviderImport() {
	s := &a.providerImport
	if !s.open || s.loading || s.pendingID != "" {
		return
	}
	defer s.dialog.update()
	command, err := s.command()
	if err != nil {
		s.errorText = a.t("Invalid configuration") + ": " + err.Error()
		return
	}
	s.errorText = ""
	s.pendingID = s.id
	command.ID = "provider-import-" + rand.Text()
	a.dispatch(command)
}

func (a *App) providerImportCommandFinished(operation contracts.Operation, err error) {
	s := &a.providerImport
	command, ok := operation.(contracts.SaveProvider)
	if !ok || command.Provider == nil || s.pendingID == "" ||
		command.Provider.Provider.ID != s.pendingID {
		return
	}
	s.pendingID = ""
	defer s.dialog.update()
	if err != nil {
		s.errorText = err.Error()
		return
	}
	if !a.modelsUI.inlineDirty && !a.modelsUI.inlineSaving {
		a.modelsUI.selected = s.id
	}
	a.dismissProviderImport()
	a.notification(toastSuccess, a.t("Provider imported"))
}

// chooseProviderJSON reads a JSON document into the import dialog, keeping the
// paste path and the file path on the same validation.
func (a *App) chooseProviderJSON() {
	s := &a.providerImport
	if !s.open || s.loading {
		return
	}
	s.loading, s.errorText = true, ""
	s.dialog.update()
	id := s.id
	window, choose, title := a.win, a.chooseProviderImportPath, a.t("Choose provider JSON")
	a.backgroundTask(func() func() {
		var data []byte
		var err error
		if choose != nil {
			var path string
			if path, err = choose(); err == nil && path != "" {
				data, err = os.ReadFile(path)
			}
		} else if window != nil {
			paths, openErr := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Title: title,
				Filters: []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}}})
			if err = openErr; err == nil && len(paths) > 0 {
				data, err = os.ReadFile(paths[0])
			}
		} else {
			err = errors.New("no file dialog is available")
		}
		return func() {
			if !s.open || s.id != id {
				return
			}
			s.loading = false
			defer s.dialog.update()
			if err != nil {
				s.errorText = err.Error()
				return
			}
			if len(data) > providerJSONMaxBytes {
				s.errorText = a.t("The file is too large for a provider configuration")
				return
			}
			if len(data) > 0 {
				s.text = string(data)
			}
		}
	})
}

func (a *App) providerImportDialog() {
	s := &a.providerImport
	visible := s.dialog.visibility(s.open)
	busy := func() bool {
		s.dialog.revision.Get()
		return s.loading || s.pendingID != ""
	}
	ui.Watch(visible.Get, func(open, _ bool) {
		if !open && s.open {
			a.dismissProviderImport()
		}
	})
	a.drawSettingsDialogContent("settings-provider-import", func() string { return tr("Import provider") }, visible, 680, func() bool { return false },
		func() string { s.dialog.revision.Get(); return s.errorText }, func() {
			text := ui.NewSignal(s.text)
			ui.Watch(s.dialog.revision.Get, func(_, _ uint64) { text.Set(s.text) })
			input := designsystem.TextAreaSignal(text).OnChange(func() { s.text = text.Peek() })
			input.Element.Key("provider-import-json").Style(style.Width(style.Fill), style.Height(320)).Label(tr("Provider JSON")).Disabled(busy)
			ui.Text(tr("A new provider ID is assigned on import; the API key is stored encrypted.")).Style(style.TextColor(a.palette.Muted))
		}, func() {
			ui.Row().Key("provider-import-actions").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
				buttonWithIcon(tr("Choose file"), "document", designsystem.ButtonSecondary).Disabled(busy).OnClick(a.chooseProviderJSON)
				ui.Spacer().Style(style.Grow(1))
				textButton(tr("Cancel")).OnClick(a.dismissProviderImport)
				primaryButton(tr("Import")).Disabled(busy).OnClick(a.saveProviderImport)
			})
		})
}

func providerExportJSON(provider model.Provider) (string, error) {
	data, err := json.MarshalIndent(model.CloneProvider(provider), "", "  ")
	if err != nil {
		return "", err
	}
	return string(data) + "\n", nil
}

// exportProvider reveals the saved credential for this explicit export, the
// same single-purpose reveal the API key field uses. The document therefore
// carries the key in plain text, which the dialog states before saving.
func (a *App) exportProvider(id string) {
	state := &a.providerExport
	var provider model.Provider
	for _, config := range a.state.CustomProviders {
		if config.Provider.ID == id {
			provider = model.CloneProvider(config.Provider)
		}
	}
	if provider.ID == "" {
		a.notification(toastError, a.t("The provider no longer exists."))
		return
	}
	state.request++
	*state = providerExportState{open: true, dialog: state.dialog, providerID: id, loading: true, request: state.request}
	state.dialog.visibility(true).Set(true)
	state.dialog.update()
	request := state.request
	service, ok := a.service.(contracts.ProviderKeyService)
	if !ok {
		a.finishProviderExport(provider, request)
		return
	}
	a.backgroundTask(func() func() {
		key, err := service.RevealProviderKey(a.ctx, id)
		return func() {
			if state.request != request || state.providerID != id || !state.open {
				return
			}
			if err != nil {
				state.loading, state.errorText = false, err.Error()
				state.dialog.update()
				return
			}
			provider.APIKey = key
			a.finishProviderExport(provider, request)
		}
	})
}

func (a *App) finishProviderExport(provider model.Provider, request uint64) {
	state := &a.providerExport
	if state.request != request {
		return
	}
	text, err := providerExportJSON(provider)
	defer state.dialog.update()
	state.loading = false
	if err != nil {
		state.errorText = err.Error()
		return
	}
	state.json = text
}

func (a *App) dismissProviderExport() {
	a.providerExport.request++
	a.providerExport = providerExportState{request: a.providerExport.request, dialog: a.providerExport.dialog}
	a.providerExport.dialog.visibility(false).Set(false)
	a.providerExport.dialog.update()
}

func (a *App) saveProviderExportFile() {
	state := &a.providerExport
	if state.loading || state.json == "" {
		return
	}
	content := []byte(state.json)
	name := providerExportFileName(a.providerName(state.providerID))
	request := state.request
	window, choose, title := a.win, a.chooseProviderExportPath, a.t("Export provider as JSON")
	a.backgroundTask(func() func() {
		var path string
		var err error
		if choose != nil {
			path, err = choose()
		} else if window != nil {
			path, err = mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: window, Title: title, DefaultPath: name,
				Filters: []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}}})
		}
		if err == nil && path != "" {
			err = os.WriteFile(path, content, 0600)
		}
		return func() {
			if err != nil && state.request == request && state.open {
				state.errorText = err.Error()
				state.dialog.update()
			} else if err == nil && path != "" {
				a.notification(toastSuccess, a.t("Provider exported"))
			}
		}
	})
}

func (a *App) providerExportDialog() {
	state := &a.providerExport
	visible := state.dialog.visibility(state.open)
	loading := func() bool { state.dialog.revision.Get(); return state.loading }
	ui.Watch(visible.Get, func(open, _ bool) {
		if !open && state.open {
			a.dismissProviderExport()
		}
	})
	a.drawSettingsDialogContent("settings-provider-export", func() string { return tr("Export provider") }, visible, 680, func() bool { return false },
		func() string { state.dialog.revision.Get(); return state.errorText }, func() {
			ui.DynamicOn(loading, func(waiting bool) {
				if waiting {
					ui.Text(tr("Reading the API key…")).Style(style.TextColor(a.palette.Muted))
					return
				}
				input := designsystem.TextArea(&state.json)
				input.Element.Key("provider-export-json").Style(style.Width(style.Fill), style.Height(320)).Label(tr("Provider JSON"))
			})
			ui.Text(tr("This JSON contains the API key in plain text. Keep the file private.")).Style(style.TextColor(a.palette.Muted))
		}, func() {
			ui.Row().Key("provider-export-actions").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
				buttonWithIcon(tr("Save as file"), "floppy-disk", designsystem.ButtonSecondary).
					Disabled(func() bool { return loading() || state.json == "" }).OnClick(a.saveProviderExportFile)
				ui.Spacer().Style(style.Grow(1))
				textButton(tr("Close")).OnClick(a.dismissProviderExport)
			})
		})
}

func (a *App) providerName(id string) string {
	for _, config := range a.state.CustomProviders {
		if config.Provider.ID == id {
			return config.Provider.Name
		}
	}
	return ""
}

// providerExportFileName turns a provider name into a portable file name.
func providerExportFileName(name string) string {
	var slug strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			slug.WriteRune(r)
		default:
			slug.WriteByte('-')
		}
	}
	value := strings.Trim(strings.Join(strings.FieldsFunc(slug.String(), func(r rune) bool { return r == '-' }), "-"), "-")
	if value == "" {
		value = "provider"
	}
	return value + ".json"
}
