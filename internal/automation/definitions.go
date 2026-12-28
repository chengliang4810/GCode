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

func Edit(state *contracts.Snapshot, command contracts.EditAutomation, now time.Time) (bool, error) {
	if command.Action == contracts.SaveAutomation {
		return save(state, *command.Automation, command.Create, now)
	}
	i := Index(state.Automations, command.ID)
	if i < 0 {
		return false, errors.New("automation not found")
	}
	switch command.Action {
	case contracts.ToggleAutomation:
		a := &state.Automations[i]
		if !command.Enabled {
			a.Enabled, a.NextAt = false, time.Time{}
			return true, nil
		}
		next, err := Next(*a, now)
		if err != nil {
			return false, err
		}
		a.Enabled, a.NextAt, a.Error = true, next, ""
	case contracts.DeleteAutomation:
		state.Automations = slices.Delete(state.Automations, i, i+1)
	default:
		return false, errors.New("unknown automation command")
	}
	return true, nil
}

func save(state *contracts.Snapshot, a contracts.Automation, create bool, now time.Time) (bool, error) {
	a.Name, a.Prompt = strings.TrimSpace(a.Name), strings.TrimSpace(a.Prompt)
	if a.Name == "" || a.Prompt == "" {
		return false, errors.New("name and prompt are required")
	}
	a.Cron, a.Timezone = strings.Join(strings.Fields(a.Cron), " "), strings.TrimSpace(a.Timezone)
	if a.Timezone == "" {
		a.Timezone = "Asia/Shanghai"
	}
	i := Index(state.Automations, a.ID)
	if create && i >= 0 {
		// Replaying a creation must never reset a running schedule or overwrite a later edit.
		saved := state.Automations[i]
		a.NextAt, a.LastSessionID, a.Error = saved.NextAt, saved.LastSessionID, saved.Error
		if a != saved {
			return false, errors.New("automation ID already belongs to a different definition")
		}
		return false, nil
	}
	if !create && i < 0 {
		return false, errors.New("automation not found")
	}
	if a.ProjectID != "" && !slices.ContainsFunc(state.Projects, func(p contracts.Project) bool { return p.ID == a.ProjectID }) {
		return false, errors.New("project not found")
	}
	next, err := Next(a, now)
	if err != nil {
		return false, err
	}
	if !a.Enabled {
		next = time.Time{}
	}
	a.NextAt, a.LastSessionID, a.Error = next, "", ""
	if create {
		state.Automations = append(state.Automations, a)
		return true, nil
	}
	a.LastSessionID = state.Automations[i].LastSessionID
	state.Automations[i] = a
	return true, nil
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
