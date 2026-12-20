package contracts

import "testing"

func TestUserResourcesCloneOwnsAllMutableFields(t *testing.T) {
	input := Snapshot{UserResources: UserResourceState{
		Skills:     []MarkdownResource{{ID: "skill", Path: "script.go"}},
		FileAgents: []SubagentProfile{{ID: "review", FileModel: &ModelSelection{ModelID: "daily"}}},
		MCPServers: []MCPServer{{ID: "server", Args: []string{"arg"}, EnvKeys: []string{"KEY"}, HeaderKeys: []string{"Authorization"},
			Test: MCPTestResult{State: "ready", Tools: []MCPToolSummary{{Name: "tool"}}}}},
	}}
	clone := CloneSnapshot(input)
	clone.UserResources.Skills[0].Path = "changed"
	clone.UserResources.FileAgents[0].FileModel.ModelID = "changed"
	clone.UserResources.MCPServers[0].Args[0] = "changed"
	clone.UserResources.MCPServers[0].EnvKeys[0] = "changed"
	clone.UserResources.MCPServers[0].HeaderKeys[0] = "changed"
	clone.UserResources.MCPServers[0].Test.Tools[0].Name = "changed"
	if input.UserResources.Skills[0].Path != "script.go" ||
		input.UserResources.FileAgents[0].FileModel.ModelID != "daily" ||
		input.UserResources.MCPServers[0].Args[0] != "arg" ||
		input.UserResources.MCPServers[0].EnvKeys[0] != "KEY" ||
		input.UserResources.MCPServers[0].HeaderKeys[0] != "Authorization" ||
		input.UserResources.MCPServers[0].Test.Tools[0].Name != "tool" {
		t.Fatal("cloned resource snapshot aliases mutable state")
	}
	command := EditResource{Action: SaveMCP, Resource: &ResourceInput{MCP: &MCPServerInput{
		Env: map[string]string{"KEY": "secret"}, Args: []string{"arg"}, RemoveHeaderKeys: []string{"Authorization"},
	}}}
	copied := command.Clone()
	copied.Resource.MCP.Env["KEY"] = "changed"
	copied.Resource.MCP.Args[0] = "changed"
	copied.Resource.MCP.RemoveHeaderKeys[0] = "changed"
	if command.Resource.MCP.Env["KEY"] != "secret" || command.Resource.MCP.Args[0] != "arg" || command.Resource.MCP.RemoveHeaderKeys[0] != "Authorization" {
		t.Fatal("resource command does not own its mutable inputs")
	}
}

func TestEditResourceRejectsIncompleteInputs(t *testing.T) {
	for _, request := range []EditResource{
		{}, {Action: SaveMCP}, {Action: DeleteMCP}, {Action: ToggleMCP, ID: "server", Resource: &ResourceInput{}},
		{Action: ToggleSkillRoot, Path: "relative"}, {Action: ToggleHookRoot, Path: "relative"}, {Action: ToggleMCPProject, Path: "relative"},
	} {
		if err := request.Validate(); err == nil {
			t.Fatalf("accepted %+v", request)
		}
	}
}
