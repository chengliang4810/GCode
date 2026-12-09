package remote

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"gcode/internal/contracts"
)

const (
	projectFilesPath     = "/v1/project-files"
	projectPreviewPath   = "/v1/project-files/preview"
	sessionDirectoryPath = "/v1/session-directory"
	sessionPreviewPath   = "/v1/session-directory/preview"
)

func (s Server) workspaceFileHandlers(mux *http.ServeMux) {
	projectScope := func(r contracts.ProjectPathRequest) bool { return r.ProjectID != "" }
	sessionScope := func(r contracts.SessionPathRequest) bool { return r.SessionID != "" }
	mux.HandleFunc("POST "+projectFilesPath, workspaceFileHandler(s, contracts.ProjectFilesService.ListProjectFiles, projectScope))
	mux.HandleFunc("POST "+projectPreviewPath, workspaceFileHandler(s, contracts.ProjectFilesService.PreviewProjectFile, projectScope))
	mux.HandleFunc("GET "+projectDownloadPath, s.projectFileDownload)
	mux.HandleFunc("GET "+projectFileStreamPath, workspaceFileStreamHandler(s, "projectId", func(service contracts.WorkspaceFileStreamService, ctx context.Context, id, path string) (io.ReadCloser, int64, error) {
		return service.OpenProjectFile(ctx, contracts.ProjectPathRequest{ProjectID: id, Path: path})
	}))
	mux.HandleFunc("GET "+sessionFileStreamPath, workspaceFileStreamHandler(s, "sessionId", func(service contracts.WorkspaceFileStreamService, ctx context.Context, id, path string) (io.ReadCloser, int64, error) {
		return service.OpenSessionFile(ctx, contracts.SessionPathRequest{SessionID: id, Path: path})
	}))
	mux.HandleFunc("POST "+sessionDirectoryPath, workspaceFileHandler(s, contracts.SessionDirectoryService.ListSessionDirectory, sessionScope))
	mux.HandleFunc("POST "+sessionPreviewPath, workspaceFileHandler(s, contracts.SessionDirectoryService.PreviewSessionFile, sessionScope))
}

func workspaceFileHandler[Service, Request, Result any](
	server Server,
	handle func(Service, context.Context, Request) (Result, error),
	hasScope func(Request) bool,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		service, ok := any(server.Core).(Service)
		if !ok {
			http.Error(w, "workspace files unavailable", http.StatusNotImplemented)
			return
		}
		var request Request
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil || !hasScope(request) || decoder.Decode(new(any)) != io.EOF {
			http.Error(w, "invalid workspace files request", http.StatusBadRequest)
			return
		}
		result, err := handle(service, r.Context(), request)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, result)
	}
}

func (c *Client) ListProjectFiles(ctx context.Context, request contracts.ProjectPathRequest) (contracts.ProjectFilesResult, error) {
	var result contracts.ProjectFilesResult
	err := c.readWorkspaceFiles(ctx, projectFilesPath, request, &result)
	return result, err
}

func (c *Client) PreviewProjectFile(ctx context.Context, request contracts.ProjectPathRequest) (contracts.ProjectFilePreview, error) {
	var result contracts.ProjectFilePreview
	err := c.readWorkspaceFiles(ctx, projectPreviewPath, request, &result)
	return result, err
}

func (c *Client) ListSessionDirectory(ctx context.Context, request contracts.SessionPathRequest) (contracts.ProjectFilesResult, error) {
	var result contracts.ProjectFilesResult
	err := c.readWorkspaceFiles(ctx, sessionDirectoryPath, request, &result)
	return result, err
}

func (c *Client) PreviewSessionFile(ctx context.Context, request contracts.SessionPathRequest) (contracts.ProjectFilePreview, error) {
	var result contracts.ProjectFilePreview
	err := c.readWorkspaceFiles(ctx, sessionPreviewPath, request, &result)
	return result, err
}

func (c *Client) readWorkspaceFiles(ctx context.Context, endpoint string, request, target any) error {
	response, err := c.request(ctx, http.MethodPost, endpoint, request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	return json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(target)
}
