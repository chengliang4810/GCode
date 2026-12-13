package remote

import (
	"context"
	"net/http"

	"gcode/internal/contracts"
)

func (c *Client) ListGitHistory(ctx context.Context, request contracts.GitHistoryRequest) (contracts.GitHistoryResult, error) {
	return requestJSON[contracts.GitHistoryResult](ctx, c, http.MethodPost, "/v1/git-history", request, 16<<20)
}
