package desktop

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type capabilitySettingsState struct {
	editorPending                          *contracts.Command
	editorError                            string
	plugins                                pluginSettingsState
	queries                                map[string]*string
	mcpOpen, commandOpen, hookOpen         *ui.Signal[bool]
	mcpJSONMode                            bool
	editorRevision                         *ui.Signal[uint64]
	mcp                                    contracts.MCPServerInput
	mcpArgs, mcpEnv, mcpHeaders, mcpJSON   string
	mcpEnvKeys, mcpHeaderKeys              []string
	mcpRemoveEnv, mcpRemoveHeaders         []string
	skillDialog                            *ui.Signal[skillDialogKind]
	skillImportUpdates                     *ui.Signal[uint64]
	skillListUpdates                       *ui.Signal[uint64]
	skill                                  contracts.UserSkill
	skillImport                            string
	skillPreview                           skillPreviewState
	command                                contracts.UserCommand
	hook                                   contracts.HookRule
	hookArgs, hookTimeout, hookEvent       string
	hookExec                               bool
	hookHeaders, hookAllowedEnv, hookInput string
	pendingHookSave                        *contracts.HookRule
}

func (a *App) capabilityQuery(page string) *string {
	state := &a.capabilityUI
	if state.queries == nil {
		state.queries = make(map[string]*string)
	}
	query := state.queries[page]
	if query == nil {
		query = new(string)
		state.queries[page] = query
	}
	return query
}

func (a *App) capabilityToolbar(page, add string, action func(), importAction ...func()) func() string {
	query := a.capabilityQuery(page)
	search := ui.NewSignal(*query)
	ui.Row().Key("resource-toolbar-content-"+page).Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		input := designsystem.TextInputSignal(search).Placeholder(tr("Search"))
		input.OnChange(func() { *query = search.Peek() })
		input.Element.Key("resource-search-" + page).Style(style.Grow(1)).Label(tr("Search " + page))
		textButton(tr("Refresh")).OnClick(func() { a.dispatch(contracts.Command{Kind: "resource.refresh"}) })
		if len(importAction) > 0 {
			textButton(tr("Import")).OnClick(importAction[0])
		}
		primaryButton(tr(add)).OnClick(action)
	})
	return func() string { return strings.ToLower(strings.TrimSpace(search.Get())) }
}

func matchesResource(query string, parts ...string) bool {
	return query == "" || strings.Contains(strings.ToLower(strings.Join(parts, " ")), query)
}

func (a *App) resourceRow(id, title, detail string, enabled bool, edit, toggle, remove func(), extra func()) {
	designsystem.ResourceListRow(a.palette.Border).Key(id).Children(func() {
		designsystem.RowButton().Key("open").Style(style.Grow(1), style.MinWidth(0)).Label(tr("Edit") + " " + title).Children(func() {
			ui.Column().Style(style.Grow(1), style.Gap(3)).Children(func() {
				ui.Text(title).Style(style.FontWeight(500))
				if detail != "" {
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(detail).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
				}
			})
		}).OnClick(edit)
		if extra != nil {
			extra()
		}
		// TODO(mygo 1.0): controlSwitch no longer takes a context: give the key to the element it makes with .Key
		a.controlSwitch(&enabled, tr("Enable")+" "+title, false, func(bool) {
			toggle()
		})
		textButton(tr("Remove")).Label(tr("Remove") + " " + title).OnClick(remove)
	})
}

func resourceEditorVisibility(signal **ui.Signal[bool]) *ui.Signal[bool] {
	if *signal == nil {
		*signal = ui.NewSignal(false)
	}
	return *signal
}

func (s *capabilitySettingsState) editorChanges() *ui.Signal[uint64] {
	if s.editorRevision == nil {
		s.editorRevision = ui.NewSignal(uint64(0))
	}
	return s.editorRevision
}

func (s *capabilitySettingsState) setEditorError(message string) {
	s.editorError = message
	revision := s.editorChanges()
	revision.Set(revision.Peek() + 1)
}

func (a *App) resourceEditor(key string, title func() string, open *ui.Signal[bool], saving func() bool, draw func(), save func()) {
	s := &a.capabilityUI
	busy := func() bool {
		s.editorChanges().Get()
		return saving()
	}
	errorText := func() string {
		s.editorChanges().Get()
		return s.editorError
	}
	ui.Watch(open.Get, func(visible, _ bool) {
		if !visible && saving() {
			open.Set(true)
		}
	})
	a.drawSettingsDialogContent(key+"-dialog", title, open, 760, busy, errorText, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(12)).Disabled(busy).Children(draw)
	}, func() {
		ui.Row().Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(8)).Disabled(busy).Children(func() {
			textButton(tr("Cancel")).Key("editor-cancel").OnClick(func() { open.Set(false) })
			ui.Dynamic(func() {
				caption := tr("Save")
				if busy() {
					caption = tr("Saving…")
				}
				primaryButton(caption).Key("editor-save").Label(tr("Save")).OnClick(save)
			})
		})
	})
}

func resourceText(key, label string, value *string) {
	ui.Column().Key(key+"-field").Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		ui.Text(tr(label)).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(style.Palette.TextMuted))
		designsystem.TextInput(value).Element.Key(key).Style(style.Width(style.Fill)).Label(tr(label))
	})
}

func parseStringMap(value string) (map[string]string, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	var parsed map[string]string
	err := json.Unmarshal([]byte(value), &parsed)
	if err != nil {
		return nil, fmt.Errorf("expected a JSON object containing string values: %w", err)
	}
	if parsed == nil {
		return nil, fmt.Errorf("expected a JSON object containing string values")
	}
	return parsed, nil
}

func parseStringArgs(value string) ([]string, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	var args []string
	if err := json.Unmarshal([]byte(value), &args); err != nil {
		return nil, fmt.Errorf("arguments must be a JSON string array: %w", err)
	}
	if args == nil {
		return nil, fmt.Errorf("arguments must be a JSON string array")
	}
	return args, nil
}

func (a *App) editMCP(server *contracts.MCPServer) {
	s := &a.capabilityUI
	s.setEditorError("")
	s.mcpJSONMode = false
	s.mcp = contracts.MCPServerInput{ID: "mcp-" + rand.Text(), Transport: "stdio", Enabled: true}
	s.mcpArgs, s.mcpEnv, s.mcpHeaders, s.mcpJSON = "[]", "", "", ""
	s.mcpEnvKeys, s.mcpHeaderKeys, s.mcpRemoveEnv, s.mcpRemoveHeaders = nil, nil, nil, nil
	if server != nil {
		s.mcp = contracts.MCPServerInput{ID: server.ID, Name: server.Name, Transport: server.Transport, Command: server.Command, Args: slices.Clone(server.Args), URL: server.URL, Enabled: server.Enabled}
		args, _ := json.Marshal(server.Args)
		if server.Args != nil {
			s.mcpArgs = string(args)
		}
		s.mcpEnvKeys, s.mcpHeaderKeys = slices.Clone(server.EnvKeys), slices.Clone(server.HeaderKeys)
	}
	resourceEditorVisibility(&s.mcpOpen).Set(true)
}

func (a *App) mcpDraft() (contracts.MCPServerInput, error) {
	s := &a.capabilityUI
	value := s.mcp
	var err error
	if s.mcpJSONMode {
		decoder := json.NewDecoder(strings.NewReader(s.mcpJSON))
		decoder.DisallowUnknownFields()
		if err = decoder.Decode(&value); err != nil {
			return value, err
		}
		if err = decoder.Decode(new(any)); err != io.EOF {
			return value, fmt.Errorf("MCP JSON must contain one object")
		}
		if value.ID != s.mcp.ID {
			return value, fmt.Errorf("the server ID cannot be changed")
		}
	} else {
		value.Args, err = parseStringArgs(s.mcpArgs)
		if err != nil {
			return value, err
		}
		value.Env, err = parseStringMap(s.mcpEnv)
		if err != nil {
			return value, err
		}
		value.Headers, err = parseStringMap(s.mcpHeaders)
		if err != nil {
			return value, err
		}
		value.RemoveEnvKeys, value.RemoveHeaderKeys = slices.Clone(s.mcpRemoveEnv), slices.Clone(s.mcpRemoveHeaders)
	}
	value.Name = strings.TrimSpace(value.Name)
	if value.Transport == "http" {
		value.Command, value.Args = "", nil
	} else {
		value.URL = ""
	}
	return value, nil
}

func (a *App) mcpSettings() {
	search := a.capabilityToolbar("MCP servers", "Add MCP server", func() { a.editMCP(nil) }, func() { a.openSettingsImport("mcp") })
	ui.Dynamic(func() {
		a.transcriptUpdates().Get()
		query := search()
		found := 0
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, server := range a.state.UserResources.MCPServers {
			if !matchesResource(query, server.Name, server.URL, server.Command) {
				continue
			}
			found++
			detail := server.Command
			if server.Transport == "http" {
				detail = server.URL
			}
			if server.Test.State != "" {
				detail += ", " + a.t(server.Test.State)
			}
			a.resourceRow("mcp-"+server.ID, server.Name, detail, server.Enabled,
				func() { a.editMCP(&server) },
				func() {
					a.dispatch(contracts.Command{Kind: "resource.mcp.toggle", ID: server.ID, Enabled: !server.Enabled})
				},
				func() { a.confirmSettingsRemoval("mcp", server.ID, server.Name) },
				func() {
					textButton(tr("Test")).Label(tr("Test") + " " + server.Name).Disabled(server.Test.State == "testing").OnClick(func() { a.dispatch(contracts.Command{Kind: "resource.mcp.test", ID: server.ID}) })
				})
			if server.Test.Error != "" {
				// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(server.Test.Error).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Readable(a.palette.Danger)))
			}
			if len(server.Test.Tools) > 0 {
				key := "mcp-tools-" + server.ID
				textButton(fmt.Sprintf(a.t("%d tools"), len(server.Test.Tools))).Label(tr("Show tools") + " " + server.Name).OnClick(func() { a.expanded[key] = !a.expanded[key] })
				if a.expanded[key] {
					ui.Column().Key(key).Style(style.Width(style.Fill), style.Padding(0, 12, 8, 12), style.Gap(8)).Children(func() {
						for _, tool := range server.Test.Tools {
							ui.Column().Key(tool.Name).Style(style.Width(style.Fill), style.Gap(3)).Children(func() {
								ui.Text(tool.Name).Style(style.FontSize(design.TextSize(design.TextBase)), style.FontWeight(500))
								if tool.Description != "" {
									// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
									ui.Text(tool.Description).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
								}
							})
						}
					})
				}
			}
		}
		found += a.pluginComponentSettings("mcp", query)
		if found == 0 {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("No MCP servers")).Style(style.TextColor(a.palette.Muted))
		}
	})
	a.mcpSettingsForm()
}

func (a *App) mcpSettingsForm() {
	s := &a.capabilityUI
	title := func() string {
		title := "Add MCP server"
		if slices.ContainsFunc(a.state.UserResources.MCPServers, func(server contracts.MCPServer) bool { return server.ID == s.mcp.ID }) {
			title = "Edit MCP server"
		}
		return tr(title)
	}
	a.resourceEditor("mcp-editor", title, resourceEditorVisibility(&s.mcpOpen), func() bool { return s.editorPending != nil }, func() {
		mode := ui.NewSignal(s.mcpJSONMode)
		textButton(tr("Edit JSON")).OnClick(func() {
			if !s.mcpJSONMode {
				value, err := a.mcpDraft()
				if err != nil {
					s.setEditorError(err.Error())
					return
				}
				encoded, _ := json.MarshalIndent(value, "", "  ")
				s.mcpJSON = string(encoded)
			} else {
				value, err := a.mcpDraft()
				if err != nil {
					s.setEditorError(err.Error())
					return
				}
				s.mcp = value
				args, _ := json.Marshal(value.Args)
				s.mcpArgs = string(args)
				if value.Args == nil {
					s.mcpArgs = "[]"
				}
				env, _ := json.Marshal(value.Env)
				s.mcpEnv = string(env)
				if value.Env == nil {
					s.mcpEnv = ""
				}
				headers, _ := json.Marshal(value.Headers)
				s.mcpHeaders = string(headers)
				if value.Headers == nil {
					s.mcpHeaders = ""
				}
				s.mcpRemoveEnv, s.mcpRemoveHeaders = value.RemoveEnvKeys, value.RemoveHeaderKeys
			}
			s.setEditorError("")
			s.mcpJSONMode = !s.mcpJSONMode
			mode.Set(s.mcpJSONMode)
		})
		ui.Dynamic(func() {
			if mode.Get() {
				designsystem.TextArea(&s.mcpJSON).Element.Key("mcp-json").Style(style.Width(style.Fill), style.Height(320)).Label(tr("MCP JSON"))
				return
			}
			resourceText("mcp-name", "Server name", &s.mcp.Name)
			transport := a.resourceSelect("mcp-transport", "Transport", &s.mcp.Transport, []settingOption{{"stdio", "stdio"}, {"http", "HTTP"}})
			ui.Dynamic(func() {
				if transport.Get() == "stdio" {
					resourceText("mcp-command", "Executable", &s.mcp.Command)
					resourceText("mcp-args", "Arguments (JSON array)", &s.mcpArgs)
					resourceText("mcp-env", "Environment (JSON object)", &s.mcpEnv)
					a.credentialKeys("env", s.mcpEnvKeys, &s.mcpRemoveEnv)
				} else {
					resourceText("mcp-url", "Server URL", &s.mcp.URL)
					resourceText("mcp-headers", "Headers (JSON object)", &s.mcpHeaders)
					a.credentialKeys("header", s.mcpHeaderKeys, &s.mcpRemoveHeaders)
				}
			})
		})
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("Saved secrets are not displayed. Empty fields keep saved values; remove keys explicitly.")).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
	}, func() {
		value, err := a.mcpDraft()
		if err != nil {
			s.setEditorError(err.Error())
			return
		}
		a.saveResourceEditor(contracts.Command{Kind: "resource.mcp.save", Resource: &contracts.ResourceInput{MCP: &value}})
	})
}

func (a *App) resourceSelect(key, label string, value *string, options []settingOption) *ui.Signal[string] {
	selected := ui.NewSignal(*value)
	sel := designsystem.SelectSignal(selected)
	shown := func() string {
		current := selected.Get()
		for _, option := range options {
			if option.value == current {
				return tr(option.label)
			}
		}
		return tr(current)
	}
	sel.Trigger.Key(key).Style(style.Width(style.Fill)).Label(tr(label)).Value(shown).OnChange(func() {
		*value = selected.Peek()
	}).Children(func() {
		ui.Text(shown).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
		icon("alt-arrow-down", 13)
	})
	sel.Popup(func(panel ui.Element) {
		designsystem.SelectPopup(panel).Children(func() {
			for _, option := range options {
				name := tr(option.label)
				designsystem.SelectItem(sel.Item(option.value)).Label(name).Children(func() { ui.Text(name) })
			}
		})
	})
	return selected
}

func (a *App) credentialKeys(key string, keys []string, removed *[]string) {
	for _, name := range keys {
		value := slices.Contains(*removed, name)
		designsystem.Checkbox(&value, tr("Remove saved key")+" "+name).Key(key + "-" + name).OnChange(func() {
			if value {
				if !slices.Contains(*removed, name) {
					*removed = append(*removed, name)
				}
			} else {
				*removed = slices.DeleteFunc(*removed, func(key string) bool { return key == name })
			}
		})
	}
}

func (a *App) editCommand(command *contracts.UserCommand) {
	s := &a.capabilityUI
	s.setEditorError("")
	s.command = contracts.UserCommand{ID: "command-" + rand.Text(), Enabled: true}
	if command != nil {
		s.command = *command
	}
	resourceEditorVisibility(&s.commandOpen).Set(true)
}

// Editors stay open until their submitted command settles. Failed saves keep
// their private draft, including credentials, out of the public snapshot.
func (a *App) capabilityCommandFinished(command contracts.Command, err error) bool {
	a.pluginSourceCommandFinished(command, err)
	handledError := a.subagentCommandFinished(command, err)
	s := &a.capabilityUI
	if pending := s.editorPending; pending != nil && command.Kind == pending.Kind && reflect.DeepEqual(command.Resource, pending.Resource) {
		s.editorPending = nil
		s.setEditorError("")
		if err != nil {
			s.setEditorError(err.Error())
			return true
		}
		switch command.Kind {
		case "resource.mcp.save":
			resourceEditorVisibility(&s.mcpOpen).Set(false)
			s.mcpEnv, s.mcpHeaders, s.mcpJSON = "", "", ""
		case "resource.command.save":
			resourceEditorVisibility(&s.commandOpen).Set(false)
		}
		return false
	}
	if command.Kind == "settings.update" && command.Settings != nil {
		if pending := s.pendingHookSave; pending != nil {
			for _, rule := range command.Settings.Hooks {
				if reflect.DeepEqual(rule, *pending) {
					s.pendingHookSave = nil
					s.setEditorError("")
					if s.hook.ID == pending.ID {
						resourceEditorVisibility(&s.hookOpen).Set(err != nil)
						if err != nil {
							s.setEditorError(err.Error())
							handledError = true
						}
					}
					break
				}
			}
		}
	}
	if err == nil || command.Resource == nil {
		return handledError
	}
	switch command.Kind {
	case "resource.skill.save":
		if command.Resource.Skill != nil && command.Resource.Skill.ID == s.skill.ID {
			s.skillDialogSelection().Set(skillDialogEdit)
		}
	case "resource.skill.import":
		if command.Resource.Skill != nil && command.Resource.Skill.ID == s.skill.ID {
			s.skillDialogSelection().Set(skillDialogImport)
		}
	}
	return handledError
}

func (a *App) commandSettings() {
	search := a.capabilityToolbar("Commands", "Add command", func() { a.editCommand(nil) }, func() { a.openSettingsImport("command") })
	ui.Dynamic(func() {
		a.transcriptUpdates().Get()
		query := search()
		found := 0
		for _, command := range a.state.UserResources.Commands {
			if !matchesResource(query, command.Name, command.Description) {
				continue
			}
			found++
			a.resourceRow("command-"+command.ID, "/"+command.Name, command.Description, command.Enabled, func() { a.editCommand(&command) }, func() {
				a.dispatch(contracts.Command{Kind: "resource.command.toggle", ID: command.ID, Enabled: !command.Enabled})
			}, func() { a.confirmSettingsRemoval("command", command.ID, "/"+command.Name) }, nil)
		}
		found += a.pluginComponentSettings("commands", query)
		if found == 0 {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("No commands")).Style(style.TextColor(a.palette.Muted))
		}
	})
	a.commandSettingsForm()
}

func (a *App) commandSettingsForm() {
	s := &a.capabilityUI
	title := func() string {
		title := "Add command"
		if slices.ContainsFunc(a.state.UserResources.Commands, func(command contracts.UserCommand) bool { return command.ID == s.command.ID }) {
			title = "Edit command"
		}
		return tr(title)
	}
	a.resourceEditor("command-editor", title, resourceEditorVisibility(&s.commandOpen), func() bool { return s.editorPending != nil }, func() {
		resourceText("command-name", "Command name", &s.command.Name)
		resourceText("command-description", "Description", &s.command.Description)
		resourceText("command-argument-hint", "Argument hint", &s.command.ArgumentHint)
		input := designsystem.TextArea(&s.command.Content).Placeholder(tr("Command prompt"))
		input.Element.Key("command-content").Style(style.Width(style.Fill), style.Height(260)).Label(tr("Command prompt"))
	}, func() {
		value := s.command
		a.saveResourceEditor(contracts.Command{Kind: "resource.command.save", Resource: &contracts.ResourceInput{Command: &value}})
	})
}

func (a *App) saveResourceEditor(command contracts.Command) {
	s := &a.capabilityUI
	if s.editorPending != nil {
		return
	}
	frozen := command.Clone()
	s.editorPending = &frozen
	s.setEditorError("")
	a.dispatch(frozen)
}
