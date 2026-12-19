package desktop

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type settingsImportState struct {
	project   string
	open      bool
	json      string
	id        string
	pendingID string
	errorText string
	revision  *ui.Signal[uint64]
}

func (a *App) settingsImportVisibility() *ui.Signal[bool] {
	if a.settingsImportOpen == nil {
		a.settingsImportOpen = ui.NewSignal(false)
	}
	return a.settingsImportOpen
}

func (a *App) closeSettingsImport() {
	a.settingsImport = settingsImportState{}
	a.settingsImportVisibility().Set(false)
}

func (a *App) openSettingsImport() {
	sample := contracts.MCPServerInput{Transport: "stdio", Exposure: "deferred", Enabled: true}
	data, _ := json.MarshalIndent(sample, "", "  ")
	a.settingsImport = settingsImportState{
		project:  a.capabilityUI.mcpScope,
		open:     true,
		id:       "mcp-" + rand.Text(),
		json:     string(data),
		revision: ui.NewSignal(uint64(0)),
	}
	a.settingsImportVisibility().Set(true)
}

func decodeSettingsImport(text string, value any) error {
	if !strings.HasPrefix(strings.TrimSpace(text), "{") {
		return errors.New("a JSON object is required")
	}
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("exactly one JSON object is required")
	}
	return nil
}

func (s *settingsImportState) command() (contracts.EditResource, error) {
	value := contracts.MCPServerInput{Exposure: "deferred", Enabled: true}
	if err := decodeSettingsImport(s.json, &value); err != nil {
		return contracts.EditResource{}, err
	}
	value.ID = s.id
	value.Name = strings.TrimSpace(value.Name)
	if value.Name == "" {
		return contracts.EditResource{}, errors.New("MCP server name is required")
	}
	switch value.Transport {
	case "stdio":
		if strings.TrimSpace(value.Command) == "" || value.URL != "" {
			return contracts.EditResource{}, errors.New("stdio requires an executable and no URL")
		}
	case "http":
		if strings.TrimSpace(value.URL) == "" || value.Command != "" {
			return contracts.EditResource{}, errors.New("HTTP requires a URL and no executable")
		}
	default:
		return contracts.EditResource{}, errors.New("transport must be stdio or http")
	}
	return contracts.EditResource{
		Action:   contracts.SaveMCP,
		Resource: &contracts.ResourceInput{MCP: &value},
	}, nil
}

func (a *App) saveSettingsImport() {
	s := &a.settingsImport
	if !s.open || s.pendingID != "" {
		return
	}
	command, err := s.command()
	if err != nil {
		s.errorText = a.t("Invalid configuration") + ": " + err.Error()
		s.revision.Update(func(n uint64) uint64 { return n + 1 })
		return
	}
	s.errorText = ""
	command.Path, command.ProjectID, command.SessionID = s.project, a.projectID, a.sessionID
	s.pendingID = s.id
	s.revision.Update(func(n uint64) uint64 { return n + 1 })
	a.dispatch(command)
}

func (a *App) settingsImportCommandFinished(operation contracts.Operation, err error) {
	command, ok := operation.(contracts.EditResource)
	if !ok {
		return
	}
	s := &a.settingsImport
	if !s.open || s.pendingID == "" || command.Resource == nil {
		return
	}
	if command.Action != contracts.SaveMCP || command.Resource.MCP == nil || command.Resource.MCP.ID != s.pendingID {
		return
	}
	s.pendingID = ""
	if err != nil {
		s.errorText = err.Error()
		s.revision.Update(func(n uint64) uint64 { return n + 1 })
		return
	}
	a.closeSettingsImport()
}

func (a *App) settingsImportDialog() {
	visible := a.settingsImportVisibility()
	ui.Watch(visible.Get, func(shown, _ bool) {
		if !shown {
			if a.settingsImport.pendingID != "" {
				visible.Set(true)
				return
			}
			a.settingsImport = settingsImportState{}
		}
	})
	s := &a.settingsImport
	title := func() string { return tr("Import MCP server") }
	status := func() {
		if s.revision != nil {
			s.revision.Get()
		}
	}
	busy := func() bool { status(); return s.pendingID != "" }
	errorText := func() string { status(); return s.errorText }
	a.drawSettingsDialogContent("settings-resource-import", title, visible, 680, busy, errorText, func() {
		if s.project != "" {
			ui.Text(s.project).Style(style.Width(style.Fill), style.SingleLine(true), style.Ellipsis("…"), style.TextColor(a.palette.Muted)).TooltipTruncated()
		}
		ui.Column().Key("settings-import-fields").Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
			designsystem.TextArea(&s.json).Element.Key("settings-import-json").Style(style.Width(style.Fill), style.Height(320)).Label(tr("Configuration JSON")).
				Disabled(busy)
		})
	}, func() {
		ui.Row().Key("settings-import-actions").Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(8)).Children(func() {
			textButton(tr("Cancel")).Disabled(busy).OnClick(a.closeSettingsImport)
			primaryButton(tr("Import")).
				Disabled(busy).OnClick(a.saveSettingsImport)
		})
	})
}
