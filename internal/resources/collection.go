package resources

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/mcp"
	"gcode/internal/storage"
)

type Servers struct {
	MCP     mcp.Settings
	Project mcp.Settings
}

type collection struct {
	Settings
	Servers
}

func (r *collection) loadProject(root, cwd string) {
	r.Project = mcp.Settings{}
	if !r.MCP.Trusts(cwd) || storage.ProjectConfigDirectory(root, cwd) == "" {
		return
	}
	project, err := r.MCP.Project(root, cwd)
	if err != nil {
		r.MCP.Warnings = append(r.MCP.Warnings, err.Error())
		return
	}
	r.Project = project
}

func Refresh(root, cwd string, command *contracts.EditResource, previous contracts.UserResourceState, reset bool) (Servers, contracts.UserResourceState, error) {
	var c collection
	settings, err := ReadSettings(root)
	if err != nil {
		return Servers{}, previous, err
	}
	c.Settings = settings
	c.MCP, err = mcp.ReadSettings(root, "")
	if err != nil {
		return Servers{}, previous, err
	}
	c.loadProject(root, cwd)
	globals, _ := globalAgents(root)
	items := globalAgentItems(globals)
	if command != nil {
		if err := c.edit(root, cwd, items, *command); err != nil {
			return Servers{}, previous, err
		}
	}
	if reset {
		previous = contracts.UserResourceState{}
	}
	public := c.describe(c.Catalog(root, cwd), items, previous)
	if command != nil {
		id := command.ID
		if command.Action == contracts.SaveMCP {
			id = command.Resource.MCP.ID
		}
		for _, list := range [][]contracts.MCPServer{public.MCPServers, public.ProjectMCPServers} {
			for i := range list {
				if list[i].ID == id {
					list[i].Test = contracts.MCPTestResult{State: "idle"}
				}
			}
		}
	}
	public.FileAgents, _ = agentProfiles(storage.ProjectConfigDirectory(root, cwd), c.Settings, globals)
	for i := range public.FileAgents {
		// Settings and remote snapshots carry metadata only.
		p := &public.FileAgents[i]
		p.Prompt, p.Tools, p.DisallowedTools, p.Skills, p.SkipProjectInstructions = "", nil, nil, nil, false
	}
	return c.Servers, public, nil
}

func (c collection) describe(files Catalog, items []contracts.GlobalResource, previous contracts.UserResourceState) contracts.UserResourceState {
	public := contracts.UserResourceState{
		SkillRoots:         slices.Clone(c.SkillRoots),
		HookRoots:          slices.Clone(c.HookRoots),
		TrustedMCPProjects: slices.Clone(c.MCP.TrustedProjects),
		GlobalAgents: contracts.GlobalResourceState{
			Disabled: c.GlobalAgentsDisabled, Items: items,
		},
	}
	for i, item := range public.GlobalAgents.Items {
		public.GlobalAgents.Items[i].Disabled = c.DisabledGlobalAgents[item.ID]
	}
	for _, skill := range files.Skills {
		public.Skills = append(public.Skills, contracts.MarkdownResource{
			ID: skill.Name, Name: skill.Name, Description: skill.Description, Path: skill.Path,
		})
	}
	for _, template := range files.Templates {
		public.Commands = append(public.Commands, contracts.MarkdownResource{
			ID: template.Name, Name: template.Name, Description: template.Description, Path: template.Path,
		})
	}
	public.MCPServers = publicMCPServers(c.MCP, previous.MCPServers)
	public.MCPProjectPath = c.Project.ProjectPath()
	if public.MCPProjectPath != previous.MCPProjectPath {
		previous.ProjectMCPServers = nil
	}
	public.ProjectMCPServers = publicMCPServers(c.Project, previous.ProjectMCPServers)
	return public
}

func (c *collection) edit(root, cwd string, global []contracts.GlobalResource, command contracts.EditResource) error {
	var err error
	switch command.Action {
	case contracts.ToggleSkillRoot, contracts.ToggleHookRoot:
		roots := &c.SkillRoots
		if command.Action == contracts.ToggleHookRoot {
			roots = &c.HookRoots
			if command.Enabled {
				rules, issues := SkillHooks(root, []string{command.Path})
				if len(issues) > 0 {
					return errors.New(strings.Join(issues, "\n"))
				}
				if len(rules) == 0 {
					return errors.New("no supported skill hooks in this directory")
				}
			}
		}
		updatedRoots, err := ToggleRoot(*roots, command.Path, command.Enabled)
		if err != nil {
			return err
		}
		*roots = updatedRoots
		if err := c.Save(root); err != nil {
			return err
		}

		return nil
	case contracts.ToggleMCPProject:
		if command.Enabled && storage.ProjectConfigDirectory(root, command.Path) == "" {
			return mcp.ErrGlobalProject
		}
		c.MCP.TrustedProjects, err = ToggleRoot(c.MCP.TrustedProjects, command.Path, command.Enabled)
		if err != nil {
			return err
		}
		if err := c.MCP.Save(root); err != nil {
			return err
		}
		c.loadProject(root, cwd)
		return nil
	case contracts.ToggleGlobalAgents:
		c.GlobalAgentsDisabled = !command.Enabled
		return c.Save(root)
	case contracts.ToggleGlobalAgent:
		if !slices.ContainsFunc(global, func(item contracts.GlobalResource) bool { return item.ID == command.ID }) {
			return errors.New("global agent not found")
		}
		if c.DisabledGlobalAgents == nil {
			c.DisabledGlobalAgents = map[string]bool{}
		}
		if command.Enabled {
			delete(c.DisabledGlobalAgents, command.ID)
		} else {
			c.DisabledGlobalAgents[command.ID] = true
		}
		return c.Save(root)
	case contracts.SaveMCP, contracts.DeleteMCP, contracts.ToggleMCP:

		settings := &c.MCP
		if command.Path != "" {
			if command.Path != c.Project.ProjectPath() {
				return errors.New("select the trusted MCP project again")
			}
			settings = &c.Project
		}
		if err := editMCPServer(settings, c.MCP.Servers, command); err != nil {
			return err
		}
		if err := settings.Save(root); err != nil {
			return err
		}
		c.loadProject(root, cwd)
		return nil
	default:
		return errors.New("unsupported resource operation")
	}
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
