package remote

import (
	"context"
	"net/http"

	"gcode/internal/contracts"
)

func (s Server) worktreeHandlers(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/worktrees/list", workspaceReadHandler(s, "worktree list", contracts.WorktreeService.ListWorktrees, nil))
	mux.HandleFunc("POST /v1/worktrees/create", workspaceReadHandler(s, "worktree creation", func(service contracts.WorktreeService, ctx context.Context, request contracts.WorktreeCreateRequest) (contracts.Worktree, error) {
		return service.CreateWorktree(context.WithoutCancel(ctx), request)
	}, nil))
	mux.HandleFunc("POST /v1/worktrees/remove", workspaceReadHandler(s, "worktree removal", func(service contracts.WorktreeService, ctx context.Context, request contracts.WorktreeRemoveRequest) (struct{}, error) {
		return struct{}{}, service.RemoveWorktree(context.WithoutCancel(ctx), request)
	}, nil))
	mux.HandleFunc("POST /v1/git/status", workspaceReadHandler(s, "Git status", contracts.GitCommitService.GitStatus, nil))
	mux.HandleFunc("POST /v1/git/commit", workspaceReadHandler(s, "Git commit", func(service contracts.GitCommitService, ctx context.Context, request contracts.GitCommitRequest) (contracts.GitCommitResult, error) {
		return service.CommitGit(context.WithoutCancel(ctx), request)
	}, nil))
}

func (c *Client) ListWorktrees(ctx context.Context, request contracts.WorktreeListRequest) ([]contracts.WorktreeStatus, error) {
	return requestJSON[[]contracts.WorktreeStatus](ctx, c, http.MethodPost, "/v1/worktrees/list", request, 8<<20)
}

func (c *Client) CreateWorktree(ctx context.Context, request contracts.WorktreeCreateRequest) (contracts.Worktree, error) {
	return requestJSON[contracts.Worktree](ctx, c, http.MethodPost, "/v1/worktrees/create", request, 1<<20)
}

func (c *Client) RemoveWorktree(ctx context.Context, request contracts.WorktreeRemoveRequest) error {
	_, err := requestJSON[struct{}](ctx, c, http.MethodPost, "/v1/worktrees/remove", request, 1<<20)
	return err
}

func (c *Client) GitStatus(ctx context.Context, request contracts.GitHistoryRequest) (contracts.GitStatus, error) {
	return requestJSON[contracts.GitStatus](ctx, c, http.MethodPost, "/v1/git/status", request, 16<<20)
}

func (c *Client) CommitGit(ctx context.Context, request contracts.GitCommitRequest) (contracts.GitCommitResult, error) {
	return requestJSON[contracts.GitCommitResult](ctx, c, http.MethodPost, "/v1/git/commit", request, 1<<20)
}
