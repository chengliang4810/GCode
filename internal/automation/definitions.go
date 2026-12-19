package automation

import (
	"errors"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
)

func Index(jobs []contracts.Automation, id string) int {
	return slices.IndexFunc(jobs, func(a contracts.Automation) bool { return a.ID == id })
}

func Recover(jobs []contracts.Automation, now time.Time) {
	for i := range jobs {
		a := &jobs[i]
		if !a.Enabled {
			a.NextAt = time.Time{}
			continue
		}
		if a.Once && !a.NextAt.IsZero() && !a.NextAt.After(now) {
			a.Enabled, a.NextAt = false, time.Time{}
			continue
		}
		next, err := Next(*a, now)
		if err != nil {
			a.Enabled, a.Error, a.NextAt = false, err.Error(), time.Time{}
			continue
		}
		a.NextAt = next
	}
}

func Edit(state *contracts.Snapshot, command contracts.EditAutomation, now time.Time) error {
	if command.Action == contracts.SaveAutomation {
		return save(state, *command.Automation, now)
	}
	i := Index(state.Automations, command.ID)
	if i < 0 {
		return errors.New("automation not found")
	}
	switch command.Action {
	case contracts.ToggleAutomation:
		a := &state.Automations[i]
		if !command.Enabled {
			a.Enabled, a.NextAt = false, time.Time{}
			return nil
		}
		next, err := Next(*a, now)
		if err != nil {
			return err
		}
		a.Enabled, a.NextAt, a.Error = true, next, ""
	case contracts.DeleteAutomation:
		state.Automations = slices.Delete(state.Automations, i, i+1)
	default:
		return errors.New("unknown automation command")
	}
	return nil
}

func save(state *contracts.Snapshot, a contracts.Automation, now time.Time) error {
	a.Name, a.Prompt = strings.TrimSpace(a.Name), strings.TrimSpace(a.Prompt)
	if a.Name == "" || a.Prompt == "" {
		return errors.New("name and prompt are required")
	}
	if a.ProjectID != "" && !slices.ContainsFunc(state.Projects, func(p contracts.Project) bool { return p.ID == a.ProjectID }) {
		return errors.New("project not found")
	}
	a.Cron, a.Timezone = strings.Join(strings.Fields(a.Cron), " "), strings.TrimSpace(a.Timezone)
	if a.Timezone == "" {
		a.Timezone = "Asia/Shanghai"
	}
	next, err := Next(a, now)
	if err != nil {
		return err
	}
	if !a.Enabled {
		next = time.Time{}
	}
	a.NextAt, a.LastSessionID, a.Error = next, "", ""
	if a.ID == "" {
		a.ID = contracts.NewID("automation")
		state.Automations = append(state.Automations, a)
		return nil
	}
	i := Index(state.Automations, a.ID)
	if i < 0 {
		return errors.New("automation not found")
	}
	a.LastSessionID = state.Automations[i].LastSessionID
	state.Automations[i] = a
	return nil
}

func Advance(a *contracts.Automation, now time.Time) error {
	a.NextAt, a.Error = time.Time{}, ""
	if a.Once {
		a.Enabled = false
		return nil
	}
	next, err := Next(*a, now)
	if err != nil {
		a.Enabled = false
		a.Error = err.Error()
		return err
	}
	a.NextAt = next
	return nil
}
