package remote

import (
	"context"
	"net/http"

	"gcode/internal/contracts"
)

func (c *Client) ListGitHistory(ctx context.Context, request contracts.GitHistoryRequest) (contracts.GitHistoryResult, error) {
	return requestJSON[contracts.GitHistoryResult](ctx, c, http.MethodPost, "/v1/git-history", request, 16<<20)
}

func (c *Client) GitPatch(ctx context.Context, request contracts.GitPatchRequest) (string, error) {
	return requestJSON[string](ctx, c, http.MethodPost, "/v1/git-patch", request, 1<<20)
}
