package desktop

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type settingsImportState struct {
	open      bool
	kind      string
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

func (a *App) openSettingsImport(kind string) {
	var sample any
	switch kind {
	case "mcp":
		sample = contracts.MCPServerInput{Transport: "stdio", Enabled: true}
	case "command":
		sample = contracts.UserCommand{Enabled: true}
	default:
		return
	}
	data, _ := json.MarshalIndent(sample, "", "  ")
	a.settingsImport = settingsImportState{
		open:     true,
		kind:     kind,
		id:       kind + "-" + rand.Text(),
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

func (s *settingsImportState) command() (contracts.Command, error) {
	switch s.kind {
	case "mcp":
		var value contracts.MCPServerInput
		if err := decodeSettingsImport(s.json, &value); err != nil {
			return contracts.Command{}, err
		}
		value.ID = s.id
		value.Name = strings.TrimSpace(value.Name)
		if value.Name == "" {
			return contracts.Command{}, errors.New("MCP server name is required")
		}
		switch value.Transport {
		case "stdio":
			if strings.TrimSpace(value.Command) == "" || value.URL != "" {
				return contracts.Command{}, errors.New("stdio requires an executable and no URL")
			}
		case "http":
			if strings.TrimSpace(value.URL) == "" || value.Command != "" {
				return contracts.Command{}, errors.New("HTTP requires a URL and no executable")
			}
		default:
			return contracts.Command{}, errors.New("transport must be stdio or http")
		}
		return contracts.Command{
			Kind:     "resource.mcp.save",
			Resource: &contracts.ResourceInput{MCP: &value},
		}, nil
	case "command":
		var value contracts.UserCommand
		if err := decodeSettingsImport(s.json, &value); err != nil {
			return contracts.Command{}, err
		}
		value.ID = s.id
		value.Name = strings.TrimSpace(value.Name)
		if value.Name == "" || strings.TrimSpace(value.Content) == "" {
			return contracts.Command{}, errors.New("command name and prompt are required")
		}
		return contracts.Command{
			Kind:     "resource.command.save",
			Resource: &contracts.ResourceInput{Command: &value},
		}, nil
	default:
		return contracts.Command{}, fmt.Errorf("unsupported import category %q", s.kind)
	}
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
	s.pendingID = s.id
	s.revision.Update(func(n uint64) uint64 { return n + 1 })
	a.dispatch(command)
}

func (a *App) settingsImportCommandFinished(command contracts.Command, err error) {
	s := &a.settingsImport
	if !s.open || s.pendingID == "" || command.Resource == nil {
		return
	}
	id := ""
	switch command.Kind {
	case "resource.mcp.save":
		if s.kind == "mcp" && command.Resource.MCP != nil {
			id = command.Resource.MCP.ID
		}
	case "resource.command.save":
		if s.kind == "command" && command.Resource.Command != nil {
			id = command.Resource.Command.ID
		}
	}
	if id != s.pendingID {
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
			a.settingsImport = settingsImportState{}
		}
	})
	s := &a.settingsImport
	title := func() string {
		if s.kind == "mcp" {
			return tr("Import MCP server")
		}
		return tr("Import command")
	}
	status := func() {
		if s.revision != nil {
			s.revision.Get()
		}
	}
	busy := func() bool { status(); return s.pendingID != "" }
	errorText := func() string { status(); return s.errorText }
	a.drawSettingsDialogContent("settings-resource-import", title, visible, 680, busy, errorText, func() {
		ui.Column().Key("settings-import-fields").Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			designsystem.TextArea(&s.json).Element.Key("settings-import-json").Style(style.Width(style.Fill), style.Height(320)).Label(tr("Configuration JSON")).
				Disabled(busy)
		})
	}, func() {
		ui.Row().Key("settings-import-actions").Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(8)).Children(func() {
			textButton(tr("Cancel")).OnClick(a.closeSettingsImport)
			primaryButton(tr("Import")).
				Disabled(busy).OnClick(a.saveSettingsImport)
		})
	})
}
