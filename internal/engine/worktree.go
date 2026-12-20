package engine

import (
	"context"
	"errors"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
	registry "gcode/internal/providers"
	goals "gcode/internal/session/goal"
	"gcode/internal/session/tree"
	"gcode/internal/workspace"
)

func (e *Engine) checkoutRequestLocked(ctx context.Context, projectID, requestID string, plan contracts.CheckoutPlan) (gitworkspace.CheckoutRequest, error) {
	project, err := e.worktreeProjectLocked(ctx, projectID)
	if err != nil {
		return gitworkspace.CheckoutRequest{}, err
	}
	if err := gitworkspace.CheckBranch(e.state.RepoRefs, projectID); err != nil {
		return gitworkspace.CheckoutRequest{}, err
	}
	return gitworkspace.CheckoutRequest{ID: requestID, RootID: e.storage.ActiveRootID(), Settings: e.state.Settings.General, Project: project, Plan: plan}, nil
}

func (e *Engine) branchCheckout(ctx context.Context, command tree.Fork, plan contracts.CheckoutPlan) error {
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
	if prior, exists := e.library.Creation(command.RequestID); exists {
		err := e.withStateUnlocked(false, func() error { return e.journal.VerifyFork(prior, command) })
		e.mu.Unlock()
		return err
	}
	request, err := e.checkoutRequestLocked(ctx, projectID, command.RequestID, plan)
	e.mu.Unlock()
	if err != nil {
		return err
	}
	return e.git.Checkout(ctx, e.storage, request, func(job context.Context, checkout *gitworkspace.Checkout) error {
		_, err := e.fork(job, command, checkout)
		return err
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
