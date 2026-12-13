package engine

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestTeamPromptIntentRequiresAnExplicitCommand(t *testing.T) {
	tests := []struct {
		name string
		text string
		want bool
	}{
		{name: "Chinese team up", text: "请组队完成这个任务", want: true},
		{name: "Chinese create", text: "组一个团队完成这个任务", want: true},
		{name: "Chinese agent team", text: "帮我组建一个智能体团队处理这个任务", want: true},
		{name: "English create", text: "Create an agent team for this task", want: true},
		{name: "English start", text: "start a team for this task", want: true},
		{name: "English form", text: "form an agent team", want: true},
		{name: "English assemble", text: "assemble an agent team", want: true},
		{name: "English spawn", text: "spawn an agent team", want: true},
		{name: "English team up", text: "Let's team up and inspect the repository", want: true},
		{name: "standalone team", text: "team", want: false},
		{name: "descriptive team", text: "The multi-agent team pattern is useful", want: false},
		{name: "Chinese description", text: "团队协作是什么意思", want: false},
		{name: "Chinese negation", text: "不要组队，直接完成任务", want: false},
		{name: "Chinese short negation", text: "不创建团队", want: false},
		{name: "English negation", text: "Do not create an agent team", want: false},
		{name: "English question", text: "Can you create a team?", want: false},
		{name: "English question without punctuation", text: "Can you create a team for me", want: false},
		{name: "Chinese question without punctuation", text: "能不能帮我组队", want: false},
		{name: "Chinese how-to question", text: "如何组队", want: false},
		{name: "quoted example", text: `不要执行 "create an agent team"`, want: false},
		{name: "inline code", text: "Run `create an agent team` as documentation", want: false},
		{name: "team creator command", text: "/team-creator create an agent team template", want: false},
		{name: "explicit skill team creator command", text: "/skill:team-creator create an agent team template", want: false},
		{name: "expanded team creator instructions", text: "Skill team-creator\n\nCreate a team template; do not start a live team.", want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := teamPromptIntent(test.text); got != test.want {
				t.Fatalf("teamPromptIntent(%q) = %v, want %v", test.text, got, test.want)
			}
		})
	}
}

func TestTeamToolsDoNotLeakIntoOrdinaryRuns(t *testing.T) {
	core := &Engine{}
	ordinaryTools := []agent.Tool{
		delegationTool{definition: model.Tool{Name: "Agent"}},
		delegationTool{definition: model.Tool{Name: "TeamCreate"}},
		delegationTool{definition: model.Tool{Name: "TeamTask"}},
	}
	ordinary := core.teamTools(contracts.Session{ID: "lead"}, &activeRun{teamInput: "team"}, ordinaryTools)
	if got := toolNameSet(ordinary); got != "Agent" {
		t.Fatalf("ordinary run received unexpected tools: %s", got)
	}

	lead := core.teamTools(contracts.Session{ID: "lead"}, &activeRun{teamInput: "请组队"}, ordinaryTools)
	for _, name := range []string{"TeamCreate", "TeamAddMember", "TeamTask", "SendMessage", "TeamFinish"} {
		if !hasTool(lead, name) {
			t.Fatalf("authorized lead is missing %s: %s", name, toolNameSet(lead))
		}
	}
}

func TestTeamMemberToolsAreLimitedToOwnTeam(t *testing.T) {
	core := &Engine{}
	core.state.Sessions = []contracts.Session{
		{ID: "lead", ProjectID: "project"},
		{ID: "member-session", ProjectID: "project", TeamID: "team-1", TeamMemberID: "member-1"},
	}
	core.state.TeamRuns = []contracts.TeamRun{
		{ID: "team-1", SessionID: "lead", Status: "active"},
		{ID: "team-2", SessionID: "other-lead", Status: "active"},
	}
	memberSession := core.state.Sessions[1]
	tools := core.teamTools(memberSession, &activeRun{}, []agent.Tool{
		delegationTool{definition: model.Tool{Name: "Agent"}},
	})
	if !hasTool(tools, "TeamTask") || !hasTool(tools, "SendMessage") {
		t.Fatalf("member tools are incomplete: %s", toolNameSet(tools))
	}
	for _, name := range []string{"TeamCreate", "TeamAddMember", "TeamFinish"} {
		if hasTool(tools, name) {
			t.Fatalf("member received forbidden %s: %s", name, toolNameSet(tools))
		}
	}

	adapter := teamModelTool{engine: core, session: memberSession, run: &activeRun{}}
	if err := adapter.requireTeam("team-2"); err == nil {
		t.Fatal("member accessed another team's data")
	}
	if err := adapter.requireTeam("team-1"); err != nil {
		t.Fatalf("member could not access own team: %v", err)
	}
}

func TestTeamMemberToolKeepsOtherMembersPrivateMessagesOutOfModelContext(t *testing.T) {
	team := contracts.TeamRun{
		ID: "team", Members: []contracts.TeamMember{{ID: "one", Prompt: "private member instructions"}},
		Messages: []contracts.TeamMessage{
			{From: "lead", To: "two", Text: "private message"},
			{From: "lead", To: "one", Text: "for member"},
			{From: "lead", To: "*", Text: "for team"},
		},
	}
	tool := teamModelTool{
		engine:  &Engine{state: contracts.Snapshot{TeamRuns: []contracts.TeamRun{team}}},
		session: contracts.Session{TeamID: team.ID, TeamMemberID: "one"},
	}
	output, err := teamJSONOutput(teamData(*tool.findTeam(team.ID)))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.Text, "private") || !strings.Contains(output.Text, "for member") || !strings.Contains(output.Text, "for team") {
		t.Fatalf("incorrect member tool projection: %s", output.Text)
	}
}

func TestTeamCreateReplaysExistingTeamForStableCallID(t *testing.T) {
	core := &Engine{
		context: map[string][]model.Message{
			"lead": {{Role: "assistant", Calls: []model.Call{{ID: "call-1", Name: "TeamCreate"}}}},
		},
		teamCheckpoints: map[string]teamCheckpoint{
			"lead": {Receipts: map[string]bool{"team.create\x00call-1": true}},
		},
	}
	core.state.Sessions = []contracts.Session{{ID: "lead", ProjectID: "project"}}
	core.state.TeamRuns = []contracts.TeamRun{{ID: "team-1", SessionID: "lead", Name: "Existing", Goal: "Keep it", Status: "active"}}
	adapter := teamModelTool{
		engine:  core,
		session: core.state.Sessions[0],
		run:     &activeRun{teamAuthorized: true, teamCallID: "call-1"},
		name:    "TeamCreate",
	}
	out, err := adapter.create(context.Background(), json.RawMessage(`{"name":"Retry","goal":"Retry"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Text, `"team_id":"team-1"`) || !strings.Contains(out.Text, `"replayed":true`) {
		t.Fatalf("unexpected replay result: %s", out.Text)
	}
	if len(core.state.TeamRuns) != 1 {
		t.Fatalf("replay created a second team: %+v", core.state.TeamRuns)
	}
}

func TestTeamCreateMemberSchemaUsesToolFieldNames(t *testing.T) {
	var input teamCreateInput
	if err := decodeTeamTool(json.RawMessage(`{"name":"Review","goal":"Review","members":[{"name":"reader","role":"read","prompt":"Review the tests."}]}`), &input); err != nil {
		t.Fatal(err)
	}
	if len(input.Members) != 1 || input.Members[0].Prompt != "Review the tests." {
		t.Fatalf("member prompt was not decoded: %+v", input.Members)
	}
}

func TestTeamFinishReplaysFinishedTeamAndSummary(t *testing.T) {
	core := &Engine{
		teamCheckpoints: map[string]teamCheckpoint{
			"lead": {Receipts: map[string]bool{"team.end\x00call-2": true}},
		},
	}
	core.state.Sessions = []contracts.Session{{ID: "lead", ProjectID: "project"}}
	core.state.TeamRuns = []contracts.TeamRun{{ID: "team-1", SessionID: "lead", Name: "Existing", Status: "finished"}}
	adapter := teamModelTool{
		engine:  core,
		session: core.state.Sessions[0],
		run:     &activeRun{teamCallID: "call-2"},
		name:    "TeamFinish",
	}
	out, err := adapter.finish(context.Background(), json.RawMessage(`{"team_id":"team-1","summary":"Kept summary"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Text, `"summary":"Kept summary"`) || !strings.Contains(out.Text, `"replayed":true`) {
		t.Fatalf("unexpected finish replay result: %s", out.Text)
	}
}

func toolNameSet(tools []agent.Tool) string {
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.Definition().Name)
	}
	return strings.Join(names, ",")
}

func hasTool(tools []agent.Tool, name string) bool {
	for _, tool := range tools {
		if tool.Definition().Name == name {
			return true
		}
	}
	return false
}
