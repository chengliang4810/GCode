package remote

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"gcode/internal/contracts"
)

const (
	projectFileStreamPath = "/v1/project-files/stream"
	sessionFileStreamPath = "/v1/session-directory/stream"
)

func parseWorkspaceDownloadQuery(rawQuery, scopeKey string) (scopeID, path string, ok bool) {
	query, err := url.ParseQuery(rawQuery)
	if err != nil || len(query) != 2 {
		return "", "", false
	}
	ids, paths := query[scopeKey], query["path"]
	if len(ids) != 1 || len(paths) != 1 || ids[0] == "" || paths[0] == "" {
		return "", "", false
	}
	return ids[0], paths[0], true
}

func workspaceFileStreamHandler(s Server, scopeKey string, open func(contracts.WorkspaceFileStreamService, context.Context, string, string) (io.ReadCloser, int64, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		scopeID, path, ok := parseWorkspaceDownloadQuery(r.URL.RawQuery, scopeKey)
		if !ok {
			http.Error(w, "invalid workspace file download request", http.StatusBadRequest)
			return
		}
		service, ok := s.Core.(contracts.WorkspaceFileStreamService)
		if !ok {
			http.Error(w, "workspace file download unavailable", http.StatusNotImplemented)
			return
		}
		revoked, active := s.deviceRevocation(r)
		if !active {
			Unauthorized(w)
			return
		}
		ctx, cancel := cancelOnRevocation(r.Context(), revoked)
		defer cancel()
		file, size, err := open(service, ctx, scopeID, path)
		if err != nil {
			http.Error(w, "workspace file cannot be downloaded", http.StatusBadRequest)
			return
		}
		closeFile := sync.OnceFunc(func() { _ = file.Close() })
		defer closeFile()
		stopClose := context.AfterFunc(ctx, closeFile)
		defer stopClose()
		if ctx.Err() != nil || streamRevoked(revoked) {
			Unauthorized(w)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", "attachment")
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		output := newDownloadResponseWriter(w, ctx, revoked)
		output.WriteHeader(http.StatusOK)
		if _, err := io.CopyN(output, file, size); err != nil {
			// A short stream must fail at the client even after the status was sent.
			panic(http.ErrAbortHandler)
		}
	}
}

type downloadResponseWriter struct {
	http.ResponseWriter
	controller *http.ResponseController
	ctx        context.Context
	revoked    <-chan struct{}
}

func newDownloadResponseWriter(w http.ResponseWriter, ctx context.Context, revoked <-chan struct{}) downloadResponseWriter {
	return downloadResponseWriter{ResponseWriter: w, controller: http.NewResponseController(w), ctx: ctx, revoked: revoked}
}

func (w downloadResponseWriter) active() bool {
	return w.ctx.Err() == nil && !streamRevoked(w.revoked)
}

func (w downloadResponseWriter) WriteHeader(status int) {
	if !w.active() {
		panic(http.ErrAbortHandler)
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w downloadResponseWriter) Write(p []byte) (int, error) {
	if !w.active() {
		panic(http.ErrAbortHandler)
	}
	_ = w.controller.SetWriteDeadline(time.Now().Add(30 * time.Second))
	n, err := w.ResponseWriter.Write(p)
	if err == nil {
		err = w.controller.Flush()
	}
	if err != nil {
		// ServeContent ignores copy errors, so abort the response explicitly.
		panic(http.ErrAbortHandler)
	}
	_ = w.controller.SetWriteDeadline(time.Time{})
	return n, nil
}

// CopyProjectFile streams the requested file to dst. On error, dst can contain partial data.
func (c *Client) CopyProjectFile(ctx context.Context, request contracts.ProjectPathRequest, dst io.Writer) error {
	return c.copyWorkspaceFile(ctx, projectFileStreamPath, url.Values{"projectId": {request.ProjectID}, "path": {request.Path}}, dst)
}

// CopySessionFile streams a file relative to the session's working directory.
// On error, dst can contain partial data.
func (c *Client) CopySessionFile(ctx context.Context, request contracts.SessionPathRequest, dst io.Writer) error {
	return c.copyWorkspaceFile(ctx, sessionFileStreamPath, url.Values{"sessionId": {request.SessionID}, "path": {request.Path}}, dst)
}

func (c *Client) copyWorkspaceFile(ctx context.Context, endpoint string, query url.Values, dst io.Writer) error {
	response, err := c.request(ctx, http.MethodGet, endpoint+"?"+query.Encode(), nil)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected workspace file download status: %d", response.StatusCode)
	}
	_, err = io.Copy(dst, response.Body)
	return err
}
