package contracts

import (
	"maps"
	"slices"
	"time"
)

type UserResourceState struct {
	Skills       []UserSkill         `json:"skills"`
	GlobalSkills GlobalSkillState    `json:"globalSkills"`
	GlobalAgents GlobalResourceState `json:"globalAgents"`
	// FileAgents is the host projection of effective Markdown agent profiles.
	// It is deliberately separate from Settings.Subagents: editing a file agent
	// writes only a model override to Settings and never serializes the file
	// prompt or tool policy back into the settings catalog.
	FileAgents []SubagentProfile `json:"fileAgents"`
	Commands   []UserCommand     `json:"commands"`
	MCPServers []MCPServer       `json:"mcpServers"`
}

type GlobalSkillState = GlobalResourceState
type GlobalSkill = GlobalResource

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
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Content     string   `json:"content"`
	Enabled     bool     `json:"enabled"`
	Files       []string `json:"files"`
	// Path is a host-generated display location, never a file operation target.
	Path string `json:"path,omitempty"`
}

type UserCommand struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	ArgumentHint string `json:"argumentHint"`
	Content      string `json:"content"`
	Enabled      bool   `json:"enabled"`
}

// MCPServer is a public projection. Credential values never enter snapshots.
type MCPServer struct {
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

type SkillImportPreview struct {
	RequestID   string `json:"requestId"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type ResourceInput struct {
	Skill            *UserSkill      `json:"skill,omitempty"`
	Command          *UserCommand    `json:"command,omitempty"`
	MCP              *MCPServerInput `json:"mcp,omitempty"`
	ImportPath       string          `json:"importPath,omitempty"`
	MetadataReviewed bool            `json:"metadataReviewed,omitempty"`
}

func (r UserResourceState) Clone() UserResourceState {
	r.Skills = slices.Clone(r.Skills)
	for i := range r.Skills {
		r.Skills[i].Files = slices.Clone(r.Skills[i].Files)
	}
	r.GlobalSkills.Items = slices.Clone(r.GlobalSkills.Items)
	r.GlobalAgents.Items = slices.Clone(r.GlobalAgents.Items)
	r.FileAgents = CloneSubagentProfiles(r.FileAgents)
	r.Commands = slices.Clone(r.Commands)
	r.MCPServers = slices.Clone(r.MCPServers)
	for i := range r.MCPServers {
		s := &r.MCPServers[i]
		s.Args, s.EnvKeys, s.HeaderKeys = slices.Clone(s.Args), slices.Clone(s.EnvKeys), slices.Clone(s.HeaderKeys)
		s.Test.Tools = slices.Clone(s.Test.Tools)
	}
	return r
}

func (r *ResourceInput) Clone() *ResourceInput {
	if r == nil {
		return nil
	}
	v := *r
	v.Skill = copyPointer(r.Skill)
	if v.Skill != nil {
		v.Skill.Files = slices.Clone(v.Skill.Files)
	}
	v.Command = copyPointer(r.Command)
	v.MCP = copyPointer(r.MCP)
	if v.MCP != nil {
		v.MCP.Args = slices.Clone(v.MCP.Args)
		v.MCP.Env, v.MCP.Headers = maps.Clone(v.MCP.Env), maps.Clone(v.MCP.Headers)
		v.MCP.RemoveEnvKeys = slices.Clone(v.MCP.RemoveEnvKeys)
		v.MCP.RemoveHeaderKeys = slices.Clone(v.MCP.RemoveHeaderKeys)
	}
	return &v
}
