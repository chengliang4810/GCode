package remote

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/diagnostics"
)

func (s Server) exportDiagnostics(w http.ResponseWriter, r *http.Request) {
	service, ok := s.Core.(contracts.DiagnosticsService)
	if !ok {
		http.Error(w, "diagnostics unavailable", http.StatusNotImplemented)
		return
	}
	data, err := service.ExportDiagnostics(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (c *Client) ExportDiagnostics(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	req, err := c.newRequest(ctx, http.MethodGet, "/v1/diagnostics", nil)
	if err != nil {
		return nil, err
	}
	response, err := c.send(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, diagnostics.MaxArchiveBytes+1))
	if len(data) > diagnostics.MaxArchiveBytes {
		return nil, errors.New("diagnostic archive exceeds size limit")
	}
	return data, err
}

func (s Server) modelRequests(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	service, ok := s.Core.(contracts.DiagnosticsService)
	if !ok {
		http.Error(w, "diagnostics unavailable", http.StatusNotImplemented)
		return
	}
	query := r.URL.Query()
	if !query.Has("id") {
		var page diagnostics.RequestQuery
		var err error
		if query.Has("page") {
			page.Page, err = strconv.Atoi(query.Get("page"))
		}
		if query.Has("until") && err == nil {
			page.Until, err = strconv.ParseInt(query.Get("until"), 10, 64)
		}
		if err != nil || page.Page < 0 || page.Until < 0 {
			http.Error(w, "invalid request page", http.StatusBadRequest)
			return
		}
		requests, err := service.ListModelRequests(r.Context(), page)
		if err != nil {
			http.Error(w, "model requests unavailable", http.StatusInternalServerError)
			return
		}
		writeJSON(w, requests)
		return
	}
	data, err := service.ReadModelRequest(r.Context(), query.Get("id"), diagnostics.RequestView(query.Get("view")))
	if err != nil {
		http.Error(w, "model request unavailable", http.StatusNotFound)
		return
	}
	writeJSON(w, data)
}

func (c *Client) ListModelRequests(ctx context.Context, page diagnostics.RequestQuery) (diagnostics.RequestList, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	q := url.Values{"page": {strconv.Itoa(page.Page)}, "until": {strconv.FormatInt(page.Until, 10)}}
	return requestJSON[diagnostics.RequestList](ctx, c, http.MethodGet, "/v1/diagnostics/requests?"+q.Encode(), nil, 2<<20)
}

func (c *Client) ReadModelRequest(ctx context.Context, id string, view diagnostics.RequestView) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	q := url.Values{"id": {id}, "view": {string(view)}}
	return requestJSON[string](ctx, c, http.MethodGet, "/v1/diagnostics/requests?"+q.Encode(), nil, 64<<20)
}
