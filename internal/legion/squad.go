package legion

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
)

func editSquad(state *contracts.LegionState, cmd contracts.EditLegion, now time.Time) error {
	if cmd.Action == contracts.LegionCreateSquad {
		if cmd.Template == "" {
			cmd.Template = contracts.LegionStandard
		}
		if len(cmd.Members) == 0 {
			cmd.Members = contracts.DefaultLegionMembers(cmd.Template)
		}
		squad := contracts.LegionSquad{
			ID: contracts.NewID("squad"), ProjectID: strings.TrimSpace(cmd.ProjectID),
			Template: cmd.Template, CreatedAt: now,
		}
		if strings.TrimSpace(cmd.Name) == "" {
			cmd.Name = map[contracts.LegionTemplate]string{
				contracts.LegionLight: "轻量小队", contracts.LegionStandard: "标准小队", contracts.LegionAssault: "突击小队",
			}[cmd.Template]
		}
		if err := configureSquad(&squad, cmd, now); err != nil {
			return err
		}
		state.Squads = append(state.Squads, squad)
		return nil
	}
	squad := squadByID(state, cmd.SquadID)
	if squad == nil || cmd.ProjectID != "" && cmd.ProjectID != squad.ProjectID {
		return errors.New("legion squad not found in project")
	}
	for _, op := range state.Operations {
		if !op.Active() {
			continue
		}
		if op.SquadID == squad.ID {
			return errors.New("squad has an active operation")
		}
		if cmd.Action == contracts.LegionDeploy && op.ProjectID == squad.ProjectID {
			return errors.New("project already has an active operation")
		}
	}
	switch cmd.Action {
	case contracts.LegionUpdateSquad:
		return configureSquad(squad, cmd, now)
	case contracts.LegionDeleteSquad:
		state.Squads = slices.DeleteFunc(state.Squads, func(s contracts.LegionSquad) bool { return s.ID == cmd.SquadID })
	case contracts.LegionDeploy:
		deploy(state, squad, strings.TrimSpace(cmd.Task), now)
	}
	return nil
}

func configureSquad(squad *contracts.LegionSquad, cmd contracts.EditLegion, now time.Time) error {
	if cmd.Template != "" {
		squad.Template = cmd.Template
	}
	for i := range cmd.Members {
		m := &cmd.Members[i]
		m.Name = strings.TrimSpace(m.Name)
		m.Agent = strings.TrimSpace(m.Agent)
		m.Instructions = strings.TrimSpace(m.Instructions)
		m.Stats = contracts.LegionStats{}
		if m.ID == "" {
			m.ID = contracts.NewID("member")
		} else if prior := memberByID(squad.Members, m.ID); prior != nil {
			m.Stats = prior.Stats
		}
		if m.Agent == "" {
			switch m.Role {
			case contracts.LegionCommander:
				m.Agent = "Plan"
			case contracts.LegionScout, contracts.LegionReviewer:
				m.Agent = "Explore"
			case contracts.LegionEngineer:
				m.Agent = "general-purpose"
			}
		}
		var err error
		m.ModelID, err = contracts.NormalizeSubagentModelName(m.ModelID)
		if err != nil {
			return fmt.Errorf("legion member %q: %w", m.Name, err)
		}
		if m.ModelID == contracts.SubagentInheritModel {
			m.ModelID = ""
		}
		m.Reasoning, err = contracts.NormalizeSubagentEffort(m.Reasoning)
		if err != nil {
			return fmt.Errorf("legion member %q: %w", m.Name, err)
		}
		if m.Area = strings.TrimSpace(m.Area); m.Area != "" {
			m.Area, err = cleanArea(m.Area)
			if err != nil {
				return fmt.Errorf("legion member %q: %w", m.Name, err)
			}
		}
	}
	if err := validateMembers(squad.Template, cmd.Members); err != nil {
		return err
	}
	squad.Name = strings.TrimSpace(cmd.Name)
	squad.Members = cmd.Members
	squad.Orders = strings.TrimSpace(cmd.Orders)
	squad.Objectives = strings.TrimSpace(cmd.Objectives)
	squad.UpdatedAt = now
	return nil
}

func validateMembers(template contracts.LegionTemplate, members []contracts.LegionMember) error {
	ids := make(map[string]bool)
	counts := make(map[contracts.LegionRole]int)
	for _, m := range members {
		if m.ID == "" || ids[m.ID] || strings.ContainsAny(m.ID, "/\\ \t\r\n") {
			return errors.New("legion member IDs must be nonempty and unique")
		}
		ids[m.ID] = true
		if m.Name == "" || m.Agent == "" || strings.ContainsAny(m.Agent, "/\\ \t\r\n") {
			return errors.New("legion member name and valid agent ID are required")
		}
		switch m.Role {
		case contracts.LegionCommander, contracts.LegionScout, contracts.LegionReviewer:
		case contracts.LegionEngineer:
			if contracts.IsReadOnlySubagent(m.Agent) {
				return errors.New("engineer needs a writable agent")
			}
			if template == contracts.LegionAssault && m.Area != "" && m.Area != "." {
				return errors.New("race engineers must cover the same project")
			}
		default:
			return fmt.Errorf("unknown legion role %q", m.Role)
		}
		counts[m.Role]++
	}
	if counts[contracts.LegionCommander] != 1 || counts[contracts.LegionReviewer] != 1 {
		return errors.New("squad needs exactly one commander and one reviewer")
	}
	engineers := counts[contracts.LegionEngineer]
	if engineers < 1 || engineers > 8 || counts[contracts.LegionScout] > 8 {
		return errors.New("squad needs 1 to 8 engineers and at most 8 scouts")
	}
	switch template {
	case contracts.LegionLight:
		if engineers != 1 {
			return errors.New("light squad needs one engineer")
		}
	case contracts.LegionAssault:
		if engineers < 2 {
			return errors.New("race needs at least two engineers")
		}
	case contracts.LegionStandard:
	default:
		return fmt.Errorf("unknown legion template %q", template)
	}
	return nil
}
