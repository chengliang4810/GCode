package desktop

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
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
	search                                 webSearchEditor
	promptCWD                              string
	editorPending                          *contracts.EditResource
	editorError                            string
	queries                                map[string]*string
	mcpOpen, directoryOpen, hookOpen       *ui.Signal[bool]
	mcpJSONMode, mcpOverride, mcpEditing   bool
	mcpScope, mcpProject                   string
	editorRevision                         *ui.Signal[uint64]
	mcp                                    contracts.MCPServerInput
	mcpArgs, mcpEnv, mcpHeaders, mcpJSON   string
	mcpEnvKeys, mcpHeaderKeys              []string
	mcpRemoveEnv, mcpRemoveHeaders         []string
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
	if a.win != nil && (page == "Skills" || page == "Commands" || page == "MCP servers") {
		a.refreshResources()
	}
	query := a.capabilityQuery(page)
	search := ui.NewSignal(*query)
	ui.Row().Key("resource-toolbar-content-"+page).Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(8)).Children(func() {
		input := designsystem.TextInputSignal(search).Placeholder(tr("Search"))
		input.OnChange(func() { *query = search.Peek() })
		input.Element.Key("resource-search-"+page).Style(style.Grow(1), style.MinWidth(120)).Label(tr("Search " + page))
		iconButton("refresh", tr("Refresh")).Key("resource-refresh").OnClick(a.refreshResources)
		if len(importAction) > 0 {
			textButton(tr("Import")).OnClick(importAction[0])
		}
		if action != nil {
			buttonWithIcon(tr(add), "plus", designsystem.ButtonPrimary).Key("resource-create").OnClick(action)
		}
	})
	return func() string { return strings.ToLower(strings.TrimSpace(search.Get())) }
}

func (a *App) refreshResources() {
	a.dispatch(contracts.RefreshResources{Action: contracts.ListResources, ProjectID: a.projectID, SessionID: a.sessionID})
}

func matchesResource(query string, parts ...string) bool {
	return query == "" || strings.Contains(strings.ToLower(strings.Join(parts, " ")), query)
}

func (a *App) resourceRow(id, title, detail string, enabled bool, edit, toggle, remove func(), extra func()) {
	designsystem.ResourceListRow(a.palette.Border).Key(id).Children(func() {
		designsystem.RowButton().Key("open").Style(style.Grow(1), style.MinWidth(0)).Label(tr("Edit") + " " + title).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
				ui.Text(title).Style(style.FontWeight(500), style.Width(style.Fill), style.SingleLine(true), style.Ellipsis("…")).TooltipTruncated()
				if detail != "" {
					ui.Text(detail).Style(style.Width(style.Fill), style.SingleLine(true), style.Ellipsis("…"), style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted)).TooltipTruncated()
				}
			})
		}).OnClick(edit)
		if extra != nil {
			extra()
		}
		a.controlSwitch(&enabled, tr("Enable")+" "+title, false, func(bool) {
			toggle()
		})
		if remove != nil {
			iconButton("trash-bin-minimalistic", tr("Remove")+" "+title).Key("remove").OnClick(remove)
		}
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
	s.mcpProject = s.mcpScope
	s.mcpOverride, s.mcpEditing = server != nil && server.Override, server != nil
	s.mcp = contracts.MCPServerInput{ID: "mcp-" + rand.Text(), Transport: "stdio", Enabled: true, Exposure: "deferred"}
	s.mcpArgs, s.mcpEnv, s.mcpHeaders, s.mcpJSON = "[]", "", "", ""
	s.mcpEnvKeys, s.mcpHeaderKeys, s.mcpRemoveEnv, s.mcpRemoveHeaders = nil, nil, nil, nil
	if server != nil {
		s.mcp = contracts.MCPServerInput{ID: server.ID, Name: server.Name, Transport: server.Transport, Exposure: server.Exposure, Command: server.Command, Args: slices.Clone(server.Args), URL: server.URL, Enabled: server.Enabled}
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
	if s.mcpJSONMode {
		value = contracts.MCPServerInput{ID: s.mcp.ID, Exposure: "deferred", Enabled: s.mcp.Enabled}
		if err := decodeSettingsImport(s.mcpJSON, &value); err != nil {
			return value, err
		}
		if value.ID != s.mcp.ID {
			return value, fmt.Errorf("the server ID cannot be changed")
		}
	} else {
		var err error
		if value.Transport == "http" {
			value.Headers, err = parseStringMap(s.mcpHeaders)
			value.RemoveHeaderKeys = slices.Clone(s.mcpRemoveHeaders)
		} else {
			value.Args, err = parseStringArgs(s.mcpArgs)
			if err == nil {
				value.Env, err = parseStringMap(s.mcpEnv)
			}
			value.RemoveEnvKeys = slices.Clone(s.mcpRemoveEnv)
		}
		if err != nil {
			return value, err
		}
	}
	value.Name = strings.TrimSpace(value.Name)
	if value.Transport == "http" {
		value.Command, value.Args, value.Env, value.RemoveEnvKeys = "", nil, nil, nil
	} else {
		value.URL, value.Headers, value.RemoveHeaderKeys = "", nil, nil
	}
	return value, nil
}

func (a *App) projectMCPServers() []contracts.MCPServer {
	r := a.state.UserResources
	servers := slices.Clone(r.ProjectMCPServers)
	defined := make(map[string]bool, len(servers))
	for _, server := range servers {
		defined[server.Name] = true
	}
	for _, server := range r.MCPServers {
		if defined[server.Name] {
			continue
		}
		server.Override = true
		server.Test = contracts.MCPTestResult{}
		servers = append(servers, server)
	}
	return servers
}

func (a *App) mcpAction(action contracts.EditResourceAction, id, path string) contracts.EditResource {
	return contracts.EditResource{Action: action, ID: id, Path: path, ProjectID: a.projectID, SessionID: a.sessionID}
}

func resourceSelection[T any](a *App, current func() T) func() T {
	return ui.NewMemoFunc(func() T {
		a.transcriptUpdates().Get()
		return current()
	}, func(before, after T) bool { return reflect.DeepEqual(before, after) }).Get
}

func (a *App) mcpSettings() {
	search := a.capabilityToolbar("MCP servers", "Add MCP server", func() { a.editMCP(nil) }, a.openSettingsImport)
	a.resourceDirectories(contracts.ToggleMCPProject, search)
	state := &a.capabilityUI
	ui.DynamicOn(func() string {
		a.transcriptUpdates().Get()
		return a.state.UserResources.MCPProjectPath
	}, func(cwd string) {
		if cwd != state.mcpScope {
			state.mcpScope = ""
		}
		var scope *ui.Signal[string]
		if cwd != "" {
			scope = a.mcpSelect("mcp-scope", "Scope", &state.mcpScope, []settingOption{{"", "Global"}, {cwd, "Project"}})
		}
		servers := resourceSelection(a, func() [2][]contracts.MCPServer {
			return [2][]contracts.MCPServer{a.state.UserResources.MCPServers, a.state.UserResources.ProjectMCPServers}
		})
		ui.Dynamic(func() {
			servers()
			path := ""
			if scope != nil {
				path = scope.Get()
			}
			a.mcpRows(path, search())
		})
	})
	a.mcpSettingsForm()
}

func (a *App) mcpRows(path, query string) {
	servers := a.state.UserResources.MCPServers
	if path != "" {
		servers = a.projectMCPServers()
		ui.Text(path).Style(style.Width(style.Fill), style.SingleLine(true), style.Ellipsis("…"), style.TextColor(a.palette.Muted)).TooltipTruncated()
	}
	found := 0
	for _, server := range servers {
		if !matchesResource(query, server.Name, server.URL, server.Command) {
			continue
		}
		found++
		detail := server.Command
		if server.Transport == "http" {
			detail = server.URL
		}
		if server.Test.State != "" && server.Test.State != "idle" {
			detail += ", " + a.t(server.Test.State)
		}
		hasEntry := !server.Override || slices.ContainsFunc(a.state.UserResources.ProjectMCPServers, func(local contracts.MCPServer) bool { return local.ID == server.ID })
		if server.Override {
			detail = tr("Global") + " — " + detail
		}
		var remove func()
		if hasEntry {
			remove = func() { a.confirmMCPRemoval(server.ID, server.Name) }
		}
		a.resourceRow("mcp-"+server.ID, server.Name, detail, server.Enabled,
			func() { a.editMCP(&server) },
			func() {
				command := a.mcpAction(contracts.ToggleMCP, server.ID, path)
				command.Enabled = !server.Enabled
				a.dispatch(command)
			}, remove,
			func() {
				if hasEntry {
					textButton(tr("Test")).Label(tr("Test") + " " + server.Name).Disabled(server.Test.State == "testing").OnClick(func() { a.dispatch(a.mcpAction(contracts.TestMCP, server.ID, path)) })
				}
			})
		if server.Test.Error != "" {
			ui.Text(server.Test.Error).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Readable(a.palette.Danger)))
		}
		if len(server.Test.Tools) > 0 {
			key := "mcp-tools-" + path + "-" + server.ID
			expanded := ui.NewSignal(a.expanded[key])
			toolCount := tr("%d tools", len(server.Test.Tools))
			if len(server.Test.Tools) == 1 {
				toolCount = tr("1 tool")
			}
			textButton(toolCount).Label(tr("Show tools") + " " + server.Name).OnClick(func() { expanded.Set(!expanded.Peek()); a.expanded[key] = expanded.Peek() })
			ui.Show(expanded.Get, func() {
				ui.Column().Key(key).Style(style.Width(style.Fill), style.Padding(0, 12, 8, 12), style.Gap(8)).Children(func() {
					for _, tool := range server.Test.Tools {
						ui.Column().Key(tool.Name).Style(style.Width(style.Fill), style.Gap(3)).Children(func() {
							ui.Text(tool.Name).Style(style.FontSize(design.TextSize(design.TextBase)), style.FontWeight(500))
							if tool.Description != "" {
								ui.Text(tool.Description).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
							}
						})
					}
				})
			})
		}
	}
	if found == 0 {
		ui.Text(tr("No MCP servers")).Style(style.TextColor(a.palette.Muted))
	}
}

func (a *App) mcpSettingsForm() {
	s := &a.capabilityUI
	title := func() string {
		title := "Add MCP server"
		if s.mcpEditing {
			title = "Edit MCP server"
		}
		return tr(title)
	}
	open := resourceEditorVisibility(&s.mcpOpen)
	ui.Watch(open.Get, func(visible, _ bool) {
		if !visible && s.editorPending == nil {
			s.mcp = contracts.MCPServerInput{}
			s.mcpEnv, s.mcpHeaders, s.mcpJSON = "", "", ""
		}
	})
	a.resourceEditor("mcp-editor", title, open, func() bool { return s.editorPending != nil }, func() {
		if s.mcpProject != "" {
			ui.Text(s.mcpProject).Style(style.Width(style.Fill), style.SingleLine(true), style.Ellipsis("…"), style.TextColor(a.palette.Muted)).TooltipTruncated()
		}
		if s.mcpOverride {
			ui.Text(s.mcp.Name).Style(style.Width(style.Fill), style.FontWeight(500))
			a.mcpVisibility()
			return
		}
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
				s.mcp.Env, s.mcp.Headers = nil, nil
				s.mcpJSON = ""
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
			a.mcpVisibility()
			transport := a.mcpSelect("mcp-transport", "Transport", &s.mcp.Transport, []settingOption{{"stdio", "stdio"}, {"http", "HTTP"}})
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
		if len(s.mcpEnvKeys)+len(s.mcpHeaderKeys) > 0 {
			ui.Text(tr("Changing the executable, arguments or URL clears saved credentials.")).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
		}
	}, func() {
		value, err := a.mcpDraft()
		if err != nil {
			s.setEditorError(err.Error())
			return
		}
		command := a.mcpAction(contracts.SaveMCP, "", s.mcpProject)
		command.Resource = &contracts.ResourceInput{MCP: &value}
		a.saveResourceEditor(command)
	})
}

func (a *App) mcpVisibility() {
	a.mcpSelect("mcp-exposure", "Tool visibility", &a.capabilityUI.mcp.Exposure, []settingOption{
		{"deferred", "On demand"}, {"direct", "Always available"}, {"hidden", "Hidden"},
	})
}

func (a *App) mcpSelect(key, label string, value *string, options []settingOption) *ui.Signal[string] {
	var selected *ui.Signal[string]
	ui.Column().Key(key+"-field").Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		ui.Text(tr(label)).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(style.Palette.TextMuted))
		selected = a.resourceSelect(key, label, value, options)
	})
	return selected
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

// Editors stay open until their submitted command settles. Failed saves keep
// their private draft, including credentials, out of the public snapshot.
func (a *App) capabilityCommandFinished(operation contracts.Operation, err error) bool {
	handledError := a.subagentCommandFinished(operation, err)
	command, _ := operation.(contracts.EditResource)
	s := &a.capabilityUI
	if pending := s.editorPending; pending != nil && command.Action == pending.Action && command.Path == pending.Path && command.Enabled == pending.Enabled && reflect.DeepEqual(command.Resource, pending.Resource) {
		s.editorPending = nil
		s.setEditorError("")
		if err != nil {
			s.setEditorError(err.Error())
			return true
		}
		switch command.Action {
		case contracts.SaveMCP:
			resourceEditorVisibility(&s.mcpOpen).Set(false)
			s.mcpEnv, s.mcpHeaders, s.mcpJSON = "", "", ""
		case contracts.ToggleSkillRoot, contracts.ToggleHookRoot, contracts.ToggleMCPProject:
			resourceEditorVisibility(&s.directoryOpen).Set(false)
		}
		return false
	}
	if command, ok := operation.(contracts.UpdateSettings); ok && command.Settings != nil {
		if s.search.requestID != "" && command.ID == s.search.requestID {
			return s.finishSearchSave(err)
		}
		if pending := s.pendingHookSave; pending != nil {
			for _, rule := range command.Settings.Hooks {
				if reflect.DeepEqual(rule, *pending) {
					s.pendingHookSave = nil
					s.setEditorError("")
					if s.hook.ID == pending.ID {
						if err == nil {
							s.hookHeaders = ""
						}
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
	return handledError
}

func (a *App) saveResourceEditor(command contracts.EditResource) {
	s := &a.capabilityUI
	if s.editorPending != nil {
		return
	}
	frozen := command.Clone()
	s.editorPending = &frozen
	s.setEditorError("")
	a.dispatch(frozen)
}
