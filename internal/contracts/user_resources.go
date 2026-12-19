package contracts

import (
	"maps"
	"slices"
	"time"
)

type UserResourceState struct {
	SkillRoots         []string            `json:"skillRoots,omitempty"`
	HookRoots          []string            `json:"hookRoots,omitempty"`
	TrustedMCPProjects []string            `json:"trustedMcpProjects,omitempty"`
	Skills             []UserSkill         `json:"skills"`
	GlobalAgents       GlobalResourceState `json:"globalAgents"`
	// FileAgents is the host projection of effective Markdown agent profiles.
	// It is deliberately separate from Settings.Subagents: editing a file agent
	// writes only a model override to Settings and never serializes the file
	// prompt or tool policy back into the settings catalog.
	FileAgents        []SubagentProfile `json:"fileAgents"`
	Commands          []UserCommand     `json:"commands"`
	MCPServers        []MCPServer       `json:"mcpServers"`
	MCPProjectPath    string            `json:"mcpProjectPath,omitempty"`
	ProjectMCPServers []MCPServer       `json:"projectMcpServers,omitempty"`
}

type GlobalResourceState struct {
	Disabled bool             `json:"disabled"`
	Items    []GlobalResource `json:"items"`
}

// GlobalResource describes a file-based resource discovered in a host directory.
// The settings snapshot only includes its metadata and preference.
type GlobalResource struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Path        string `json:"path"`
	Disabled    bool   `json:"disabled"`
}

type UserSkill struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Path        string `json:"path"`
}

type UserCommand struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Path        string `json:"path"`
}

// MCPServer is a public projection. Credential values never enter snapshots.
type MCPServer struct {
	Override   bool          `json:"override,omitempty"`
	Exposure   string        `json:"exposure,omitempty"`
	ID         string        `json:"id"`
	Name       string        `json:"name"`
	Transport  string        `json:"transport"`
	Command    string        `json:"command,omitempty"`
	Args       []string      `json:"args,omitempty"`
	URL        string        `json:"url,omitempty"`
	EnvKeys    []string      `json:"envKeys,omitempty"`
	HeaderKeys []string      `json:"headerKeys,omitempty"`
	Enabled    bool          `json:"enabled"`
	Test       MCPTestResult `json:"test"`
}

type MCPTestResult struct {
	State    string           `json:"state"`
	Error    string           `json:"error,omitempty"`
	Tools    []MCPToolSummary `json:"tools,omitempty"`
	TestedAt time.Time        `json:"testedAt,omitempty"`
}

type MCPToolSummary struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Omitted credential keys are unchanged. Explicit removal uses Remove*Keys.
type MCPServerInput struct {
	Exposure         string            `json:"exposure,omitempty"`
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	Transport        string            `json:"transport"`
	Command          string            `json:"command,omitempty"`
	Args             []string          `json:"args,omitempty"`
	URL              string            `json:"url,omitempty"`
	Enabled          bool              `json:"enabled"`
	Env              map[string]string `json:"env,omitempty"`
	Headers          map[string]string `json:"headers,omitempty"`
	RemoveEnvKeys    []string          `json:"removeEnvKeys,omitempty"`
	RemoveHeaderKeys []string          `json:"removeHeaderKeys,omitempty"`
}

type ResourceInput struct {
	MCP *MCPServerInput `json:"mcp,omitempty"`
}

func (r UserResourceState) Clone() UserResourceState {
	r.SkillRoots = slices.Clone(r.SkillRoots)
	r.HookRoots = slices.Clone(r.HookRoots)
	r.TrustedMCPProjects = slices.Clone(r.TrustedMCPProjects)
	r.Skills = slices.Clone(r.Skills)
	r.GlobalAgents.Items = slices.Clone(r.GlobalAgents.Items)
	r.FileAgents = CloneSubagentProfiles(r.FileAgents)
	r.Commands = slices.Clone(r.Commands)
	r.MCPServers = cloneMCPServers(r.MCPServers)
	r.ProjectMCPServers = cloneMCPServers(r.ProjectMCPServers)
	return r
}

func cloneMCPServers(servers []MCPServer) []MCPServer {
	result := slices.Clone(servers)
	for i := range result {
		s := &result[i]
		s.Args, s.EnvKeys, s.HeaderKeys = slices.Clone(s.Args), slices.Clone(s.EnvKeys), slices.Clone(s.HeaderKeys)
		s.Test.Tools = slices.Clone(s.Test.Tools)
	}
	return result
}

func (r *ResourceInput) Clone() *ResourceInput {
	if r == nil {
		return nil
	}
	v := *r
	v.MCP = copyPointer(r.MCP)
	if v.MCP != nil {
		v.MCP.Args = slices.Clone(v.MCP.Args)
		v.MCP.Env, v.MCP.Headers = maps.Clone(v.MCP.Env), maps.Clone(v.MCP.Headers)
		v.MCP.RemoveEnvKeys = slices.Clone(v.MCP.RemoveEnvKeys)
		v.MCP.RemoveHeaderKeys = slices.Clone(v.MCP.RemoveHeaderKeys)
	}
	return &v
}
