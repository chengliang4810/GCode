package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

// teamToolNames is kept in model-facing order. TeamCreate is only exposed for
// a lead run that has an explicit user authorization; the other tools become
// useful immediately after that call and therefore are exposed in the same
// model turn.
var teamToolNames = []string{"TeamCreate", "Agent", "TeamTask", "SendMessage", "TeamFinish"}

var (
	teamChineseCommandPattern = regexp.MustCompile(`(?:组队|组(?:一个|一支|个)?(?:多智能体|智能体|代理)?(?:团队|小队|队伍)|组建(?:一个|一支|个)?(?:多智能体|智能体|代理)?(?:团队|小队|队伍)|创建(?:一个|一支|个)?(?:多智能体|智能体|代理)?(?:团队|小队|队伍)|启动(?:一个|一支|个)?(?:多智能体|智能体|代理)?(?:团队|小队|队伍)|搭建(?:一个|一支|个)?(?:多智能体|智能体|代理)?(?:团队|小队|队伍))`)
	teamEnglishCommandPattern = regexp.MustCompile(`\b(?:start|create|form|assemble|spawn|build|launch|organize|use)\s+(?:(?:a|an|the)\s+)?(?:(?:multi[- ]?agent|agent)\s+)?teams?\b`)
	teamUpPattern             = regexp.MustCompile(`\b(?:let['’]?s\s+)?team[- ]up\b`)
	teamEnglishQuestion       = regexp.MustCompile(`^(?:how|why|when|where|what|which|can|could|would|will|should|do|did|are|is|may|might)\b`)
	teamEnglishNegation       = regexp.MustCompile(`(?:\b(?:don't|dont|do not|cannot|can't|cant|never|without|not|no|avoid|refuse|shouldn't|should not|wouldn't|would not|won't|will not)\b)[^.!?]{0,40}$`)
	teamChineseNegation       = regexp.MustCompile(`(?:不要|别|不必|无需|无须|不用|不需要|禁止|不能|不想|避免|没有|勿)[^。！？!?]{0,24}$`)
)

// teamModelTool is a deliberately small adapter around typed team commands.
// Team state remains owned by Engine; the tool only parses model arguments and
// turns the resulting command into a model-visible JSON projection.
type teamModelTool struct {
	engine  *Engine
	session contracts.Session
	run     *activeRun
	name    string
}

var _ agent.Tool = teamModelTool{}

// teamTools adds team tools only to an explicitly authorized lead run or to a
// live team member run. Ordinary runs keep their original tools, including the
// regular Agent delegation tool, and cannot create a team accidentally.
func (e *Engine) teamTools(session contracts.Session, run *activeRun, tools []agent.Tool) []agent.Tool {
	result := slices.Clone(tools)
	if run == nil {
		return result
	}

	e.mu.Lock()
	intent := teamPromptIntent(run.teamInput)
	run.teamIntent = intent
	team := e.executingTeamLocked(session.ID)
	teamCreateRecovery := team != nil && e.pendingTeamCreateLocked(session.ID)
	if intent {
		run.teamAuthorized = true
	}
	// A GUI-created TeamRun is already an explicit authorization. Member
	// sessions are authorized only while their own team still exists.
	authorized := run.teamAuthorized
	if session.TeamID != "" {
		authorized = team != nil
	} else if team != nil {
		authorized = true
		run.teamAuthorized = true
	}
	e.mu.Unlock()

	if !authorized {
		// Keep ordinary delegation intact, but never pass a reserved team
		// command through an unauthorized filter invocation (for example when a
		// plugin supplied a stale tool list from a previous team turn).
		return slices.DeleteFunc(result, func(tool agent.Tool) bool {
			switch tool.Definition().Name {
			case "TeamCreate", "TeamTask", "SendMessage", "TeamFinish":
				return true
			default:
				return false
			}
		})
	}

	// A team member must never inherit the generic Agent tool. A lead gets a
	// team-aware Agent whose schema requires the exact team ID. Remove any
	// previously installed tools with these reserved names so an MCP/plugin
	// collision cannot bypass the scope checks below.
	result = slices.DeleteFunc(result, func(tool agent.Tool) bool {
		name := tool.Definition().Name
		if session.TeamID != "" {
			return name == "Agent" || name == "TeamCreate" || name == "TeamTask" ||
				name == "SendMessage" || name == "TeamFinish"
		}
		return name == "TeamCreate" || name == "Agent" || name == "TeamTask" ||
			name == "SendMessage" || name == "TeamFinish"
	})

	if session.TeamID != "" {
		for _, name := range []string{"TeamTask", "SendMessage"} {
			result = append(result, teamModelTool{engine: e, session: session, run: run, name: name})
		}
		return result
	}

	if team == nil || teamCreateRecovery {
		result = append(result, teamModelTool{engine: e, session: session, run: run, name: "TeamCreate"})
	}
	for _, name := range teamToolNames[1:] {
		result = append(result, teamModelTool{engine: e, session: session, run: run, name: name})
	}
	return result
}

// teamPromptIntent recognizes an explicit request for a team without treating
// normal delegation language as authorization. The GUI path authorizes a run
// by creating its TeamRun before the worker reaches this function.
func teamPromptIntent(text string) bool {
	trimmed := strings.TrimSpace(text)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "skill team-creator") || strings.HasPrefix(lower, "skill skill:team-creator") {
		// Runtime skill output is instructions, not a fresh user authorization.
		return false
	}
	if isExplicitTeamCreatorCommand(trimmed) {
		// /team-creator is a resource command for editing a reusable Markdown
		// template. Its arguments must never authorize a live team by accident.
		return false
	}
	text = strings.ToLower(strings.TrimSpace(maskTeamPromptLiterals(text)))
	if text == "" {
		return false
	}
	// A question is not an authorization. This deliberately errs on the side of
	// requiring a second, imperative turn instead of turning an explanation or a
	// quoted example into a team run.
	if strings.ContainsAny(text, "?？") {
		return false
	}
	if teamEnglishQuestion.MatchString(text) || strings.HasPrefix(text, "请问") ||
		strings.HasPrefix(text, "能否") || strings.HasPrefix(text, "能不能") ||
		strings.HasPrefix(text, "可否") || strings.HasPrefix(text, "是否") ||
		strings.HasPrefix(text, "怎么") || strings.HasPrefix(text, "如何") ||
		strings.HasPrefix(text, "为什么") {
		return false
	}
	for _, pattern := range []*regexp.Regexp{teamChineseCommandPattern, teamEnglishCommandPattern, teamUpPattern} {
		locations := pattern.FindAllStringIndex(text, -1)
		for _, location := range locations {
			if !teamPromptNegated(text[:location[0]]) {
				return true
			}
		}
	}
	return false
}

func teamPromptNegated(prefix string) bool {
	prefix = strings.TrimSpace(prefix)
	return teamEnglishNegation.MatchString(prefix) || teamChineseNegation.MatchString(prefix) || strings.HasSuffix(prefix, "不")
}

// maskTeamPromptLiterals removes code and quoted examples before intent
// matching. A model must not be able to activate team tools merely because the
// user pasted documentation such as `create an agent team`.
func maskTeamPromptLiterals(text string) string {
	runes := []rune(text)
	masked := make([]rune, 0, len(runes))
	var quote rune
	code := false
	for index, current := range runes {
		if code {
			if current == '`' {
				code = false
			}
			masked = append(masked, ' ')
			continue
		}
		if quote != 0 {
			if current == quote {
				quote = 0
			}
			masked = append(masked, ' ')
			continue
		}
		if current == '`' {
			code = true
			masked = append(masked, ' ')
			continue
		}
		if end := teamPromptQuoteEnd(current, runes, index); end != 0 {
			quote = end
			masked = append(masked, ' ')
			continue
		}
		masked = append(masked, current)
	}
	return string(masked)
}

func teamPromptQuoteEnd(current rune, text []rune, index int) rune {
	switch current {
	case '"':
		return '"'
	case '\'':
		// Do not mistake the apostrophe in an English contraction for a quote.
		if index > 0 && index+1 < len(text) && unicode.IsLetter(text[index-1]) && unicode.IsLetter(text[index+1]) {
			return 0
		}
		return '\''
	case '“':
		return '”'
	case '‘':
		return '’'
	case '「':
		return '」'
	case '『':
		return '』'
	case '《':
		return '》'
	default:
		return 0
	}
}

func (t teamModelTool) Definition() model.Tool {
	text := func(description string) any {
		return map[string]any{"type": "string", "description": description}
	}
	teamID := map[string]any{
		"type":        "string",
		"description": "Exact team_id returned by TeamCreate or the team workspace.",
	}
	switch t.name {
	case "TeamCreate":
		return model.Tool{
			Name:        t.name,
			Description: "Create one durable agent team after the user explicitly requested team work. Returns the exact team_id for every later team tool.",
			Parameters: teamToolSchema(map[string]any{
				"name":        text("Short team name"),
				"goal":        text("The shared team goal"),
				"scope":       text("Optional scope or workspace boundary"),
				"template_id": text("Optional saved team template ID"),
				"members": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type":                 "object",
						"additionalProperties": false,
						"properties": map[string]any{
							"name":       text("Member name"),
							"role":       text("Member role"),
							"profile_id": text("Configured subagent profile ID"),
						},
						"required": []string{"name", "role", "profile_id"},
					},
				},
			}, "name", "goal"),
		}
	case "Agent":
		return model.Tool{
			Name:        t.name,
			Description: "Add one member to the existing team and start its isolated subagent session. The explicit team_id is mandatory; this tool never creates a team.",
			Parameters: teamToolSchema(map[string]any{
				"team_id":       teamID,
				"description":   text("Short member task title"),
				"prompt":        text("Complete instructions for the member"),
				"subagent_type": text("Configured subagent profile ID; defaults to general-purpose"),
				"model":         text("Virtual route name or alias explicitly requested by the user for this member, or inherit."),
				"effort":        map[string]any{"type": "string", "enum": subagentEffortIDs, "description": "Effort explicitly requested by the user."},
				"run_in_background": map[string]any{
					"type":        "boolean",
					"description": "Accepted for parity with Agent delegation; team members always run independently.",
				},
			}, "team_id", "description", "prompt"),
		}
	case "TeamTask":
		description := "Create, list, claim, update, or complete a task in the explicitly named team. " +
			"If a user explicitly requests a route or effort for one member, put owner_id, model and effort on that task. " +
			"Use set_member_model only when the user explicitly asks to change that member's later tasks in this team. " +
			"Report any model or effort adjustment in the task result to the user."
		if t.run != nil && t.session.TeamMemberID == "" {
			description += "\n" + subagentRouteCatalog(t.run.routes, t.run.providers)
		}
		return model.Tool{
			Name:        t.name,
			Description: description,
			Parameters: teamToolSchema(map[string]any{
				"team_id":     teamID,
				"action":      map[string]any{"type": "string", "enum": []string{"add", "create", "list", "claim", "update", "complete", "block", "retry", "cancel", "set_member_model"}},
				"task_id":     text("Task ID for an update or completion"),
				"title":       text("Task title"),
				"description": text("Task instructions"),
				"owner_id":    text("Member ID that owns the task"),
				"status":      text("Task status"),
				"result":      text("Task result or completion report"),
				"depends_on":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"model":       text("Virtual route name or alias explicitly chosen by the user for this member, or inherit."),
				"effort":      map[string]any{"type": "string", "enum": subagentEffortIDs, "description": "Effort explicitly requested by the user."},
			}, "team_id"),
		}
	case "SendMessage":
		return model.Tool{
			Name:        t.name,
			Description: "Send a coordination message to one member or broadcast to the explicitly named team. Use '*' for all members.",
			Parameters: teamToolSchema(map[string]any{
				"team_id": teamID,
				"to":      text("Member ID, or * for broadcast"),
				"text":    text("Message body"),
			}, "team_id", "to", "text"),
		}
	default:
		return model.Tool{
			Name:        "TeamFinish",
			Description: "Finish the current team with a concise summary. Only the lead can finish a team.",
			Parameters: teamToolSchema(map[string]any{
				"team_id": teamID,
				"summary": text("Final team summary"),
				"reason":  text("Optional finish reason"),
			}, "team_id", "summary"),
		}
	}
}

func teamToolSchema(properties map[string]any, required ...string) map[string]any {
	schema := map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func (t teamModelTool) Concurrent() bool { return false }

func (t teamModelTool) Execute(ctx context.Context, _ string, raw json.RawMessage) (model.ToolOutput, error) {
	if err := ctx.Err(); err != nil {
		return model.ToolOutput{}, err
	}
	switch t.name {
	case "TeamCreate":
		return t.create(ctx, raw)
	case "Agent":
		return t.addMember(ctx, raw)
	case "TeamTask":
		return t.task(ctx, raw)
	case "SendMessage":
		return t.send(ctx, raw)
	case "TeamFinish":
		return t.finish(ctx, raw)
	default:
		return model.ToolOutput{}, fmt.Errorf("unknown team tool %q", t.name)
	}
}

type teamCreateInput struct {
	Name       string            `json:"name"`
	Goal       string            `json:"goal"`
	Scope      string            `json:"scope"`
	TemplateID string            `json:"template_id"`
	Members    []teamMemberInput `json:"members"`
}

type teamMemberInput struct {
	Name      string `json:"name"`
	Role      string `json:"role"`
	ProfileID string `json:"profile_id"`
}

func (t teamModelTool) create(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
	var input teamCreateInput
	if err := decodeTeamTool(raw, &input); err != nil {
		return model.ToolOutput{}, err
	}
	input.Name, input.Goal = strings.TrimSpace(input.Name), strings.TrimSpace(input.Goal)
	if input.Name == "" || input.Goal == "" {
		return model.ToolOutput{}, errors.New("name and goal are required")
	}
	callID := t.callID(raw)
	replay := t.teamCreateReplay(callID)
	if replay == nil {
		if err := t.requireTeamAuthorization(); err != nil {
			return model.ToolOutput{}, err
		}
	} else {
		data := teamData(*replay)
		data["call_id"], data["replayed"] = callID, true
		return teamJSONOutput(data)
	}
	if err := t.ensureNoCurrentTeam(); err != nil {
		return model.ToolOutput{}, err
	}
	command := &contracts.TeamCommand{
		SessionID: t.session.ID, ProjectID: t.session.ProjectID, MessageID: t.messageID(),
		Name: input.Name, Goal: input.Goal, Scope: input.Scope, TemplateID: input.TemplateID,
		CallID: callID,
	}
	if len(input.Members) > 0 {
		members := make([]contracts.TeamMemberDefinition, 0, len(input.Members))
		for _, member := range input.Members {
			members = append(members, contracts.TeamMemberDefinition{Name: member.Name, Role: member.Role, ProfileID: member.ProfileID})
		}
		command.Template = &contracts.TeamTemplate{Name: input.Name, Scope: input.Scope, Members: members}
	}
	if err := t.executeCommand(ctx, "team.create", command); err != nil {
		return model.ToolOutput{}, err
	}
	team := t.findTeamByLeader()
	if team == nil {
		return model.ToolOutput{}, errors.New("team was created but its state is unavailable")
	}
	data := teamData(*team)
	data["call_id"] = callID
	return teamJSONOutput(data)
}

type teamAgentInput struct {
	TeamID          string `json:"team_id"`
	Description     string `json:"description"`
	Prompt          string `json:"prompt"`
	SubagentType    string `json:"subagent_type"`
	RunInBackground bool   `json:"run_in_background"`
	Model           string `json:"model"`
	Effort          string `json:"effort"`
}

func (t teamModelTool) addMember(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
	var input teamAgentInput
	if err := decodeTeamTool(raw, &input); err != nil {
		return model.ToolOutput{}, err
	}
	input.TeamID, input.Description, input.Prompt = strings.TrimSpace(input.TeamID), strings.TrimSpace(input.Description), strings.TrimSpace(input.Prompt)
	if input.TeamID == "" || input.Description == "" || input.Prompt == "" {
		return model.ToolOutput{}, errors.New("team_id, description and prompt are required")
	}
	if input.SubagentType == "" {
		input.SubagentType = "general-purpose"
	}
	if err := t.requireTeam(input.TeamID); err != nil {
		return model.ToolOutput{}, err
	}
	t.engine.mu.Lock()
	intent, err := t.run.authorizedModelIntent(input.Model, input.Effort, input.Description)
	t.engine.mu.Unlock()
	if err != nil {
		return model.ToolOutput{}, err
	}
	if intent.lasting {
		return model.ToolOutput{}, errors.New("use TeamTask set_member_model for future tasks in a team")
	}
	callID := t.callID(raw)
	command := &contracts.TeamCommand{
		TeamID: input.TeamID, SessionID: t.session.ID, ProjectID: t.session.ProjectID,
		MessageID: t.messageID(), Name: input.Description, Goal: input.Prompt,
		Text: input.Prompt, Action: "member", CallID: callID,
		Member: &contracts.TeamMemberDefinition{Name: input.Description, Role: input.SubagentType, ProfileID: input.SubagentType},
	}
	if intent.target != "" {
		selection := intent.selection(t.run.routes)
		command.Task = &contracts.TeamTask{ModelOverride: &selection}
	}
	if err := t.executeCommand(ctx, "team.create", command); err != nil {
		return model.ToolOutput{}, err
	}
	if intent.target != "" {
		t.engine.mu.Lock()
		t.run.consumeModelIntent(intent)
		t.engine.mu.Unlock()
	}
	team := t.findTeam(input.TeamID)
	if team == nil {
		return model.ToolOutput{}, errors.New("team member was added but its state is unavailable")
	}
	var member *contracts.TeamMember
	for i := len(team.Members) - 1; i >= 0; i-- {
		if team.Members[i].Name == input.Description {
			copy := team.Members[i]
			member = &copy
			break
		}
	}
	data := teamData(*team)
	if member != nil {
		data["member"] = map[string]string{"id": member.ID, "name": member.Name, "role": member.Role, "status": member.Status}
	}
	data["call_id"] = callID
	return teamJSONOutput(data)
}

type teamTaskInput struct {
	TeamID      string   `json:"team_id"`
	Action      string   `json:"action"`
	TaskID      string   `json:"task_id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	OwnerID     string   `json:"owner_id"`
	Status      string   `json:"status"`
	Result      string   `json:"result"`
	DependsOn   []string `json:"depends_on"`
	Model       string   `json:"model"`
	Effort      string   `json:"effort"`
}

func (t teamModelTool) task(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
	var input teamTaskInput
	if err := decodeTeamTool(raw, &input); err != nil {
		return model.ToolOutput{}, err
	}
	input.TeamID = strings.TrimSpace(input.TeamID)
	if err := t.requireTeam(input.TeamID); err != nil {
		return model.ToolOutput{}, err
	}
	input.Action = strings.ToLower(strings.TrimSpace(input.Action))
	if input.Action == "" {
		switch {
		case strings.TrimSpace(input.Title) != "":
			input.Action = "add"
		case input.TaskID != "" || input.Status != "" || input.Result != "":
			input.Action = "update"
		default:
			input.Action = "list"
		}
	}
	if input.Action == "create" {
		input.Action = "add"
	}
	intent, ownerID, err := t.teamTaskModelIntent(input)
	if err != nil {
		return model.ToolOutput{}, err
	}
	input.OwnerID = ownerID
	task := &contracts.TeamTask{
		ID: input.TaskID, Title: strings.TrimSpace(input.Title), Description: strings.TrimSpace(input.Description),
		OwnerID: strings.TrimSpace(input.OwnerID), Status: strings.TrimSpace(input.Status), Result: input.Result,
		DependsOn: slices.Clone(input.DependsOn),
	}
	if intent.target != "" {
		selection := intent.selection(t.run.routes)
		task.ModelOverride = &selection
	}
	callID := t.callID(raw)
	command := &contracts.TeamCommand{
		TeamID: input.TeamID, SessionID: t.session.ID, ProjectID: t.session.ProjectID,
		MessageID: t.messageID(), TaskID: input.TaskID, MemberID: input.OwnerID, Action: input.Action, CallID: callID,
	}
	if input.Action == "list" {
		team := t.findTeam(input.TeamID)
		if team == nil {
			return model.ToolOutput{}, errors.New("team task list is unavailable")
		}
		data := teamData(*team)
		data["action"], data["call_id"] = "list", callID
		return teamJSONOutput(data)
	}
	if input.Action != "list" {
		command.Task = task
	}
	if input.Action == "complete" || input.Action == "block" {
		command.Text = input.Result
	}
	if err := t.executeCommand(ctx, "team.task", command); err != nil {
		return model.ToolOutput{}, err
	}
	if intent.target != "" {
		t.engine.mu.Lock()
		t.run.consumeModelIntent(intent)
		t.engine.mu.Unlock()
	}
	team := t.findTeam(input.TeamID)
	if team == nil {
		return model.ToolOutput{}, errors.New("team task completed but its state is unavailable")
	}
	data := teamData(*team)
	data["action"], data["call_id"] = input.Action, callID
	if task := findTeamTask(team.Tasks, input.TaskID, input.Title); task != nil {
		data["task"] = teamTaskToolData(*task)
	}
	return teamJSONOutput(data)
}

type teamMessageInput struct {
	TeamID string `json:"team_id"`
	To     string `json:"to"`
	Text   string `json:"text"`
}

func (t teamModelTool) send(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
	var input teamMessageInput
	if err := decodeTeamTool(raw, &input); err != nil {
		return model.ToolOutput{}, err
	}
	input.TeamID, input.To, input.Text = strings.TrimSpace(input.TeamID), strings.TrimSpace(input.To), strings.TrimSpace(input.Text)
	if input.TeamID == "" || input.To == "" || input.Text == "" {
		return model.ToolOutput{}, errors.New("team_id, to and text are required")
	}
	if err := t.requireTeam(input.TeamID); err != nil {
		return model.ToolOutput{}, err
	}
	callID := t.callID(raw)
	command := &contracts.TeamCommand{
		TeamID: input.TeamID, SessionID: t.session.ID, ProjectID: t.session.ProjectID,
		MessageID: t.messageID(), To: input.To, Text: input.Text, CallID: callID,
	}
	if err := t.executeCommand(ctx, "team.send", command); err != nil {
		return model.ToolOutput{}, err
	}
	team := t.findTeam(input.TeamID)
	if team == nil {
		return model.ToolOutput{}, errors.New("team message sent but its state is unavailable")
	}
	data := teamData(*team)
	data["call_id"] = callID
	for i := len(team.Messages) - 1; i >= 0; i-- {
		message := team.Messages[i]
		if message.Text == input.Text && (message.To == input.To || message.To == "*") {
			data["message"] = message
			break
		}
	}
	return teamJSONOutput(data)
}

type teamFinishInput struct {
	TeamID  string `json:"team_id"`
	Summary string `json:"summary"`
	Reason  string `json:"reason"`
}

func (t teamModelTool) finish(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
	var input teamFinishInput
	if err := decodeTeamTool(raw, &input); err != nil {
		return model.ToolOutput{}, err
	}
	input.TeamID, input.Summary, input.Reason = strings.TrimSpace(input.TeamID), strings.TrimSpace(input.Summary), strings.TrimSpace(input.Reason)
	if input.TeamID == "" || input.Summary == "" {
		return model.ToolOutput{}, errors.New("team_id and summary are required")
	}
	if t.session.TeamID != "" {
		return model.ToolOutput{}, errors.New("only the team lead can finish a team")
	}
	callID := t.callID(raw)
	if team := t.teamFinishReplay(input.TeamID, callID); team != nil {
		data := teamData(*team)
		data["call_id"], data["summary"], data["replayed"] = callID, input.Summary, true
		return teamJSONOutput(data)
	}
	if err := t.requireTeam(input.TeamID); err != nil {
		return model.ToolOutput{}, err
	}
	command := &contracts.TeamCommand{
		TeamID: input.TeamID, SessionID: t.session.ID, ProjectID: t.session.ProjectID,
		MessageID: t.messageID(), Text: input.Summary, Action: "finish", CallID: callID,
	}
	if input.Reason != "" {
		command.Scope = input.Reason
	}
	if err := t.executeCommand(ctx, "team.end", command); err != nil {
		return model.ToolOutput{}, err
	}
	team := t.findTeam(input.TeamID)
	if team == nil {
		return model.ToolOutput{}, errors.New("team finished but its state is unavailable")
	}
	data := teamData(*team)
	data["call_id"], data["summary"] = callID, input.Summary
	return teamJSONOutput(data)
}

func decodeTeamTool(raw json.RawMessage, destination any) error {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	return nil
}

func (t teamModelTool) executeCommand(ctx context.Context, kind string, team *contracts.TeamCommand) error {
	return t.engine.Execute(ctx, contracts.Command{Kind: kind, SessionID: t.session.ID, ProjectID: t.session.ProjectID, Team: team})
}

func (t teamModelTool) requireTeamAuthorization() error {
	if t.session.TeamID != "" {
		return errors.New("team members cannot create another team")
	}
	t.engine.mu.Lock()
	defer t.engine.mu.Unlock()
	if t.run == nil || !t.run.teamAuthorized && !teamPromptIntent(t.run.teamInput) {
		return errors.New("team creation requires explicit user authorization")
	}
	return nil
}

func (t teamModelTool) ensureNoCurrentTeam() error {
	t.engine.mu.Lock()
	defer t.engine.mu.Unlock()
	if team := t.engine.executingTeamLocked(t.session.ID); team != nil {
		return fmt.Errorf("team %q already exists for this conversation", team.ID)
	}
	return nil
}

// teamCreateReplay returns the already-created team for a model call that was
// interrupted after the command was applied but before its tool result was
// persisted. The transaction receipt is the durable proof that this stable
// model call ID already mutated team state; a pending model call alone is not
// sufficient because the first execution also has a pending call.
func (t teamModelTool) teamCreateReplay(callID string) *contracts.TeamRun {
	if callID == "" {
		return nil
	}
	t.engine.mu.Lock()
	defer t.engine.mu.Unlock()
	checkpoint, ok := t.engine.teamCheckpoints[t.session.ID]
	if !ok || !checkpoint.Receipts["team.create\x00"+callID] {
		return nil
	}
	for index := len(t.engine.state.TeamRuns) - 1; index >= 0; index-- {
		team := t.engine.state.TeamRuns[index]
		if team.SessionID != t.session.ID {
			continue
		}
		copy := contracts.CloneTeamRun(team)
		return &copy
	}
	return nil
}

func (t teamModelTool) teamFinishReplay(teamID, callID string) *contracts.TeamRun {
	if teamID == "" || callID == "" {
		return nil
	}
	t.engine.mu.Lock()
	defer t.engine.mu.Unlock()
	checkpoint, ok := t.engine.teamCheckpoints[t.session.ID]
	if !ok || !checkpoint.Receipts["team.end\x00"+callID] {
		return nil
	}
	for index := len(t.engine.state.TeamRuns) - 1; index >= 0; index-- {
		team := t.engine.state.TeamRuns[index]
		if team.ID != teamID || team.SessionID != t.session.ID {
			continue
		}
		copy := contracts.CloneTeamRun(team)
		return &copy
	}
	return nil
}

func (t teamModelTool) requireTeam(teamID string) error {
	if teamID == "" {
		return errors.New("team_id is required")
	}
	t.engine.mu.Lock()
	defer t.engine.mu.Unlock()
	team := t.engine.executingTeamLocked(t.session.ID)
	if team == nil {
		return errors.New("team is not available for this session")
	}
	if team.ID != teamID {
		return errors.New("team_id does not belong to this session")
	}
	return nil
}

func (t teamModelTool) callID(raw json.RawMessage) string {
	t.engine.mu.Lock()
	if t.run != nil && t.run.teamCallID != "" {
		callID := t.run.teamCallID
		t.engine.mu.Unlock()
		return callID
	}
	t.engine.mu.Unlock()
	return "team-call-" + contentDigest(t.name+"\x00"+string(raw))
}

func (t teamModelTool) messageID() string {
	t.engine.mu.Lock()
	defer t.engine.mu.Unlock()
	if t.run != nil && t.run.teamMessageID != "" {
		return t.run.teamMessageID
	}
	return ""
}

func (t teamModelTool) findTeam(teamID string) *contracts.TeamRun {
	t.engine.mu.Lock()
	defer t.engine.mu.Unlock()
	for i := len(t.engine.state.TeamRuns) - 1; i >= 0; i-- {
		if t.engine.state.TeamRuns[i].ID == teamID {
			team := contracts.CloneTeamRun(t.engine.state.TeamRuns[i])
			if t.session.TeamID != "" {
				memberID := t.session.TeamMemberID
				if memberID == "" {
					team.Messages = nil
				} else {
					team.Messages = slices.DeleteFunc(team.Messages, func(message contracts.TeamMessage) bool {
						return message.From != memberID && message.To != memberID && message.To != "*"
					})
				}
			}
			return &team
		}
	}
	return nil
}

func (t teamModelTool) findTeamByLeader() *contracts.TeamRun {
	t.engine.mu.Lock()
	defer t.engine.mu.Unlock()
	for i := len(t.engine.state.TeamRuns) - 1; i >= 0; i-- {
		if t.engine.state.TeamRuns[i].SessionID == t.session.ID {
			team := contracts.CloneTeamRun(t.engine.state.TeamRuns[i])
			return &team
		}
	}
	return nil
}

func teamData(team contracts.TeamRun) map[string]any {
	type rosterEntry struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Role   string `json:"role"`
		Status string `json:"status"`
	}
	roster := make([]rosterEntry, 0, len(team.Members))
	for _, member := range team.Members {
		roster = append(roster, rosterEntry{ID: member.ID, Name: member.Name, Role: member.Role, Status: member.Status})
	}
	tasks := slices.Clone(team.Tasks)
	for i, task := range tasks {
		tasks[i] = teamTaskToolData(task)
	}
	return map[string]any{
		"ok": true, "team_id": team.ID, "message_id": team.MessageID,
		"name": team.Name, "goal": team.Goal, "status": team.Status,
		"reason": team.Reason, "summary": team.Summary,
		"members": roster, "tasks": tasks, "messages": team.Messages,
	}
}

func teamTaskToolData(task contracts.TeamTask) contracts.TeamTask {
	task.ModelOverride, task.AcceptedModel, task.AcceptedRoute = nil, nil, nil
	return task
}

func findTeamTask(tasks []contracts.TeamTask, taskID, title string) *contracts.TeamTask {
	for i := len(tasks) - 1; i >= 0; i-- {
		if taskID != "" && tasks[i].ID == taskID || taskID == "" && title != "" && tasks[i].Title == title {
			task := tasks[i]
			return &task
		}
	}
	return nil
}

func teamJSONOutput(data map[string]any) (model.ToolOutput, error) {
	encoded, err := json.Marshal(data)
	if err != nil {
		return model.ToolOutput{}, fmt.Errorf("encode team tool result: %w", err)
	}
	return model.ToolOutput{Text: string(encoded), Data: data}, nil
}
