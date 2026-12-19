package engine

import (
	"context"
	"errors"
	sessionstore "gcode/internal/session/store"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/mcp"
	"gcode/internal/resources"
)

const resourceCatalogFile = resources.File

type userResourceCatalog struct {
	resources.Settings
	files      resources.Catalog
	MCP        mcp.Settings
	projectMCP mcp.Settings
}

func readResourceCatalog(root string) (userResourceCatalog, error) {
	return resourceCatalogAt(root, "")
}

func resourceCatalogAt(root, cwd string) (userResourceCatalog, error) {
	settings, err := resources.ReadSettings(root)
	if err != nil {
		return userResourceCatalog{}, err
	}
	servers, err := mcp.ReadSettings(root, "")
	if err != nil {
		return userResourceCatalog{}, err
	}
	catalog := userResourceCatalog{Settings: settings, files: settings.Catalog(root, cwd), MCP: servers}
	catalog.loadProject(root, cwd)
	return catalog, nil
}

func (r *userResourceCatalog) loadProject(root, cwd string) {
	r.projectMCP = mcp.Settings{}
	if cwd == "" || !r.MCP.Trusts(cwd) {
		return
	}
	project, err := r.MCP.Project(root, cwd)
	if err != nil {
		r.MCP.Warnings = append(r.MCP.Warnings, err.Error())
		return
	}
	r.projectMCP = project
}

func (e *Engine) refreshUserResourcesLocked() {
	previous := e.state.UserResources
	public := contracts.UserResourceState{
		SkillRoots:         slices.Clone(e.resources.SkillRoots),
		HookRoots:          slices.Clone(e.resources.HookRoots),
		TrustedMCPProjects: slices.Clone(e.resources.MCP.TrustedProjects),
		GlobalAgents: contracts.GlobalResourceState{
			Disabled: e.resources.GlobalAgentsDisabled, Items: slices.Clone(e.state.UserResources.GlobalAgents.Items),
		},
		FileAgents: e.state.UserResources.FileAgents,
	}
	for i, item := range public.GlobalAgents.Items {
		public.GlobalAgents.Items[i].Disabled = e.resources.DisabledGlobalAgents[item.ID]
	}
	for _, skill := range e.resources.files.Skills {
		public.Skills = append(public.Skills, contracts.UserSkill{
			ID: skill.Name, Name: skill.Name, Description: skill.Description, Path: skill.Path,
		})
	}
	for _, template := range e.resources.files.Templates {
		public.Commands = append(public.Commands, contracts.UserCommand{
			ID: template.Name, Name: template.Name, Description: template.Description, Path: template.Path,
		})
	}
	public.MCPServers = publicMCPServers(e.resources.MCP, previous.MCPServers)
	public.MCPProjectPath = e.resources.projectMCP.ProjectPath()
	if public.MCPProjectPath != previous.MCPProjectPath {
		previous.ProjectMCPServers = nil
	}
	public.ProjectMCPServers = publicMCPServers(e.resources.projectMCP, previous.ProjectMCPServers)
	e.state.UserResources = public
}

func publicMCPServers(settings mcp.Settings, previous []contracts.MCPServer) []contracts.MCPServer {
	var servers []contracts.MCPServer
	for _, config := range settings.Servers {
		exposure := config.Exposure
		if exposure == "" || exposure == "codemode" {
			exposure = "deferred"
		}
		server := contracts.MCPServer{
			Exposure: exposure, Override: settings.Inherits(config.ID),
			ID: config.ID, Name: config.Name, Transport: "stdio", Command: config.Command,
			Args: slices.Clone(config.Args), URL: config.URL, Enabled: !config.Disabled,
			EnvKeys: slices.Sorted(maps.Keys(config.Env)), HeaderKeys: slices.Sorted(maps.Keys(config.Headers)),
			Test: contracts.MCPTestResult{State: "idle"},
		}
		if config.URL != "" {
			server.Transport = "http"
		}
		for _, old := range previous {
			if old.ID == server.ID {
				server.Test = old.Test
				break
			}
		}
		servers = append(servers, server)
	}
	return servers
}

func (e *Engine) refreshResourcesLocked(command contracts.RefreshResources) error {
	otherwise := e.fileAgentsCWD
	if command.Action == contracts.ListFileAgents || command.SessionID == "" && command.ProjectID == "" {
		otherwise = ""
	}
	cwd := e.resourceProjectionCWDLocked(command.SessionID, command.ProjectID, otherwise)
	return e.updateResourcesLocked(cwd, command.Action == contracts.ListResources, nil)
}

func (e *Engine) editResourceLocked(command contracts.EditResource) error {
	cwd := e.resourceProjectionCWDLocked(command.SessionID, command.ProjectID, e.fileAgentsCWD)
	if command.Path != "" && (command.Action == contracts.SaveMCP || command.Action == contracts.DeleteMCP || command.Action == contracts.TestMCP || command.Action == contracts.ToggleMCP) {
		cwd = e.resourceProjectionCWDLocked(command.SessionID, command.ProjectID, "")
		if cwd == "" || command.Path != e.resources.projectMCP.ProjectPath() || cwd != e.fileAgentsCWD {
			return errors.New("select the trusted MCP project again")
		}
	}
	if command.Action == contracts.TestMCP {
		return e.startMCPTestLocked(command.ID, command.Path)
	}
	return e.updateResourcesLocked(cwd, false, &command)
}

func (e *Engine) updateResourcesLocked(cwd string, reset bool, command *contracts.EditResource) error {
	root := e.storage.ConfigDirectory()

	var catalog userResourceCatalog
	var global []contracts.GlobalResource
	var updated string
	err := e.withStateUnlocked(true, func() error {
		var err error
		catalog, err = resourceCatalogAt(root, cwd)
		if err != nil {
			return err
		}
		global, err = discoverGlobalAgents(root)
		if err != nil {
			return err
		}
		if command == nil {
			return nil
		}
		updated = command.ID
		switch command.Action {
		case contracts.ToggleSkillRoot, contracts.ToggleHookRoot:
			roots := &catalog.SkillRoots
			if command.Action == contracts.ToggleHookRoot {
				roots = &catalog.HookRoots
				if command.Enabled {
					rules, issues := resources.SkillHooks(root, []string{command.Path})
					if len(issues) > 0 {
						return errors.New(strings.Join(issues, "\n"))
					}
					if len(rules) == 0 {
						return errors.New("no supported skill hooks in this directory")
					}
				}
			}
			updatedRoots, err := resources.ToggleRoot(*roots, command.Path, command.Enabled)
			if err != nil {
				return err
			}
			*roots = updatedRoots
			if err := catalog.Settings.Save(root); err != nil {
				return err
			}
			catalog.files = catalog.Settings.Catalog(root, cwd)
			return nil
		case contracts.ToggleMCPProject:
			catalog.MCP.TrustedProjects, err = resources.ToggleRoot(catalog.MCP.TrustedProjects, command.Path, command.Enabled)
			if err != nil {
				return err
			}
			if err := catalog.MCP.Save(root); err != nil {
				return err
			}
			catalog.loadProject(root, cwd)
			return nil
		case contracts.ToggleGlobalAgents:
			catalog.GlobalAgentsDisabled = !command.Enabled
			return catalog.Settings.Save(root)
		case contracts.ToggleGlobalAgent:
			if !slices.ContainsFunc(global, func(item contracts.GlobalResource) bool { return item.ID == command.ID }) {
				return errors.New("global agent not found")
			}
			if catalog.DisabledGlobalAgents == nil {
				catalog.DisabledGlobalAgents = map[string]bool{}
			}
			if command.Enabled {
				delete(catalog.DisabledGlobalAgents, command.ID)
			} else {
				catalog.DisabledGlobalAgents[command.ID] = true
			}
			return catalog.Settings.Save(root)
		case contracts.SaveMCP, contracts.DeleteMCP, contracts.ToggleMCP:
			if command.Action == contracts.SaveMCP {
				updated = command.Resource.MCP.ID
			}
			settings := &catalog.MCP
			if command.Path != "" {
				if command.Path != catalog.projectMCP.ProjectPath() {
					return errors.New("select the trusted MCP project again")
				}
				settings = &catalog.projectMCP
			}
			if err := editMCPServer(settings, catalog.MCP.Servers, *command); err != nil {
				return err
			}
			if err := settings.Save(root); err != nil {
				return err
			}
			catalog.loadProject(root, cwd)
			return nil
		default:
			return errors.New("unsupported resource operation")
		}
	})
	if err != nil {
		return err
	}
	e.resources = catalog
	e.state.UserResources.GlobalAgents.Items = global
	e.refreshUserResourcesLocked()
	e.refreshFileSubagentsLocked(cwd)
	for _, servers := range [][]contracts.MCPServer{e.state.UserResources.MCPServers, e.state.UserResources.ProjectMCPServers} {
		for i, server := range servers {
			if server.ID == updated || reset {
				servers[i].Test = contracts.MCPTestResult{State: "idle"}
			}
		}
	}
	e.publishLocked(contracts.Event{Kind: contracts.EventUserResourcesChanged})
	return nil
}

func editMCPServer(settings *mcp.Settings, global []mcp.Config, command contracts.EditResource) error {
	if command.Action == contracts.SaveMCP {
		value := *command.Resource.MCP
		matches := func(c mcp.Config) bool { return c.ID == value.ID }
		if command.Path != "" && !slices.ContainsFunc(settings.Servers, matches) && slices.ContainsFunc(global, matches) {
			if err := settings.Override(value.ID, value.Enabled); err != nil {
				return err
			}
		}
		return saveMCPServer(settings, value)
	}
	i := slices.IndexFunc(settings.Servers, func(c mcp.Config) bool { return c.ID == command.ID })
	if i < 0 {
		if command.Path != "" && command.Action == contracts.ToggleMCP {
			return settings.Override(command.ID, command.Enabled)
		}
		return errors.New("MCP server not found")
	}
	if command.Action == contracts.ToggleMCP {
		settings.Servers[i].Disabled = !command.Enabled
	} else {
		settings.Servers = slices.Delete(settings.Servers, i, i+1)
	}
	return nil
}

func saveMCPServer(settings *mcp.Settings, value contracts.MCPServerInput) error {
	index := slices.IndexFunc(settings.Servers, func(c mcp.Config) bool { return c.ID == value.ID })
	var config mcp.Config
	if index >= 0 {
		config = settings.Servers[index].Clone()
	}
	if settings.Inherits(value.ID) {
		if value.Name != config.Name || value.URL != config.URL || value.Command != config.Command || !slices.Equal(value.Args, config.Args) ||
			len(value.Env)+len(value.Headers)+len(value.RemoveEnvKeys)+len(value.RemoveHeaderKeys) != 0 {
			return errors.New("edit the inherited server in global settings")
		}
		config.Disabled, config.Exposure = !value.Enabled, value.Exposure
		settings.Servers[index] = config
		return config.Validate()
	}
	command, url := strings.TrimSpace(value.Command), strings.TrimSpace(value.URL)
	if command != config.Command || url != config.URL || !slices.Equal(value.Args, config.Args) {
		config.Env = nil
		config.Headers = nil
	}
	config.Name, config.ID = strings.TrimSpace(value.Name), value.ID
	config.Command, config.URL = command, url
	config.Args = slices.Clone(value.Args)
	config.Transport = value.Transport
	if value.Exposure != "" {
		config.Exposure = value.Exposure
	}
	if config.Exposure == "" {
		config.Exposure = "deferred"
	}
	config.Disabled = !value.Enabled
	if config.URL != "" {
		config.CWD = ""
	}
	config.Env = updateSecrets(config.Env, value.Env, value.RemoveEnvKeys)
	config.Headers = updateSecrets(config.Headers, value.Headers, value.RemoveHeaderKeys)
	if err := config.Validate(); err != nil {
		return err
	}
	if index < 0 {
		settings.Servers = append(settings.Servers, config)
	} else {
		settings.Servers[index] = config
	}
	return nil
}

func updateSecrets(current, values map[string]string, remove []string) map[string]string {
	if current == nil && len(values) > 0 {
		current = map[string]string{}
	}
	maps.Copy(current, values)
	for _, key := range remove {
		delete(current, key)
	}
	return current
}

func (e *Engine) startMCPTestLocked(serverID, project string) error {
	servers := func() ([]mcp.Config, []contracts.MCPServer) {
		if project != "" {
			if project != e.resources.projectMCP.ProjectPath() {
				return nil, nil
			}
			return e.resources.projectMCP.Servers, e.state.UserResources.ProjectMCPServers
		}
		return e.resources.MCP.Servers, e.state.UserResources.MCPServers
	}
	configs, public := servers()

	index := slices.IndexFunc(configs, func(c mcp.Config) bool { return c.ID == serverID })
	if index < 0 {
		return errors.New("MCP server not found")
	}
	publicIndex := slices.IndexFunc(public, func(c contracts.MCPServer) bool { return c.ID == serverID })
	if publicIndex < 0 {
		return errors.New("MCP server not found")
	}
	if public[publicIndex].Test.State == "testing" {
		return errors.New("MCP server test is already running")
	}
	config := configs[index].Clone()
	environment, err := e.processEnvironment(e.storage.ActiveRootID(), "mcp-test-"+sessionstore.NewShortID())
	if err != nil {
		return err
	}
	processConfig := mcpProcessEnvironment(config, environment)
	processConfig.Disabled = false
	started := time.Now()
	public[publicIndex].Test = contracts.MCPTestResult{State: "testing", TestedAt: started}

	e.publishLocked(contracts.Event{Kind: contracts.EventUserResourcesChanged})
	root := e.storage.ConfigDirectory()
	if project != "" {
		root = project
	}
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		go func() {
			select {
			case <-e.done:
				cancel()
			case <-ctx.Done():
			}
		}()
		result := contracts.MCPTestResult{State: "ready", TestedAt: time.Now()}
		client, err := mcp.ConnectServer(ctx, processConfig, root)
		if err == nil {
			tools, listErr := client.Tools(ctx)
			err = listErr
			if err == nil {
				if len(tools) > 1000 {
					err = errors.New("MCP test tool list exceeds 1000 tools")
				}
				for _, tool := range tools {
					if err != nil {
						break
					}
					definition := tool.Definition()
					result.Tools = append(result.Tools, contracts.MCPToolSummary{
						Name: redactMCPError(definition.Name, config), Description: redactMCPError(definition.Description, config),
					})
				}
			}
			_ = client.Close()
		}
		if err != nil {
			result.State = "error"
			result.Error = redactMCPError(err.Error(), config)
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.closed {
			return
		}
		configs, public := servers()
		current := slices.IndexFunc(configs, func(c mcp.Config) bool { return c.ID == serverID })
		if current < 0 {
			return
		}
		if !reflect.DeepEqual(configs[current], config) {
			return
		}
		for i := range public {
			if public[i].ID == serverID {
				current := public[i].Test
				if current.State == "testing" && current.TestedAt.Equal(started) {
					public[i].Test = result
				}
			}
		}

		e.publishLocked(contracts.Event{Kind: contracts.EventUserResourcesChanged})
	}()
	return nil
}

func redactMCPError(message string, config mcp.Config) string {
	message = mcp.SanitizeText(message, config)
	if len(message) > 4096 {
		message = message[:4096] + "…"
	}
	return message
}
