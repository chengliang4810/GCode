package remote

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"gcode/internal/contracts"
)

var _ contracts.ModelMetadataService = (*Client)(nil)

func (s Server) modelMetadataHandlers(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/model-metadata", func(w http.ResponseWriter, r *http.Request) {
		service, ok := s.Core.(contracts.ModelMetadataService)
		if !ok {
			http.Error(w, "model metadata unavailable", http.StatusNotImplemented)
			return
		}
		result, err := service.LookupModelMetadata(r.Context(), contracts.ModelQuery{
			ID: r.URL.Query().Get("id"), BaseURL: r.URL.Query().Get("baseUrl"),
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, result)
	})
}

func (c *Client) LookupModelMetadata(ctx context.Context, q contracts.ModelQuery) (contracts.ModelMetadata, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	query := url.Values{"id": {q.ID}, "baseUrl": {q.BaseURL}}
	return requestJSON[contracts.ModelMetadata](ctx, c, http.MethodGet, "/v1/model-metadata?"+query.Encode(), nil, 64<<10)
}
