package remote

import (
	"context"
	"net/http"

	"gcode/internal/contracts"
)

var _ contracts.LinkedFileService = (*Client)(nil)

func (c *Client) ListSessionFiles(ctx context.Context, request contracts.SessionFilesRequest) (contracts.SessionFilesResult, error) {
	return requestJSON[contracts.SessionFilesResult](ctx, c, http.MethodPost, "/v1/session-files", request, 32<<20)
}

func (c *Client) ReadLinkedFile(ctx context.Context, request contracts.LinkedFileRequest) (contracts.LinkedFileResult, error) {
	return requestJSON[contracts.LinkedFileResult](ctx, c, http.MethodPost, "/v1/linked-files/read", request, 128<<20)
}
