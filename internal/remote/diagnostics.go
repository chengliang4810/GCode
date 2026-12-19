package remote

import (
	"context"
	"errors"
	"io"
	"net/http"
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
