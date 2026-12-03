package remote

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"

	"gcode/internal/contracts"
)

func (s Server) trajectoryHandlers(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/model-trajectory", func(w http.ResponseWriter, r *http.Request) {
		service, ok := s.Core.(contracts.ModelTrajectoryService)
		if !ok {
			http.Error(w, "model trajectory unavailable", http.StatusNotImplemented)
			return
		}
		result, err := service.ReadModelTrajectory(r.Context(), r.URL.Query().Get("sessionId"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, result)
	})
	mux.HandleFunc("GET "+modelTrajectorySummaryPath, s.modelTrajectorySummary)
}

const modelTrajectorySummaryPath = "/v1/model-trajectory/summary"

func (s Server) modelTrajectorySummary(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ids, err := sessionScopeFromRequest(r)
	if err != nil || len(ids) != 1 {
		http.Error(w, "one conversation is required", http.StatusBadRequest)
		return
	}
	service, ok := s.Core.(contracts.ModelTrajectoryService)
	if !ok {
		http.Error(w, "model trajectory unavailable", http.StatusNotImplemented)
		return
	}
	// The same host read enforces the conversation identity and recording setting.
	trajectory, err := service.ReadModelTrajectory(r.Context(), ids[0])
	if err != nil || trajectory.SessionID != ids[0] {
		http.Error(w, "model trajectory could not be read", http.StatusBadRequest)
		return
	}
	result := contracts.ModelTrajectorySummary{
		SessionID: ids[0], Truncated: trajectory.Truncated,
		Calls: make([]contracts.ModelCallSummary, 0, len(trajectory.Records)),
	}
	for _, record := range trajectory.Records {
		if record.SessionID != ids[0] {
			http.Error(w, "model trajectory could not be read", http.StatusBadRequest)
			return
		}
		call := contracts.ModelCallSummary{
			ID: record.ID, Attempt: record.Attempt, StartedAt: record.StartedAt,
			Provider: record.Provider, ModelID: record.ModelID, Source: record.Source,
			HTTPStatus: record.HTTPStatus, Status: contracts.ModelCallRunning,
		}
		if record.CompletedAt != nil {
			duration := record.DurationMS
			call.DurationMS = &duration
			call.Status = contracts.ModelCallCompleted
		}
		if record.Error != "" {
			call.Status = contracts.ModelCallFailed
		}
		if record.Response != nil {
			usage := record.Response.Usage
			call.Usage = &usage
		}
		result.Calls = append(result.Calls, call)
	}
	writeJSON(w, result)
}

func (c *Client) ReadModelTrajectorySummary(ctx context.Context, sessionID string) (contracts.ModelTrajectorySummary, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	query := url.Values{"sessionId": {sessionID}}
	response, err := c.request(ctx, http.MethodGet, modelTrajectorySummaryPath+"?"+query.Encode(), nil)
	if err != nil {
		return contracts.ModelTrajectorySummary{}, err
	}
	defer response.Body.Close()
	var result contracts.ModelTrajectorySummary
	decoder := json.NewDecoder(io.LimitReader(response.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return contracts.ModelTrajectorySummary{}, err
	}
	if result.SessionID != sessionID || result.Calls == nil {
		return contracts.ModelTrajectorySummary{}, errors.New("invalid model trajectory summary")
	}
	return result, nil
}

func (c *Client) ReadModelTrajectory(ctx context.Context, sessionID string) (contracts.ModelTrajectory, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	response, err := c.request(ctx, http.MethodGet, "/v1/model-trajectory?"+url.Values{"sessionId": {sessionID}}.Encode(), nil)
	if err != nil {
		return contracts.ModelTrajectory{}, err
	}
	defer response.Body.Close()
	var result contracts.ModelTrajectory
	err = json.NewDecoder(io.LimitReader(response.Body, 48<<20)).Decode(&result)
	return result, err
}
