package contracts

import (
	"slices"
	"time"
)

type TeamTemplate struct {
	ID           string                 `json:"id"`
	Name         string                 `json:"name"`
	Description  string                 `json:"description,omitempty"`
	Instructions string                 `json:"instructions,omitempty"`
	Scope        string                 `json:"scope,omitempty"`
	ProjectID    string                 `json:"projectId,omitempty"`
	Members      []TeamMemberDefinition `json:"members,omitempty"`
}

type TeamMemberDefinition struct {
	Name      string `json:"name" yaml:"name"`
	Role      string `json:"role" yaml:"role"`
	ProfileID string `json:"profileId" yaml:"profile"`
	// Model and Effort are optional per-member declarations from a saved team
	// template. They use a virtual route name (or the explicit value
	// "inherit"), never a provider/model ID. An omitted field leaves the
	// selected profile/default value in place.
	Model  string `json:"model,omitempty" yaml:"model,omitempty"`
	Effort string `json:"effort,omitempty" yaml:"effort,omitempty"`
}

type TeamRun struct {
	ID        string             `json:"id"`
	SessionID string             `json:"sessionId"`
	ProjectID string             `json:"projectId,omitempty"`
	MessageID string             `json:"messageId,omitempty"`
	Name      string             `json:"name"`
	Goal      string             `json:"goal,omitempty"`
	Status    string             `json:"status"`
	Reason    string             `json:"reason,omitempty"`
	Summary   string             `json:"summary,omitempty"`
	Members   []TeamMember       `json:"members,omitempty"`
	Tasks     []TeamTask         `json:"tasks,omitempty"`
	Messages  []TeamMessage      `json:"messages,omitempty"`
	Template  TeamTemplate       `json:"template"`
	CreatedAt time.Time          `json:"createdAt"`
	UpdatedAt time.Time          `json:"updatedAt"`
	Selection ModelSelection     `json:"selection"`
	Usage     ModelRequestTotals `json:"usage"`
	LeadUsage ModelRequestTotals `json:"leadUsage"`
}

type TeamMember struct {
	Tools         []string           `json:"tools,omitempty"`
	ID            string             `json:"id"`
	SessionID     string             `json:"sessionId"`
	Name          string             `json:"name"`
	Role          string             `json:"role"`
	Status        string             `json:"status"`
	Reason        string             `json:"reason,omitempty"`
	Profile       SubagentProfile    `json:"profile"`
	Selection     ModelSelection     `json:"selection"`
	ModelOverride *ModelSelection    `json:"modelOverride,omitempty"`
	Usage         ModelRequestTotals `json:"usage"`
}

type TeamTask struct {
	ID            string                 `json:"id"`
	Title         string                 `json:"title"`
	Description   string                 `json:"description,omitempty"`
	OwnerID       string                 `json:"ownerId,omitempty"`
	Status        string                 `json:"status"`
	Result        string                 `json:"result,omitempty"`
	DependsOn     []string               `json:"dependsOn,omitempty"`
	ModelOverride *ModelSelection        `json:"modelOverride,omitempty"`
	AcceptedModel *ModelSelection        `json:"acceptedModel,omitempty"`
	AcceptedRoute *VirtualRoute          `json:"acceptedRoute,omitempty"`
	ModelDecision *SubagentModelDecision `json:"modelDecision,omitempty"`
}

type TeamMessage struct {
	ID            string                 `json:"id"`
	From          string                 `json:"from"`
	To            string                 `json:"to"`
	Text          string                 `json:"text"`
	At            time.Time              `json:"at"`
	Delivered     []string               `json:"delivered,omitempty"`
	ModelDecision *SubagentModelDecision `json:"modelDecision,omitempty"`
}

type TeamCommand struct {
	TeamID     string                `json:"teamId,omitempty"`
	SessionID  string                `json:"sessionId,omitempty"`
	ProjectID  string                `json:"projectId,omitempty"`
	MessageID  string                `json:"messageId,omitempty"`
	Name       string                `json:"name,omitempty"`
	Goal       string                `json:"goal,omitempty"`
	Scope      string                `json:"scope,omitempty"`
	TemplateID string                `json:"templateId,omitempty"`
	MemberID   string                `json:"memberId,omitempty"`
	TaskID     string                `json:"taskId,omitempty"`
	To         string                `json:"to,omitempty"`
	Text       string                `json:"text,omitempty"`
	Action     string                `json:"action,omitempty"`
	CallID     string                `json:"callId,omitempty"`
	Template   *TeamTemplate         `json:"template,omitempty"`
	Member     *TeamMemberDefinition `json:"member,omitempty"`
	Task       *TeamTask             `json:"task,omitempty"`
}

func (c *TeamCommand) Clone() *TeamCommand {
	if c == nil {
		return nil
	}
	result := *c
	if c.Template != nil {
		template := CloneTeamTemplate(*c.Template)
		result.Template = &template
	}
	result.Member = copyPointer(c.Member)
	if c.Task != nil {
		task := *c.Task
		task.DependsOn = slices.Clone(task.DependsOn)
		task.ModelOverride = copyPointer(task.ModelOverride)
		task.AcceptedModel = copyPointer(task.AcceptedModel)
		task.AcceptedRoute = cloneAcceptedRoute(task.AcceptedRoute)
		task.ModelDecision = copyPointer(task.ModelDecision)
		result.Task = &task
	}
	return &result
}

func CloneTeamTemplate(template TeamTemplate) TeamTemplate {
	template.Members = slices.Clone(template.Members)
	return template
}

func CloneTeamRun(team TeamRun) TeamRun {
	team.Template = CloneTeamTemplate(team.Template)
	team.Members = slices.Clone(team.Members)
	for i := range team.Members {
		team.Members[i].Profile = CloneSubagentProfiles([]SubagentProfile{team.Members[i].Profile})[0]
		team.Members[i].Tools = slices.Clone(team.Members[i].Tools)
		team.Members[i].ModelOverride = copyPointer(team.Members[i].ModelOverride)
	}
	team.Tasks = slices.Clone(team.Tasks)
	for i := range team.Tasks {
		team.Tasks[i].DependsOn = slices.Clone(team.Tasks[i].DependsOn)
		team.Tasks[i].ModelOverride = copyPointer(team.Tasks[i].ModelOverride)
		team.Tasks[i].AcceptedModel = copyPointer(team.Tasks[i].AcceptedModel)
		team.Tasks[i].AcceptedRoute = cloneAcceptedRoute(team.Tasks[i].AcceptedRoute)
		team.Tasks[i].ModelDecision = copyPointer(team.Tasks[i].ModelDecision)
	}
	team.Messages = slices.Clone(team.Messages)
	for i := range team.Messages {
		team.Messages[i].Delivered = slices.Clone(team.Messages[i].Delivered)
		team.Messages[i].ModelDecision = copyPointer(team.Messages[i].ModelDecision)
	}
	return team
}

func cloneAcceptedRoute(route *VirtualRoute) *VirtualRoute {
	if route == nil {
		return nil
	}
	cloned := *route
	cloned.Members = slices.Clone(route.Members)
	return &cloned
}

func cloneTeams(snapshot *Snapshot) {
	snapshot.TeamRuns = slices.Clone(snapshot.TeamRuns)
	for i := range snapshot.TeamRuns {
		snapshot.TeamRuns[i] = CloneTeamRun(snapshot.TeamRuns[i])
	}
	snapshot.TeamTemplates = slices.Clone(snapshot.TeamTemplates)
	for i := range snapshot.TeamTemplates {
		snapshot.TeamTemplates[i] = CloneTeamTemplate(snapshot.TeamTemplates[i])
	}
	if snapshot.TeamTemplateChoices != nil {
		choices := make(map[string][]TeamTemplate, len(snapshot.TeamTemplateChoices))
		for scope, rows := range snapshot.TeamTemplateChoices {
			choices[scope] = slices.Clone(rows)
			for i := range choices[scope] {
				choices[scope][i] = CloneTeamTemplate(choices[scope][i])
			}
		}
		snapshot.TeamTemplateChoices = choices
	}
}

func TeamTemplateChoiceScope(sessionID, projectID string) string {
	if sessionID != "" {
		return "session:" + sessionID
	}
	return "project:" + projectID
}
