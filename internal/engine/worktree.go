package engine

import (
	"context"
	"errors"
	registry "gcode/internal/providers"
	goals "gcode/internal/session/goal"
	"gcode/internal/workspace"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
)

func (e *Engine) gitMutationLocked(ctx context.Context, projectID string) (context.Context, func(), error) {
	for _, refs := range e.state.RepoRefs {
		if refs.Scope.ProjectID == projectID && (refs.State == contracts.LoadLoading || refs.Switching != "") {
			return nil, nil, gitworkspace.ErrBusy
		}
	}
	return e.git.Begin(ctx, projectID, gitworkspace.Exclusive, "")
}

func (e *Engine) projectForGitLocked(scope contracts.RepoRefScope) (contracts.Project, error) {
	if scope.TargetID != "local" {
		return contracts.Project{}, errors.New("choose a project on this host")
	}
	for _, project := range e.state.Projects {
		if project.ID == scope.ProjectID && gitworkspace.SameRecordedPath(project.Path, scope.RepoPath) {
			return project, nil
		}
	}
	return contracts.Project{}, errors.New("repository does not match the selected project")
}

func (e *Engine) gitCommand(ctx context.Context, request contracts.ChangeGitRef) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return err
	}
	project, err := e.projectForGitLocked(request.Scope)
	if err != nil {
		return err
	}
	key := request.Scope.Key()
	if e.state.RepoRefs == nil {
		e.state.RepoRefs = map[string]contracts.RepoRefs{}
	}
	current := e.state.RepoRefs[key]
	for _, refs := range e.state.RepoRefs {
		if refs.Scope.ProjectID == project.ID && (refs.State == contracts.LoadLoading || refs.Switching != "") {
			return gitworkspace.ErrBusy
		}
	}
	access := gitworkspace.Read
	switching := request.Action == contracts.GitSwitchRef
	if switching {
		for sid := range e.runs {
			if index := e.state.SessionIndex(sid); index >= 0 && e.state.Sessions[index].ProjectID == project.ID {
				return errors.New("stop active project sessions before switching branches")
			}
		}
		current.Switching, current.SwitchError = request.Ref, ""
		access = gitworkspace.Exclusive
	} else {
		current.State, current.Error = contracts.LoadLoading, ""
	}
	jobCtx, finish, err := e.git.Begin(e.background, project.ID, access, "")
	if err != nil {
		return err
	}
	before := gitworkspace.Observe(project)
	current.Scope, current.Generation = request.Scope, current.Generation+1
	e.state.RepoRefs[key] = current
	e.publishLocked(contracts.Event{Kind: contracts.EventGitRefsChanged})
	go func() {
		defer finish()
		var repo *gitworkspace.Repository
		var jobErr error
		if switching {
			_, jobErr = gitworkspace.Output(jobCtx, project.Path, "switch", "--", request.Ref)
		}
		if jobErr == nil {
			repo, jobErr = gitworkspace.Inspect(jobCtx, project.Path)
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.closed {
			return
		}
		row := e.state.RepoRefs[key]
		if _, err := e.projectForGitLocked(request.Scope); err != nil {
			delete(e.state.RepoRefs, key)
			return
		}
		row.Switching = ""
		if jobErr != nil {
			if switching {
				row.SwitchError = jobErr.Error()
			} else {
				row.State, row.Error = contracts.LoadError, jobErr.Error()
			}
		} else {
			row.State, row.Error, row.SwitchError = contracts.LoadReady, "", ""
			if switching {
				repo.Apply(&e.state, project.ID)
			}
			if switching || before.Apply(repo, &e.state) {
				row.Rows = repo.Refs
				for i := range e.state.Sessions {
					session := &e.state.Sessions[i]
					if session.ProjectID == project.ID && gitworkspace.SameRecordedPath(session.CWD, project.Path) {
						session.Branch = repo.Branch
						session.SourceContext = gitworkspace.Source(repo, session.CWD, session.WorktreeID)
						e.journal.MarkDirty(session.ID)
					}
				}
			}
		}
		e.state.RepoRefs[key] = row
		if err := e.persistLocked(); err != nil {
			row.State, row.Error = contracts.LoadError, "Repository state could not be saved."
			e.state.RepoRefs[key] = row
		}
		e.publishLocked(contracts.Event{Kind: contracts.EventGitRefsChanged})
	}()
	return nil
}

func (e *Engine) checkoutRequestLocked(ctx context.Context, projectID, requestID string, plan contracts.CheckoutPlan) (gitworkspace.CheckoutRequest, error) {
	project, err := e.worktreeProjectLocked(ctx, projectID)
	if err != nil {
		return gitworkspace.CheckoutRequest{}, err
	}
	for _, refs := range e.state.RepoRefs {
		if refs.Scope.ProjectID == projectID && refs.Switching != "" {
			return gitworkspace.CheckoutRequest{}, errors.New("wait for the project's branch switch to finish")
		}
	}
	return gitworkspace.CheckoutRequest{ID: requestID, RootID: e.storage.ActiveRootID(), Settings: e.state.Settings.General, Project: project, Plan: plan}, nil
}

func (e *Engine) branchCheckout(ctx context.Context, command contracts.ForkSession) error {
	e.mu.Lock()
	index := e.state.SessionIndex(command.SessionID)
	if index < 0 {
		e.mu.Unlock()
		return errors.New("parent session not found")
	}
	projectID := e.state.Sessions[index].ProjectID
	if projectID == "" {
		e.mu.Unlock()
		return errors.New("choose a project before branching into a new worktree")
	}
	if e.library.Created(command.RequestID) {
		e.mu.Unlock()
		return nil
	}
	request, err := e.checkoutRequestLocked(ctx, projectID, command.RequestID, *command.Checkout)
	e.mu.Unlock()
	if err != nil {
		return err
	}
	return e.git.Checkout(ctx, e.storage, request, func(job context.Context, checkout *gitworkspace.Checkout) error {
		return e.forkSession(job, command, checkout)
	})
}

func (e *Engine) checkoutSend(ctx context.Context, command contracts.SendMessage) error {
	if command.ProjectID == "" {
		if command.Checkout.Kind == contracts.CheckoutCurrent && command.Checkout.Branch == "" {
			return e.sendMessage(ctx, command, nil, nil)
		}
		return errors.New("choose a project before selecting a checkout")
	}
	if strings.TrimSpace(command.Text) == "" && len(command.Attachments) == 0 {
		return errors.New("message is empty")
	}
	e.mu.Lock()
	request, err := e.checkoutRequestLocked(ctx, command.ProjectID, command.RequestID, *command.Checkout)
	if err != nil {
		e.mu.Unlock()
		return err
	}
	if e.library.Submitted(command.RequestID) {
		e.mu.Unlock()
		return nil
	}
	prepared, err := e.checkoutInputLocked(request.Project, &command)
	e.mu.Unlock()
	if err != nil {
		return err
	}
	return e.git.Checkout(ctx, e.storage, request, func(job context.Context, checkout *gitworkspace.Checkout) error {
		return e.sendMessage(job, command, checkout, prepared)
	})
}

func (e *Engine) checkoutInputLocked(project contracts.Project, command *contracts.SendMessage) (*preparedInput, error) {
	cfg, err := e.projectProfileLocked(project.Path)
	if err != nil {
		return nil, err
	}
	if command.ModelID == "" {
		selected, err := registry.Preferred(cfg.Providers, cfg.Settings.ModelPicker)
		if err != nil {
			return nil, err
		}
		command.ModelID = selected.ModelID
		if command.ReasoningLevel == "" {
			command.ReasoningLevel = selected.Reasoning
		}
	}
	provider, selected, err := registry.Resolve(cfg.Providers, command.ModelID)
	if err != nil {
		return nil, err
	}
	if _, err := selected.ResolveEffort(command.ReasoningLevel); err != nil {
		return nil, err
	}
	if _, err := e.bindModelLocked(provider, selected); err != nil {
		return nil, err
	}
	prompt := command.Text
	goal, err := goals.Parse(*command)
	if err != nil {
		return nil, err
	}
	if goal != nil {
		if goal.Goal == nil {
			return nil, errors.New("no goal is set in this conversation")
		}
		if _, _, err := e.promptResourcesLocked(project.Path, prompt); err != nil {
			return nil, err
		}
	} else {
		prompt, err = e.expandPromptLocked(project.Path, prompt)
		if err != nil {
			return nil, err
		}
	}
	files, err := workspace.ResolveAttachments(command.Attachments, e.state.Attachments)
	if err != nil {
		return nil, err
	}
	input, err := e.inputMessageLocked(prompt, files)
	if err != nil {
		return nil, err
	}

	return &preparedInput{prompt: prompt, message: input}, nil
}
