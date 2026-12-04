package engine

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
)

const (
	teamStatusActive   = "active"
	teamStatusPaused   = "paused"
	teamStatusFinished = "finished"
	teamStatusEnded    = "ended"

	teamMemberIdle    = "idle"
	teamMemberRunning = "running"
	teamMemberWaiting = "waiting"
	teamMemberBlocked = "blocked"

	teamTaskPending   = "pending"
	teamTaskRunning   = "running"
	teamTaskCompleted = "completed"
	teamTaskBlocked   = "blocked"
	teamTaskCancelled = "cancelled"
)

// teamCommandLocked mutates only domain state. The command coordinator owns
// the transaction commit, so every branch marks the leader dirty before it
// returns and never performs model work while the command is being decoded.
func (e *Engine) teamCommandLocked(command contracts.Command) error {
	if command.Team == nil {
		return errors.New("team payload is required")
	}
	teamCommand := *command.Team
	switch command.Kind {
	case "team.template.list":
		return e.teamTemplateListLocked(teamCommand)
	case "team.template.save":
		return e.teamTemplateSaveCommandLocked(teamCommand)
	case "team.template.delete":
		return e.teamTemplateDeleteCommandLocked(teamCommand)
	case "team.create":
		return e.teamCreateLocked(teamCommand)
	case "team.pause":
		return e.teamPauseLocked(teamCommand)
	case "team.resume":
		return e.teamResumeLocked(teamCommand)
	case "team.end":
		return e.teamEndLocked(teamCommand)
	case "team.send":
		return e.teamSendLocked(teamCommand)
	case "team.task":
		return e.teamTaskCommandLocked(teamCommand)
	case "team.resolve":
		return e.teamResolveLocked(teamCommand)
	default:
		return fmt.Errorf("unknown team command %q", command.Kind)
	}
}

func (e *Engine) teamTemplateListLocked(command contracts.TeamCommand) error {
	projectID := e.teamCommandProjectIDLocked(command)
	templates, err := e.discoverTeamTemplatesLocked(projectID, command.Scope, command.SessionID)
	if err != nil {
		return err
	}
	e.state.TeamTemplates = templates
	return nil
}

func (e *Engine) teamTemplateSaveCommandLocked(command contracts.TeamCommand) error {
	if command.Template == nil {
		return errors.New("team template is required")
	}
	template := contracts.CloneTeamTemplate(*command.Template)
	projectID := e.teamCommandProjectIDLocked(command)
	if template.ProjectID == "" {
		template.ProjectID = projectID
	}
	if template.Scope == "" {
		template.Scope = command.Scope
	}
	if err := e.saveTeamTemplateLocked(template, command.SessionID); err != nil {
		return err
	}
	templates, err := e.discoverTeamTemplatesLocked(projectID, command.Scope, command.SessionID)
	if err != nil {
		return err
	}
	e.state.TeamTemplates = templates
	return nil
}

func (e *Engine) teamTemplateDeleteCommandLocked(command contracts.TeamCommand) error {
	projectID := e.teamCommandProjectIDLocked(command)
	template := contracts.TeamTemplate{ID: command.TemplateID, ProjectID: projectID, Scope: command.Scope}
	if command.Template != nil {
		template = contracts.CloneTeamTemplate(*command.Template)
	}
	if template.ProjectID == "" {
		template.ProjectID = projectID
	}
	if template.Scope == "" {
		template.Scope = command.Scope
	}
	if template.ID == "" {
		return errors.New("team template ID is required")
	}
	if err := e.deleteTeamTemplateLocked(template, command.SessionID); err != nil {
		return err
	}
	templates, err := e.discoverTeamTemplatesLocked(projectID, command.Scope, command.SessionID)
	if err != nil {
		return err
	}
	e.state.TeamTemplates = templates
	return nil
}

func (e *Engine) teamCommandProjectIDLocked(command contracts.TeamCommand) string {
	if command.ProjectID != "" {
		return command.ProjectID
	}
	if command.SessionID != "" {
		if index := e.sessionIndex(command.SessionID); index >= 0 {
			return e.state.Sessions[index].ProjectID
		}
	}
	return ""
}

func (e *Engine) teamCreateLocked(command contracts.TeamCommand) error {
	if strings.TrimSpace(command.TeamID) != "" {
		action := strings.ToLower(strings.TrimSpace(command.Action))
		if command.Member == nil || action != "" && action != "member" {
			return errors.New("team member definition is required")
		}
		return e.teamAddMemberLocked(command)
	}
	leaderID := command.SessionID
	if leaderID == "" {
		return errors.New("team leader session is required")
	}
	index := e.sessionIndex(leaderID)
	if index < 0 {
		return errors.New("team leader session not found")
	}
	if err := e.ensureSessionDataLocked(leaderID); err != nil {
		return err
	}
	leader := e.state.Sessions[index]
	if !leader.TopLevel() || leader.Archived {
		return errors.New("only an active top-level conversation can lead a team")
	}
	if e.unfinishedTeamForLeaderLocked(leaderID) != nil {
		return errors.New("the team leader already has an unfinished team")
	}
	template, err := e.resolveTeamTemplateLocked(command, e.state.Sessions[index].ProjectID)
	if err != nil {
		return err
	}
	if len(template.Members) == 0 {
		return errors.New("team template needs at least one member")
	}
	profiles := e.teamProfilesLocked(leaderID)
	members := make([]contracts.TeamMember, 0, len(template.Members))
	seenNames := make(map[string]bool, len(template.Members))
	for _, definition := range template.Members {
		definition.Name = strings.TrimSpace(definition.Name)
		definition.Role = strings.TrimSpace(definition.Role)
		definition.ProfileID = strings.TrimSpace(definition.ProfileID)
		if definition.Name == "" || definition.ProfileID == "" || seenNames[definition.Name] {
			return errors.New("team member names must be nonempty and unique")
		}
		seenNames[definition.Name] = true
		profile, ok := teamProfile(profiles, definition.ProfileID)
		if !ok || profile.Disabled {
			return fmt.Errorf("team member profile %q is not configured", definition.ProfileID)
		}
		selection, err := teamMemberSelection(
			profile,
			definition,
		)
		if err != nil {
			return err
		}
		selection.ModelID = e.canonicalTeamModelKeyLocked(selection.ModelID)
		members = append(members, contracts.TeamMember{
			ID: id("member"), Name: definition.Name, Role: definition.Role, Status: teamMemberIdle,
			Profile: contracts.CloneSubagentProfiles([]contracts.SubagentProfile{profile})[0], Selection: selection,
		})
	}
	name := strings.TrimSpace(command.Name)
	if name == "" {
		name = template.Name
	}
	if name == "" {
		name = "Team"
	}
	projectID := command.ProjectID
	if projectID == "" {
		projectID = e.state.Sessions[index].ProjectID
	}
	now := time.Now()
	team := contracts.TeamRun{
		ID: id("team"), SessionID: leaderID, ProjectID: projectID, MessageID: command.MessageID,
		Name: name, Goal: strings.TrimSpace(command.Goal), Status: teamStatusActive,
		Members: members, Template: contracts.CloneTeamTemplate(template), CreatedAt: now, UpdatedAt: now,
		Selection: contracts.ModelSelection{ModelID: e.state.Sessions[index].ModelID, Reasoning: e.state.Sessions[index].ReasoningLevel},
	}
	// A GUI/remote create has no model call that can continue the leader turn.
	// Keep a durable lead-directed kickoff so the scheduler can start the lead
	// after the transaction commits. Model-created teams already have an active
	// leader run and carry a non-empty call ID, so they must not receive a
	// duplicate synthetic message.
	if strings.TrimSpace(command.CallID) == "" {
		kickoff := team.Goal
		if kickoff == "" {
			kickoff = "Coordinate the team and report the result."
		}
		team.Messages = append(team.Messages, contracts.TeamMessage{
			ID: id("team-message"), From: "user", To: "lead", Text: kickoff, At: now,
		})
	}
	if command.Task != nil {
		task := cloneTeamTask(*command.Task)
		if err := addTeamTask(&team, task); err != nil {
			return err
		}
	}
	e.state.TeamRuns = append(e.state.TeamRuns, team)
	// TeamCreate is normally executed by the currently running leader turn.
	// Bind that already-persisted run to the new team before the transaction
	// commits so usage, concurrency and recovery all see the same ownership.
	e.attachLeadRunToTeamLocked(team)
	e.teamChangedLocked(&e.state.TeamRuns[len(e.state.TeamRuns)-1])
	return nil
}

func (e *Engine) teamProfilesLocked(leaderID string) []contracts.SubagentProfile {
	if active := e.runs[leaderID]; active != nil && len(active.profiles) > 0 {
		profiles := contracts.CloneSubagentProfiles(active.profiles)
		return slices.DeleteFunc(profiles, func(profile contracts.SubagentProfile) bool {
			return !e.pluginComponentAvailable(profile.PluginComponentID)
		})
	}
	profiles := contracts.EffectiveSubagentProfiles(e.state.Settings.Subagents)
	index := e.sessionIndex(leaderID)
	if index < 0 || e.plugins == nil {
		return profiles
	}
	bundles, err := e.plugins.Bundles()
	if err != nil {
		return profiles
	}
	resources, err := e.prepareRuntimeResources(
		e.storage.ConfigDirectory(), e.state.Sessions[index], bundles, e.pluginConfig, profiles,
	)
	if err != nil || len(resources.profiles) == 0 {
		return profiles
	}
	return contracts.CloneSubagentProfiles(resources.profiles)
}

func (e *Engine) teamAddMemberLocked(command contracts.TeamCommand) error {
	team, err := e.requireTeamLocked(command.TeamID)
	if err != nil {
		return err
	}
	if team.Status != teamStatusActive {
		return errors.New("team is not active")
	}
	if command.SessionID == "" || command.SessionID != team.SessionID {
		return errors.New("only the team lead can add a member")
	}
	definition := *command.Member
	definition.Name, definition.Role, definition.ProfileID = strings.TrimSpace(definition.Name), strings.TrimSpace(definition.Role), strings.TrimSpace(definition.ProfileID)
	definition.Model, definition.Effort = strings.TrimSpace(definition.Model), strings.TrimSpace(definition.Effort)
	if definition.Name == "" || definition.ProfileID == "" {
		return errors.New("team member name and profile are required")
	}
	if slices.ContainsFunc(team.Members, func(member contracts.TeamMember) bool { return member.Name == definition.Name }) {
		return errors.New("team member name already exists")
	}
	profile, ok := teamProfile(e.teamProfilesLocked(team.SessionID), definition.ProfileID)
	if !ok || profile.Disabled {
		return fmt.Errorf("team member profile %q is not configured", definition.ProfileID)
	}
	selection, err := teamMemberSelection(profile, definition)
	if err != nil {
		return err
	}
	selection.ModelID = e.canonicalTeamModelKeyLocked(selection.ModelID)
	member := contracts.TeamMember{
		ID: id("member"), Name: definition.Name, Role: definition.Role, Status: teamMemberIdle,
		Profile: contracts.CloneSubagentProfiles([]contracts.SubagentProfile{profile})[0], Selection: selection,
	}
	team.Members = append(team.Members, member)
	team.Template.Members = append(team.Template.Members, definition)
	if title := strings.TrimSpace(command.Name); title != "" || strings.TrimSpace(command.Goal) != "" || strings.TrimSpace(command.Text) != "" {
		description := strings.TrimSpace(command.Text)
		if description == "" {
			description = strings.TrimSpace(command.Goal)
		}
		task := contracts.TeamTask{Title: strings.TrimSpace(command.Name), Description: description, OwnerID: member.ID}
		// Team Agent's authorized one-task override belongs to this initial
		// assignment. It is not a member default; later tasks use Selection (or
		// the separately authorized member override) instead.
		if command.Task != nil && command.Task.ModelOverride != nil {
			override := *command.Task.ModelOverride
			task.ModelOverride = &override
		}
		if task.Title == "" {
			task.Title = definition.Name
		}
		if err := addTeamTask(team, task); err != nil {
			team.Members = team.Members[:len(team.Members)-1]
			team.Template.Members = team.Template.Members[:len(team.Template.Members)-1]
			return err
		}
	}
	e.teamChangedLocked(team)
	return nil
}

func (e *Engine) resolveTeamTemplateLocked(command contracts.TeamCommand, projectID string) (contracts.TeamTemplate, error) {
	if command.Template != nil {
		template := contracts.CloneTeamTemplate(*command.Template)
		if template.ID == "" {
			template.ID = normalizeTeamTemplateSlug(template.Name)
		}
		return template, nil
	}
	templates, err := e.discoverTeamTemplatesLocked(projectID, command.Scope, command.SessionID)
	if err != nil {
		return contracts.TeamTemplate{}, err
	}
	if command.TemplateID != "" {
		for _, template := range templates {
			if template.ID == command.TemplateID {
				return template, nil
			}
		}
		return contracts.TeamTemplate{}, fmt.Errorf("team template %q not found", command.TemplateID)
	}
	if len(templates) == 1 {
		return templates[0], nil
	}
	return contracts.TeamTemplate{
		ID: teamTemplateDefaultID, Name: "Default team", Scope: teamTemplateGlobalScope,
		Members: []contracts.TeamMemberDefinition{{Name: "builder", Role: "Implementation", ProfileID: "general-purpose"}},
	}, nil
}

func teamProfile(profiles []contracts.SubagentProfile, profileID string) (contracts.SubagentProfile, bool) {
	for _, profile := range profiles {
		if profile.ID == profileID {
			return profile, true
		}
	}
	return contracts.SubagentProfile{}, false
}

func (e *Engine) canonicalTeamModelKeyLocked(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || value == contracts.SubagentInheritModel || contracts.IsVirtualModel(value) {
		return value
	}
	for _, route := range e.state.VirtualRoutes {
		if strings.EqualFold(strings.TrimSpace(route.Name), value) {
			return route.ModelKey()
		}
	}
	return value
}

// teamMemberSelection resolves the model layers that are known when a team is
// created. A Settings choice is manual and therefore wins over a template
// declaration; a template declaration then wins over the file profile and
// finally over the leader's selection. The runtime turns route names into
// concrete targets after the task is accepted.
func teamMemberSelection(
	profile contracts.SubagentProfile,
	definition contracts.TeamMemberDefinition,
) (contracts.ModelSelection, error) {
	selection := contracts.ModelSelection{ModelID: contracts.SubagentInheritModel}
	if profile.Model != nil {
		selection = *profile.Model
		if selection.ModelID == "" {
			selection.ModelID = contracts.SubagentInheritModel
		}
	}
	manual := profile.ModelSet || profile.ModelSource == contracts.SubagentModelSourceSettings ||
		profile.Source == contracts.SubagentProfileSourceSettings && (profile.Model != nil || profile.ModelSet) ||
		profile.ModelSource == "" && profile.Source == "" && profile.Model != nil
	if manual {
		if profile.Model == nil {
			selection = contracts.ModelSelection{ModelID: contracts.SubagentInheritModel}
		}
		return selection, nil
	}
	declared := &contracts.ModelSelection{}
	if definition.Model != "" {
		if normalized, err := contracts.NormalizeSubagentModelName(definition.Model); err == nil {
			declared.ModelID = normalized
		}
	}
	if definition.Effort != "" {
		if normalized, err := contracts.NormalizeSubagentEffort(definition.Effort); err == nil {
			declared.Reasoning = normalized
		}
	}
	if declared.ModelID == "" && declared.Reasoning == "" {
		return selection, nil
	}
	if declared.ModelID != "" {
		selection.ModelID = declared.ModelID
	}
	if declared.Reasoning != "" {
		selection.Reasoning = declared.Reasoning
	}
	return selection, nil
}

func (e *Engine) teamPauseLocked(command contracts.TeamCommand) error {
	team, err := e.requireTeamLocked(command.TeamID)
	if err != nil {
		return err
	}
	if team.Status == teamStatusFinished || team.Status == teamStatusEnded {
		return errors.New("team is already finished")
	}
	team.Status, team.Reason = teamStatusPaused, strings.TrimSpace(command.Text)
	if team.Reason == "" {
		team.Reason = "paused by user"
	}
	for i := range team.Members {
		if team.Members[i].Status == teamMemberRunning {
			team.Members[i].Status, team.Members[i].Reason = teamMemberIdle, team.Reason
		}
	}
	e.teamChangedLocked(team)
	return nil
}

func (e *Engine) teamResumeLocked(command contracts.TeamCommand) error {
	team, err := e.requireTeamLocked(command.TeamID)
	if err != nil {
		return err
	}
	if team.Status == teamStatusEnded || team.Status == teamStatusFinished {
		return errors.New("team cannot be resumed")
	}
	team.Status, team.Reason = teamStatusActive, ""
	e.teamChangedLocked(team)
	return nil
}

func (e *Engine) teamEndLocked(command contracts.TeamCommand) error {
	team, err := e.requireTeamLocked(command.TeamID)
	if err != nil {
		return err
	}
	if team.Status == teamStatusEnded || team.Status == teamStatusFinished {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(command.Action), "finish") {
		if command.SessionID != "" && command.SessionID != team.SessionID {
			return errors.New("only the team lead can finish a team")
		}
		for _, task := range team.Tasks {
			if task.Status != teamTaskCompleted {
				return fmt.Errorf("team task %q is not completed", task.Title)
			}
		}
		team.Status, team.Summary = teamStatusFinished, strings.TrimSpace(command.Text)
		team.Reason = strings.TrimSpace(command.Scope)
	} else {
		team.Status, team.Reason = teamStatusEnded, strings.TrimSpace(command.Text)
		if team.Reason == "" {
			team.Reason = "ended by user"
		}
	}
	for i := range team.Tasks {
		if team.Tasks[i].Status == teamTaskPending || team.Tasks[i].Status == teamTaskRunning {
			team.Tasks[i].Status = teamTaskCancelled
		}
	}
	if effect := e.teamSessionBlockLocked(team.SessionID); effect != "" {
		team.Reason = "Lead tool needs review: " + effect
	}
	for i := range team.Members {
		member := &team.Members[i]
		if effect := e.teamSessionBlockLocked(member.SessionID); effect != "" {
			member.Status, member.Reason = teamMemberBlocked, "Team tool needs review: "+effect
			continue
		}
		if team.Members[i].Status == teamMemberRunning {
			team.Members[i].Status = teamMemberIdle
		}
	}
	e.teamChangedLocked(team)
	return nil
}

func (e *Engine) teamSendLocked(command contracts.TeamCommand) error {
	team, err := e.requireTeamLocked(command.TeamID)
	if err != nil {
		return err
	}
	if team.Status == teamStatusFinished || team.Status == teamStatusEnded {
		return errors.New("team has ended")
	}
	text := strings.TrimSpace(command.Text)
	if text == "" {
		return errors.New("team message text is required")
	}
	to := strings.TrimSpace(command.To)
	if to == "" {
		to = "*"
	}
	if to == team.SessionID {
		to = "lead"
	}
	if to != "*" && to != "lead" {
		member := e.teamMemberLocked(team, to)
		if member == nil {
			return errors.New("team message recipient not found")
		}
		to = member.ID
	}
	from := "user"
	if command.CallID != "" {
		if command.SessionID == team.SessionID {
			from = "lead"
		} else if memberID := e.teamMemberIDForSessionLocked(team, command.SessionID); memberID != "" {
			from = memberID
		} else {
			return errors.New("sender does not belong to this team")
		}
	}
	team.Messages = append(team.Messages, contracts.TeamMessage{ID: id("team-message"), From: from, To: to, Text: text, At: time.Now()})
	e.teamChangedLocked(team)
	return nil
}

func (e *Engine) teamTaskCommandLocked(command contracts.TeamCommand) error {
	team, err := e.requireTeamLocked(command.TeamID)
	if err != nil {
		return err
	}
	if team.Status == teamStatusFinished || team.Status == teamStatusEnded {
		return errors.New("team has ended")
	}
	if command.Task == nil {
		return errors.New("team task is required")
	}
	action := strings.ToLower(strings.TrimSpace(command.Action))
	if action == "" {
		action = "add"
	}
	actor := e.teamMemberIDForSessionLocked(team, command.SessionID)
	if command.CallID != "" && command.SessionID != team.SessionID && actor == "" {
		return errors.New("actor does not belong to this team")
	}
	if actor != "" && (action == "update" || action == "retry" || action == "cancel" || action == "set_member_model" || command.Task.ModelOverride != nil) {
		return errors.New("only the team lead can modify or reopen assignments")
	}
	if override := command.Task.ModelOverride; override != nil {
		if !contracts.IsVirtualModel(override.ModelID) {
			if _, err := contracts.NormalizeSubagentModelName(override.ModelID); err != nil {
				return err
			}
		}
		if override.Reasoning != "" && !slices.Contains(subagentEffortIDs, override.Reasoning) {
			return errors.New("invalid team reasoning effort")
		}
	}
	index := slices.IndexFunc(team.Tasks, func(task contracts.TeamTask) bool {
		return task.ID == command.TaskID || command.TaskID == "" && task.ID == command.Task.ID
	})
	switch action {
	case "set_member_model":
		member := e.teamMemberLocked(team, command.MemberID)
		if command.SessionID != team.SessionID || member == nil || command.Task.ModelOverride == nil {
			return errors.New("a team lead, an existing member and an explicit model or effort are required")
		}
		base := member.Selection
		if member.ModelOverride != nil {
			base = overlaySubagentModel(base, *member.ModelOverride)
		}
		updated := overlaySubagentModel(base, *command.Task.ModelOverride)
		member.ModelOverride = &updated
	case "add":
		task := cloneTeamTask(*command.Task)
		task.AcceptedModel, task.AcceptedRoute, task.ModelDecision = nil, nil, nil
		if owner := e.teamMemberLocked(team, task.OwnerID); owner != nil {
			task.OwnerID = owner.ID
		} else if task.OwnerID != "" {
			return errors.New("team task owner does not exist")
		}
		if err := addTeamTask(team, task); err != nil {
			return err
		}
	case "update":
		if index < 0 {
			return errors.New("team task not found")
		}
		if team.Tasks[index].Status != teamTaskPending && team.Tasks[index].Status != teamTaskBlocked {
			return errors.New("only pending or blocked team tasks can be edited")
		}
		if owner := e.teamMemberLocked(team, command.Task.OwnerID); owner != nil {
			command.Task.OwnerID = owner.ID
		} else if command.Task.OwnerID != "" {
			return errors.New("team task owner does not exist")
		}
		old := cloneTeamTask(team.Tasks[index])
		if err := updateTeamTask(&team.Tasks[index], *command.Task); err != nil {
			return err
		}
		if err := validateTeamGraph(team.Tasks); err != nil {
			team.Tasks[index] = old
			return err
		}
	case "claim":
		if index < 0 {
			return errors.New("team task not found")
		}
		memberID := strings.TrimSpace(command.MemberID)
		if memberID == "" {
			memberID = actor
		}
		if actor != "" {
			owner := e.teamMemberLocked(team, memberID)
			if owner == nil || owner.ID != actor {
				return errors.New("team members can only claim a task for themselves")
			}
		}
		if err := claimTeamTask(team, index, memberID); err != nil {
			return err
		}
	case "retry":
		if index < 0 || team.Tasks[index].Status != teamTaskBlocked {
			return errors.New("only a blocked team task can be retried")
		}
		task := &team.Tasks[index]
		if member := e.teamMemberLocked(team, task.OwnerID); member != nil {
			if strings.Contains(member.Reason, "needs review:") {
				return errors.New("review the external tool result before retrying this task")
			}
			member.Status, member.Reason = teamMemberIdle, ""
		}
		task.Status, task.Result = teamTaskPending, ""
		task.AcceptedModel, task.AcceptedRoute, task.ModelDecision = nil, nil, nil
	case "complete", "block", "cancel":
		if index < 0 {
			return errors.New("team task not found")
		}
		if action != "cancel" && (actor == "" && command.CallID != "" || actor != "" && actor != team.Tasks[index].OwnerID) {
			return errors.New("only the task owner can settle this team task")
		}
		if action != "cancel" && team.Tasks[index].Status != teamTaskRunning {
			return errors.New("only a running task can be completed or blocked")
		}
		switch action {
		case "complete":
			team.Tasks[index].Status = teamTaskCompleted
			if result := strings.TrimSpace(command.Text); result != "" {
				team.Tasks[index].Result = result
			}
		case "block":
			team.Tasks[index].Status = teamTaskBlocked
			team.Tasks[index].Result = strings.TrimSpace(command.Text)
		case "cancel":
			team.Tasks[index].Status = teamTaskCancelled
		}
		if owner := team.Tasks[index].OwnerID; owner != "" {
			if member := e.teamMemberLocked(team, owner); member != nil {
				member.Status = teamMemberIdle
			}
		}
	default:
		return fmt.Errorf("unknown team task action %q", action)
	}
	e.teamChangedLocked(team)
	return nil
}

func (e *Engine) teamResolveLocked(command contracts.TeamCommand) error {
	team := e.executingTeamLocked(command.SessionID)
	if team == nil {
		team, _ = e.requireTeamLocked(command.TeamID)
	}
	if team == nil || team.ID != command.TeamID ||
		(team.SessionID != command.SessionID && e.teamMemberLocked(team, command.SessionID) == nil) {
		return errors.New("team session does not belong to this team")
	}
	if command.Action == "retry" && (team.Status == teamStatusEnded || team.Status == teamStatusFinished) {
		return errors.New("confirm the effect's outcome for the closed team")
	}
	if err := e.stageTeamEffectLocked(command.SessionID, command.CallID, command.Action, command.Text); err != nil {
		return err
	}
	if team.Status == teamStatusEnded || team.Status == teamStatusFinished {
		if team.SessionID == command.SessionID && e.teamSessionBlockLocked(command.SessionID) == "" {
			team.Reason = ""
		}
		if member := e.teamMemberLocked(team, command.SessionID); member != nil && e.teamSessionBlockLocked(command.SessionID) == "" {
			member.Status, member.Reason = teamMemberIdle, ""
		}
		e.teamChangedLocked(team)
		return nil
	}
	if command.SessionID == team.SessionID {
		team.Reason = ""
	} else if member := e.teamMemberLocked(team, command.SessionID); member != nil {
		member.Status, member.Reason = teamMemberIdle, ""
		for i := range team.Tasks {
			task := &team.Tasks[i]
			if task.OwnerID == member.ID && (task.Status == teamTaskBlocked || task.Status == teamTaskRunning) {
				task.Status, task.Result = teamTaskRunning, ""
				if command.Action == "end" {
					task.Status = teamTaskCancelled
				}
			}
		}
	}
	if command.Action == "end" {
		checkpoint := e.teamCheckpoints[command.SessionID]
		checkpoint.Continue, checkpoint.Final = false, false
		e.setTeamCheckpointLocked(command.SessionID, checkpoint)
	}
	e.teamChangedLocked(team)
	return nil
}

func (e *Engine) requireTeamLocked(teamID string) (*contracts.TeamRun, error) {
	if strings.TrimSpace(teamID) == "" {
		return nil, errors.New("team ID is required")
	}
	for i := range e.state.TeamRuns {
		if e.state.TeamRuns[i].ID == teamID {
			return &e.state.TeamRuns[i], nil
		}
	}
	return nil, errors.New("team not found")
}

func (e *Engine) teamMemberLocked(team *contracts.TeamRun, memberID string) *contracts.TeamMember {
	for i := range team.Members {
		if team.Members[i].ID == memberID || team.Members[i].SessionID == memberID {
			return &team.Members[i]
		}
	}
	return nil
}

func (e *Engine) teamMemberIDForSessionLocked(team *contracts.TeamRun, sessionID string) string {
	for _, member := range team.Members {
		if member.SessionID == sessionID || member.ID == sessionID {
			return member.ID
		}
	}
	return ""
}

func (e *Engine) teamTaskLocked(team *contracts.TeamRun, taskID string) *contracts.TeamTask {
	for i := range team.Tasks {
		if team.Tasks[i].ID == taskID {
			return &team.Tasks[i]
		}
	}
	return nil
}

func cloneTeamTask(task contracts.TeamTask) contracts.TeamTask {
	task.DependsOn = slices.Clone(task.DependsOn)
	if task.ModelOverride != nil {
		value := *task.ModelOverride
		task.ModelOverride = &value
	}
	return task
}

func addTeamTask(team *contracts.TeamRun, task contracts.TeamTask) error {
	task.ID = strings.TrimSpace(task.ID)
	if task.ID == "" {
		task.ID = id("task")
	}
	if strings.TrimSpace(task.Title) == "" {
		return errors.New("team task title is required")
	}
	if slices.ContainsFunc(team.Tasks, func(existing contracts.TeamTask) bool { return existing.ID == task.ID }) {
		return errors.New("team task ID already exists")
	}
	task.Title, task.Description = strings.TrimSpace(task.Title), strings.TrimSpace(task.Description)
	task.Status = teamTaskPending
	if err := validateTeamDependencies(team.Tasks, task.ID, task.DependsOn); err != nil {
		return err
	}
	team.Tasks = append(team.Tasks, task)
	if err := validateTeamGraph(team.Tasks); err != nil {
		team.Tasks = team.Tasks[:len(team.Tasks)-1]
		return err
	}
	return nil
}

func updateTeamTask(task *contracts.TeamTask, patch contracts.TeamTask) error {
	if patch.Title != "" {
		task.Title = strings.TrimSpace(patch.Title)
	}
	if patch.Description != "" {
		task.Description = strings.TrimSpace(patch.Description)
	}
	if patch.OwnerID != "" {
		if task.OwnerID != patch.OwnerID {
			task.ModelOverride = nil
		}
		task.OwnerID = patch.OwnerID
	}
	if patch.ModelOverride != nil {
		value := *patch.ModelOverride
		task.ModelOverride = &value
	}
	if patch.Result != "" {
		task.Result = patch.Result
	}
	if patch.DependsOn != nil {
		task.DependsOn = slices.Clone(patch.DependsOn)
	}
	return nil
}

func validateTeamDependencies(tasks []contracts.TeamTask, taskID string, dependencies []string) error {
	for _, dependency := range dependencies {
		if dependency == taskID {
			return errors.New("team task cannot depend on itself")
		}
		if !slices.ContainsFunc(tasks, func(task contracts.TeamTask) bool { return task.ID == dependency }) {
			return fmt.Errorf("team task dependency %q not found", dependency)
		}
	}
	return nil
}

func validateTeamGraph(tasks []contracts.TeamTask) error {
	states := make(map[string]uint8, len(tasks))
	byID := make(map[string]contracts.TeamTask, len(tasks))
	for _, task := range tasks {
		byID[task.ID] = task
	}
	var visit func(string) error
	visit = func(taskID string) error {
		switch states[taskID] {
		case 1:
			return errors.New("team task dependencies contain a cycle")
		case 2:
			return nil
		}
		task, ok := byID[taskID]
		if !ok {
			return fmt.Errorf("team task dependency %q not found", taskID)
		}
		states[taskID] = 1
		for _, dependency := range task.DependsOn {
			if err := visit(dependency); err != nil {
				return err
			}
		}
		states[taskID] = 2
		return nil
	}
	for _, task := range tasks {
		if err := visit(task.ID); err != nil {
			return err
		}
	}
	return nil
}

func claimTeamTask(team *contracts.TeamRun, index int, memberID string) error {
	if memberID == "" {
		return errors.New("team task owner is required")
	}
	memberIndex := slices.IndexFunc(team.Members, func(member contracts.TeamMember) bool { return member.ID == memberID || member.SessionID == memberID })
	if memberIndex < 0 {
		return errors.New("team member not found")
	}
	task := &team.Tasks[index]
	if task.Status != teamTaskPending {
		return errors.New("team task is not pending")
	}
	if task.OwnerID != "" && task.OwnerID != team.Members[memberIndex].ID {
		return errors.New("team task already has a different owner")
	}
	for _, existing := range team.Tasks {
		if existing.OwnerID == team.Members[memberIndex].ID && existing.Status == teamTaskRunning {
			return errors.New("team member already has a running task")
		}
	}
	for _, dependencyID := range task.DependsOn {
		dependencyIndex := slices.IndexFunc(team.Tasks, func(candidate contracts.TeamTask) bool { return candidate.ID == dependencyID })
		if dependencyIndex < 0 || team.Tasks[dependencyIndex].Status != teamTaskCompleted {
			return errors.New("team task dependencies are not complete")
		}
	}
	if team.Members[memberIndex].Status == teamMemberBlocked {
		return errors.New("team member is blocked")
	}
	task.OwnerID = team.Members[memberIndex].ID
	task.Status = teamTaskRunning
	return nil
}
