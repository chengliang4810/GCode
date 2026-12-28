package gitworkspace

import (
	"context"
	"errors"

	"gcode/internal/contracts"
)

func CheckBranch(refs map[string]contracts.RepoRefs, projectID string) error {
	for _, list := range refs {
		if list.Scope.ProjectID == projectID && list.Switching != "" {
			return errors.New("wait for the project's branch switch to finish")
		}
	}
	return nil
}

func RecoverRefs(refs map[string]contracts.RepoRefs) {
	for key, list := range refs {
		if list.State != contracts.LoadLoading && list.Switching == "" {
			continue
		}
		list.State, list.Error, list.Switching = contracts.LoadError, "Repository operation was interrupted when the host stopped; refresh to retry.", ""
		refs[key] = list
	}
}

type RefChange struct {
	ctx           context.Context
	Finish        func()
	before        Observation
	key, switchTo string
	generation    uint64
	repo          *Repository
	err           error
}

func projectForRefs(state *contracts.Snapshot, scope contracts.RepoRefScope) (contracts.Project, error) {
	if scope.TargetID != "local" {
		return contracts.Project{}, errors.New("choose a project on this host")
	}
	for _, project := range state.Projects {
		if project.ID == scope.ProjectID && SameRecordedPath(project.Path, scope.RepoPath) {
			return project, nil
		}
	}
	return contracts.Project{}, errors.New("repository does not match the selected project")
}

func (o *Operations) BeginRefs(ctx context.Context, state *contracts.Snapshot, request contracts.ChangeGitRef) (*RefChange, error) {
	project, err := projectForRefs(state, request.Scope)
	if err != nil {
		return nil, err
	}
	for _, refs := range state.RepoRefs {
		if refs.Scope.ProjectID == project.ID && (refs.State == contracts.LoadLoading || refs.Switching != "") {
			return nil, ErrBusy
		}
	}
	key := request.Scope.Key()
	row := state.RepoRefs[key]
	access := Read
	if request.Action == contracts.GitSwitchRef {
		row.Switching, row.SwitchError = request.Ref, ""
		access = Exclusive
	} else {
		row.State, row.Error = contracts.LoadLoading, ""
	}
	job, finish, err := o.Begin(ctx, project.ID, access, "")
	if err != nil {
		return nil, err
	}
	row.Scope, row.Generation = request.Scope, row.Generation+1
	if state.RepoRefs == nil {
		state.RepoRefs = make(map[string]contracts.RepoRefs)
	}
	state.RepoRefs[key] = row
	return &RefChange{ctx: job, Finish: finish, before: Observe(project), key: key, switchTo: row.Switching, generation: row.Generation}, nil
}

func (j *RefChange) Run() {
	if j.switchTo != "" {
		if _, j.err = Output(j.ctx, j.before.path, "switch", "--", j.switchTo); j.err != nil {
			return
		}
	}
	j.repo, j.err = Inspect(j.ctx, j.before.path)
}

func (j *RefChange) Apply(state *contracts.Snapshot) ([]string, *contracts.Project) {
	row, ok := state.RepoRefs[j.key]
	if !ok || j.generation != row.Generation {
		return nil, nil
	}
	project, err := projectForRefs(state, row.Scope)
	if err != nil {
		delete(state.RepoRefs, j.key)
		return nil, nil
	}
	row.Switching = ""
	if j.err != nil {
		if j.switchTo != "" {
			row.SwitchError = j.err.Error()
		} else {
			row.State, row.Error = contracts.LoadError, j.err.Error()
		}
		state.RepoRefs[j.key] = row
		return nil, nil
	}
	row.State, row.Error, row.SwitchError = contracts.LoadReady, "", ""
	state.RepoRefs[j.key] = row
	if j.switchTo != "" {
		j.repo.Apply(state, j.before.projectID)
	} else if !j.before.Apply(j.repo, state) {
		return nil, nil
	}
	var changed []string
	for i := range state.Sessions {
		session := &state.Sessions[i]
		if session.ProjectID != j.before.projectID || !SameRecordedPath(session.CWD, j.before.path) {
			continue
		}
		if expected := SessionBinding(*session).ID; expected != "" && expected != j.repo.worktreeID {
			continue
		}
		session.Branch = j.repo.Branch
		session.SourceContext = j.repo.Source(session.CWD)
		changed = append(changed, session.ID)
	}
	if j.switchTo != "" || j.repo.Branch != j.before.branch {
		return changed, &project
	}
	return changed, nil
}

func (j *RefChange) SaveFailed(state *contracts.Snapshot) {
	if row, ok := state.RepoRefs[j.key]; ok && row.Generation == j.generation {
		row.State, row.Error = contracts.LoadError, "Repository state could not be saved."
		state.RepoRefs[j.key] = row
	}
}
