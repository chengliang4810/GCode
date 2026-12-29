package remote

import (
	"context"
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
	s.worktreeHandlers(mux)
	mux.HandleFunc("POST /v1/git-patch", workspaceReadHandler(s, "git patch", contracts.GitPatchService.GitPatch, func(r contracts.GitPatchRequest) bool { return r.Scope.ProjectID != "" || r.Scope.SessionID != "" }))
	mux.HandleFunc("POST /v1/git-history", workspaceReadHandler(s, "git history", contracts.GitHistoryService.ListGitHistory, nil))
	mux.HandleFunc("POST /v1/session-files", workspaceReadHandler(s, "session files", contracts.SessionFilesService.ListSessionFiles, nil))
	mux.HandleFunc("POST /v1/linked-files/read", workspaceReadHandler(s, "linked file", contracts.WorkspaceLinkedFileService.ReadWorkspaceLinkedFile, func(r contracts.LinkedFileRequest) bool {
		return r.SessionID != ""
	}))
	projectScope := func(r contracts.ProjectPathRequest) bool { return r.ProjectID != "" }
	sessionScope := func(r contracts.SessionPathRequest) bool { return r.SessionID != "" }
	mux.HandleFunc("POST "+projectFilesPath, workspaceReadHandler(s, "workspace files", contracts.ProjectFilesService.ListProjectFiles, projectScope))
	mux.HandleFunc("POST "+projectPreviewPath, workspaceReadHandler(s, "workspace files", contracts.ProjectFilesService.PreviewProjectFile, projectScope))
	mux.HandleFunc("GET "+projectDownloadPath, s.projectFileDownload)
	mux.HandleFunc("GET "+projectFileStreamPath, workspaceFileStreamHandler(s, "projectId", func(service contracts.WorkspaceFileStreamService, ctx context.Context, id, path string) (io.ReadCloser, int64, error) {
		return service.OpenProjectFile(ctx, contracts.ProjectPathRequest{ProjectID: id, Path: path})
	}))
	mux.HandleFunc("GET "+sessionFileStreamPath, workspaceFileStreamHandler(s, "sessionId", func(service contracts.WorkspaceFileStreamService, ctx context.Context, id, path string) (io.ReadCloser, int64, error) {
		return service.OpenSessionFile(ctx, contracts.SessionPathRequest{SessionID: id, Path: path})
	}))
	mux.HandleFunc("POST "+sessionDirectoryPath, workspaceReadHandler(s, "workspace files", contracts.SessionDirectoryService.ListSessionDirectory, sessionScope))
	mux.HandleFunc("POST "+sessionPreviewPath, workspaceReadHandler(s, "workspace files", contracts.SessionDirectoryService.PreviewSessionFile, sessionScope))
}

func workspaceReadHandler[Service, Request, Result any](
	server Server, name string,
	handle func(Service, context.Context, Request) (Result, error),
	hasScope func(Request) bool,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		service, ok := any(server.Core).(Service)
		if !ok {
			http.Error(w, name+" unavailable", http.StatusNotImplemented)
			return
		}
		var request Request
		if !decodeWorkspaceRequest(w, r, &request) || (hasScope != nil && !hasScope(request)) {
			http.Error(w, "invalid "+name+" request", http.StatusBadRequest)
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
	return requestJSON[contracts.ProjectFilesResult](ctx, c, http.MethodPost, projectFilesPath, request, 8<<20)
}

func (c *Client) PreviewProjectFile(ctx context.Context, request contracts.ProjectPathRequest) (contracts.ProjectFilePreview, error) {
	return requestJSON[contracts.ProjectFilePreview](ctx, c, http.MethodPost, projectPreviewPath, request, 8<<20)
}

func (c *Client) ListSessionDirectory(ctx context.Context, request contracts.SessionPathRequest) (contracts.ProjectFilesResult, error) {
	return requestJSON[contracts.ProjectFilesResult](ctx, c, http.MethodPost, sessionDirectoryPath, request, 8<<20)
}

func (c *Client) PreviewSessionFile(ctx context.Context, request contracts.SessionPathRequest) (contracts.ProjectFilePreview, error) {
	return requestJSON[contracts.ProjectFilePreview](ctx, c, http.MethodPost, sessionPreviewPath, request, 8<<20)
}
