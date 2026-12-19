package workspace

import (
	"gcode/internal/contracts"
	"slices"
)

type ChangePlans []netChangePlan

func (plans ChangePlans) Compute() {
	for i := range plans {
		plans[i].compute()
	}
}

type netChangePlan struct {
	previous contracts.Change
	existed  bool
	local    contracts.Change
	net      contracts.Change
	remove   bool
}

func netChangeAt(rows []contracts.Change, sessionID, path string) (contracts.Change, int) {
	var net contracts.Change
	first := -1
	for i, change := range rows {
		if change.SessionID == sessionID && change.Path == path {
			if first < 0 {
				net, first = change, i
				continue
			}
			net.NewContent = change.NewContent
			if net.Status != "added" {
				net.Status = change.Status
			}
			if unknownContent(change) {
				net.Hunks = nil
				net.OldContent, net.NewContent = "", ""
			}
		}
	}
	return net, first
}

func PlanChanges(existing []contracts.Change, sessionID string, changes []contracts.Change) ChangePlans {
	plans := make([]netChangePlan, len(changes))
	for i, change := range changes {
		previous, index := netChangeAt(existing, sessionID, change.Path)
		plans[i] = netChangePlan{previous: previous, existed: index >= 0, local: change}
	}
	return plans
}

func (plan *netChangePlan) compute() {
	change, previous := plan.local, plan.previous
	if !plan.existed {
		plan.net = change
		return
	}
	if previous.Status == "added" && change.Status == "deleted" {
		plan.remove = true
		return
	}
	known := !unknownContent(previous) && !unknownContent(change)
	change.OldContent, change.ID = previous.OldContent, previous.ID
	if previous.Status == "added" {
		change.Status = "added"
	} else if change.Status != "deleted" {
		change.Status = "modified"
	}
	if known {
		change.Additions, change.Deletions, change.Hunks = lineDiff(change.OldContent, change.NewContent)
		plan.remove = change.Status == "modified" && change.OldContent == change.NewContent
	} else {
		change.OldContent, change.NewContent = "", ""
		change.Additions, change.Deletions = 0, 0
		change.Hunks = nil
	}
	plan.net = change
}

func (plans ChangePlans) Current(existing []contracts.Change, sessionID string) bool {
	for _, plan := range plans {
		current, index := netChangeAt(existing, sessionID, plan.local.Path)
		old := plan.previous
		if (index >= 0) != plan.existed || current.ID != old.ID || current.Status != old.Status || current.OldContent != old.OldContent || current.NewContent != old.NewContent || (current.Hunks == nil) != (old.Hunks == nil) {
			return false
		}
	}
	return true
}

func (plans ChangePlans) Apply(state *contracts.Snapshot, session contracts.Session) {
	if len(plans) == 0 {
		return
	}
	paths := make(map[string]*netChangePlan, len(plans))
	for i := range plans {
		paths[plans[i].local.Path] = &plans[i]
	}
	syncOpenFiles(state, session, paths)
	kept := state.Changes[:0]
	for _, old := range state.Changes {
		plan, updated := paths[old.Path]
		if old.SessionID != session.ID || !updated {
			kept = append(kept, old)
			continue
		}
		if plan != nil && !plan.remove {
			kept = append(kept, plan.net)
		}
		paths[old.Path] = nil
	}
	clear(state.Changes[len(kept):])
	for _, p := range plans {
		if paths[p.local.Path] != nil && !p.remove {
			kept = append(kept, p.net)
		}
	}
	state.Changes = kept
}

func syncOpenFiles(state *contracts.Snapshot, session contracts.Session, paths map[string]*netChangePlan) {
	if session.ProjectID == "" || !slices.ContainsFunc(state.Projects, func(project contracts.Project) bool {
		return project.ID == session.ProjectID && sameLinkedPath(project.Path, session.CWD)
	}) {
		return
	}
	for i := range state.Files {
		file := &state.Files[i]
		if !file.Loaded || file.ReadOnly || file.ProjectID != session.ProjectID {
			continue
		}
		plan := paths[file.Path]
		if plan == nil || plan.local.Status == "deleted" || unknownContent(plan.local) {
			continue
		}
		file.Content = plan.local.NewContent
		file.Version = Version([]byte(file.Content))
	}
}

func unknownContent(change contracts.Change) bool {
	return change.Status == "modified" && change.Hunks == nil && change.OldContent == "" && change.NewContent == ""
}
