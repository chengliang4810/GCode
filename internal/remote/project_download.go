package remote

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"gcode/internal/contracts"
)

const projectDownloadPath = "/v1/project-files/download"

func (s Server) projectFileDownload(w http.ResponseWriter, r *http.Request) {
	projectID, path, ok := parseWorkspaceDownloadQuery(r.URL.RawQuery, "projectId")
	if !ok {
		http.Error(w, "invalid project file download request", http.StatusBadRequest)
		return
	}
	service, ok := s.Core.(contracts.ProjectFileDownloadService)
	if !ok {
		http.Error(w, "project file download unavailable", http.StatusNotImplemented)
		return
	}
	revoked, active := s.deviceRevocation(r)
	if !active {
		Unauthorized(w)
		return
	}
	ctx, cancel := cancelOnRevocation(r.Context(), revoked)
	defer cancel()
	output := newDownloadResponseWriter(w, ctx, revoked)
	data, err := service.ReadProjectFileDownload(ctx, contracts.ProjectPathRequest{
		ProjectID: projectID, Path: path,
	})
	output.projectFile(r, data, err)
}

func (output downloadResponseWriter) projectFile(r *http.Request, data []byte, err error) {
	w := output.ResponseWriter
	if !output.active() {
		Unauthorized(w)
		return
	}
	if err != nil {
		http.Error(w, "project file cannot be downloaded", http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment")
	w.Header().Set("ETag", fmt.Sprintf(`"%x"`, sha256.Sum256(data)))
	http.ServeContent(output, r, "", time.Time{}, bytes.NewReader(data))
}

// ProjectFileDownload contains the new bytes, or NotModified when the caller
// should reuse its existing copy. ETag is opaque and includes its quotes.
type ProjectFileDownload struct {
	Data        []byte
	ETag        string
	NotModified bool
}

func (c *Client) DownloadProjectFile(ctx context.Context, request contracts.ProjectPathRequest, etag string) (ProjectFileDownload, error) {
	query := url.Values{"projectId": {request.ProjectID}, "path": {request.Path}}
	req, err := c.newRequest(ctx, http.MethodGet, projectDownloadPath+"?"+query.Encode(), nil)
	if err != nil {
		return ProjectFileDownload{}, err
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	response, err := c.sendAcceptingStatus(req, http.StatusNotModified)
	if err != nil {
		return ProjectFileDownload{}, err
	}
	defer response.Body.Close()
	result := ProjectFileDownload{ETag: response.Header.Get("ETag")}
	switch response.StatusCode {
	case http.StatusNotModified:
		result.NotModified = true
	case http.StatusOK:
		result.Data, err = io.ReadAll(io.LimitReader(response.Body, contracts.ProjectFileDownloadLimit+1))
		if err != nil {
			return ProjectFileDownload{}, err
		}
		if len(result.Data) > contracts.ProjectFileDownloadLimit {
			return ProjectFileDownload{}, fmt.Errorf("project file download exceeds %d bytes", contracts.ProjectFileDownloadLimit)
		}
	default:
		return ProjectFileDownload{}, fmt.Errorf("unexpected project file download status: %d", response.StatusCode)
	}
	return result, nil
}
