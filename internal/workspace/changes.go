package workspace

import (
	"slices"

	"gcode/internal/contracts"
)

type ChangePlans []netChangePlan

func (plans ChangePlans) Compute() {
	for i := range plans {
		plans[i].compute()
	}
}

type netChangePlan struct {
	previous contracts.FileDelta
	local    contracts.Change
	net      contracts.Change
	remove   bool
}

func netChangeAt(rows []contracts.Change, sessionID, path string) contracts.FileDelta {
	var net contracts.FileDelta
	for _, change := range rows {
		if change.SessionID == sessionID && change.Path == path {
			net.Record(change)
		}
	}
	return net
}

func PlanChanges(existing []contracts.Change, sessionID string, changes []contracts.Change) ChangePlans {
	plans := make([]netChangePlan, len(changes))
	for i, change := range changes {
		plans[i] = netChangePlan{previous: netChangeAt(existing, sessionID, change.Path), local: change}
	}
	return plans
}

func (plan *netChangePlan) compute() {
	change, delta := plan.local, plan.previous
	if !delta.Recorded() {
		plan.net = change
		return
	}
	delta.Record(change)
	change.Status = delta.Status()
	if change.Status == "" {
		plan.remove = true
		return
	}
	change.ID, change.ContentUnavailable = delta.ID, delta.ContentUnavailable
	change.OldContent, change.NewContent = delta.OldContent, delta.NewContent
	change.Additions, change.Deletions, change.Hunks = fileDiff(delta)
	plan.net = change
}

func fileDiff(d contracts.FileDelta) (int, int, []contracts.DiffHunk) {
	if d.ContentUnavailable {
		return 0, 0, nil
	}
	return lineDiff(d.OldContent, d.NewContent)
}

func (plans ChangePlans) Current(existing []contracts.Change, sessionID string) bool {
	for _, plan := range plans {
		if netChangeAt(existing, sessionID, plan.local.Path) != plan.previous {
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
		if plan == nil || plan.local.Status == "deleted" || plan.local.ContentUnavailable {
			continue
		}
		file.Content = plan.local.NewContent
		file.Version = contracts.FileVersion([]byte(file.Content))
	}
}
