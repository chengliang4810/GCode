package engine

import (
	"context"
	"errors"
	registry "gcode/internal/providers"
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

func (e *Engine) gitCommand(ctx context.Context, command contracts.ChangeGitRef) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return err
	}
	request := *command.Git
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
	switching := command.Action == contracts.GitSwitchRef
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
			row.State, row.Error, row.SwitchError, row.Rows = contracts.LoadReady, "", "", repo.Refs
			repo.Apply(&e.state, project.ID)
			for i := range e.state.Sessions {
				session := &e.state.Sessions[i]
				if session.ProjectID == project.ID && gitworkspace.SameRecordedPath(session.CWD, project.Path) {
					session.Branch = repo.Branch
					session.SourceContext = gitworkspace.Source(repo, session.CWD, session.WorktreeID)
					e.journal.MarkDirty(session.ID)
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

// A conversation branch that needs its own worktree prepares the checkout on
// the service caller's worker, outside the state mutex, then creates the
// conversation under that mutex. The new conversation is a top-level one, so a
// failed creation must release the checkout it never accepted.
func (e *Engine) branchCheckout(ctx context.Context, command contracts.ForkSession) error {
	e.mu.Lock()
	if err := e.checkLocked(ctx); err != nil {
		e.mu.Unlock()
		return err
	}
	parentID := command.SessionID
	index := e.state.SessionIndex(parentID)
	if index < 0 {
		e.mu.Unlock()
		return errors.New("parent session not found")
	}
	parent := e.state.Sessions[index]
	var project contracts.Project
	for _, candidate := range e.state.Projects {
		if candidate.ID == parent.ProjectID {
			project = candidate
			break
		}
	}
	if project.ID == "" {
		e.mu.Unlock()
		return errors.New("choose a project before branching into a new worktree")
	}
	for _, refs := range e.state.RepoRefs {
		if refs.Scope.ProjectID == project.ID && refs.Switching != "" {
			e.mu.Unlock()
			return errors.New("wait for the project's branch switch to finish")
		}
	}
	if command.RequestID != "" {
		for _, session := range e.state.Sessions {
			if session.CreationRequestID == command.RequestID {
				e.mu.Unlock()
				return nil
			}
		}
	}
	storageRootID := e.storage.ActiveRootID()
	dataDirectory, err := e.storage.Resolve(storageRootID)
	if err != nil {
		e.mu.Unlock()
		return err
	}
	general := e.state.Settings.General
	jobCtx, finish, err := e.git.Begin(ctx, project.ID, gitworkspace.Prepare, command.RequestID)
	e.mu.Unlock()
	if err != nil {
		return err
	}
	defer finish()
	checkout, err := gitworkspace.PrepareCheckout(jobCtx, general, project, *command.Checkout, dataDirectory)
	if err != nil {
		return errors.Join(err, gitworkspace.Cleanup(checkout))
	}
	checkout.SetStorageRoot(storageRootID)
	if err := e.forkSession(jobCtx, command, checkout); err != nil {
		return errors.Join(err, gitworkspace.Cleanup(checkout))
	}
	if checkout.Owned && !checkout.Accepted {
		return errors.Join(errors.New("the conversation branch did not accept the prepared checkout"), gitworkspace.Cleanup(checkout))
	}
	return nil
}

// Checkout preparation runs on the service caller's worker, outside the state
// mutex. The UI still communicates with this core using typed Go commands.
func (e *Engine) checkoutSend(ctx context.Context, command contracts.SendMessage) error {
	e.mu.Lock()
	if err := e.checkLocked(ctx); err != nil {
		e.mu.Unlock()
		return err
	}
	projectID := command.Send.ProjectID
	if projectID == "" {
		projectID = command.ProjectID
	}
	var project contracts.Project
	for _, candidate := range e.state.Projects {
		if candidate.ID == projectID {
			project = candidate
			break
		}
	}
	if project.ID == "" {
		e.mu.Unlock()
		if projectID == "" && command.Send.Checkout.Kind == contracts.CheckoutCurrent && command.Send.Checkout.Branch == "" {
			return e.sendMessage(ctx, command, nil, nil)
		}
		return errors.New("choose a project before selecting a checkout")
	}
	if strings.TrimSpace(command.Send.Text) == "" && len(command.Send.Attachments) == 0 {
		e.mu.Unlock()
		return errors.New("message is empty")
	}
	if command.Send.RequestID != "" {
		for _, run := range e.state.Runs {
			if run.RequestID == command.Send.RequestID {
				e.mu.Unlock()
				return nil
			}
		}
	}
	cfg, err := e.projectProfileLocked(project.Path)
	if err != nil {
		e.mu.Unlock()
		return err
	}
	if command.Send.ModelID == "" {
		selected, err := registry.Preferred(cfg.Providers, cfg.Settings.ModelPicker)
		if err != nil {
			e.mu.Unlock()
			return err
		}
		send := *command.Send
		send.ModelID = selected.ModelID
		if send.ReasoningLevel == "" {
			send.ReasoningLevel = selected.Reasoning
		}
		command.Send = &send
	}
	provider, selected, err := registry.Resolve(cfg.Providers, command.Send.ModelID)
	if err != nil {
		e.mu.Unlock()
		return err
	}
	if _, err := selected.ResolveEffort(command.Send.ReasoningLevel); err != nil {
		e.mu.Unlock()
		return err
	}
	if _, err := e.bindModelLocked(provider, selected); err != nil {
		e.mu.Unlock()
		return err
	}
	prompt := command.Send.Text
	fields := strings.Fields(contracts.PlainPrompt(prompt))
	goal := len(fields) > 0 && fields[0] == "/goal" && len(command.Send.Attachments) == 0
	if goal {
		if _, _, err := e.promptResourcesLocked(project.Path, prompt); err != nil {
			e.mu.Unlock()
			return err
		}
		objective := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(contracts.PlainPrompt(prompt)), "/goal"))
		if objective == "pause" || objective == "resume" || objective == "clear" {
			e.mu.Unlock()
			return errors.New("no goal is set in this conversation")
		}
		if err := (&contracts.GoalInput{Objective: objective}).Validate(); err != nil {
			e.mu.Unlock()
			return err
		}
	} else {
		prompt, err = e.expandPromptLocked(project.Path, prompt)
		if err != nil {
			e.mu.Unlock()
			return err
		}
	}
	input, err := e.inputMessageLocked(prompt, command.Send.Attachments)
	if err != nil {
		e.mu.Unlock()
		return err
	}
	for _, refs := range e.state.RepoRefs {
		if refs.Scope.ProjectID == project.ID && refs.Switching != "" {
			e.mu.Unlock()
			return errors.New("wait for the project's branch switch to finish")
		}
	}
	dataDirectory := e.storage.Directory()
	storageRootID := e.storage.ActiveRootID()
	if command.Send.Checkout.Kind == contracts.CheckoutNew {
		dataDirectory, err = e.storage.Resolve(storageRootID)
		if err != nil {
			e.mu.Unlock()
			return err
		}
	}
	general := e.state.Settings.General
	jobCtx, finish, err := e.git.Begin(ctx, project.ID, gitworkspace.Prepare, command.Send.RequestID)
	e.mu.Unlock()
	if err != nil {
		return err
	}
	defer finish()
	checkout, err := gitworkspace.PrepareCheckout(jobCtx, general, project, *command.Send.Checkout, dataDirectory)
	if err != nil {
		return errors.Join(err, gitworkspace.Cleanup(checkout))
	}
	checkout.SetStorageRoot(storageRootID)
	prepared := &preparedInput{prompt: prompt, message: input}
	if err := e.sendMessage(jobCtx, command, checkout, prepared); err != nil {
		return errors.Join(err, gitworkspace.Cleanup(checkout))
	}
	// A non-run command cannot silently consume a newly created checkout.
	if checkout.Owned && !checkout.Accepted {
		return errors.Join(errors.New("the message did not accept the prepared checkout"), gitworkspace.Cleanup(checkout))
	}
	return nil
}
