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
	for i := range rows {
		change := &rows[i]
		if change.SessionID == sessionID && change.Path == path {
			net.Record(*change)
		}
	}
	return net
}

func collectDeltas(rows []contracts.Change, sessionID string, paths map[string]*contracts.FileDelta) {
	for i := range rows {
		change := &rows[i]
		if change.SessionID != sessionID {
			continue
		}
		if delta := paths[change.Path]; delta != nil {
			delta.Record(*change)
		}
	}
}

func PlanChanges(existing []contracts.Change, sessionID string, changes []contracts.Change) ChangePlans {
	plans := make(ChangePlans, len(changes))
	for i := range changes {
		plans[i].local = changes[i]
	}
	if len(plans) == 0 || len(existing) == 0 {
		return plans
	}
	if len(plans) == 1 {
		plans[0].previous = netChangeAt(existing, sessionID, changes[0].Path)
		return plans
	}
	paths := make(map[string]*contracts.FileDelta, len(plans))
	for i := range plans {
		paths[plans[i].local.Path] = &plans[i].previous
	}
	collectDeltas(existing, sessionID, paths)
	// Repeated input paths share the same pre-batch history.
	if len(paths) == len(plans) {
		return plans
	}
	for i := range plans {
		plans[i].previous = *paths[plans[i].local.Path]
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
	if len(plans) == 0 || len(existing) == 0 {
		for i := range plans {
			if plans[i].previous.Recorded() {
				return false
			}
		}
		return true
	}
	if len(plans) == 1 {
		return netChangeAt(existing, sessionID, plans[0].local.Path) == plans[0].previous
	}
	current := make([]contracts.FileDelta, len(plans))
	paths := make(map[string]*contracts.FileDelta, len(plans))
	for i := range plans {
		paths[plans[i].local.Path] = &current[i]
	}
	collectDeltas(existing, sessionID, paths)
	for i := range plans {
		if *paths[plans[i].local.Path] != plans[i].previous {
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
