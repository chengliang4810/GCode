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

var _ contracts.PlanService = (*Client)(nil)

const planRequestLimit = 6*contracts.MaxPlanBytes + 65536

type planModeRequest struct {
	SessionID string `json:"sessionId"`
	Enabled   *bool  `json:"enabled"`
}

type planConfirmation struct {
	SessionID string `json:"sessionId"`
	PlanID    string `json:"planId"`
}

func (s Server) planModeHandlers(mux *http.ServeMux) {
	service, _ := s.Core.(contracts.PlanService)
	mux.HandleFunc("GET /v1/plan", func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
			http.Error(w, "plans unavailable", http.StatusNotImplemented)
			return
		}
		doc, err := service.ReadPlan(r.Context(), r.URL.Query().Get("sessionId"))
		writePlanReply(w, doc, err)
	})
	mux.HandleFunc("PUT /v1/plan", planMutation(service, contracts.PlanService.SavePlan))
	mux.HandleFunc("POST /v1/plan/export", planMutation(service, contracts.PlanService.ExportPlan))
	mux.HandleFunc("PUT /v1/plan-mode", planMutation(service, func(p contracts.PlanService, ctx context.Context, mode planModeRequest) (struct{}, error) {
		if mode.Enabled == nil {
			return struct{}{}, errors.New("missing enabled value")
		}
		return struct{}{}, p.SetPlanMode(ctx, mode.SessionID, *mode.Enabled)
	}))
	mux.HandleFunc("POST /v1/plan/confirm", planMutation(service, func(p contracts.PlanService, ctx context.Context, confirm planConfirmation) (struct{}, error) {
		return struct{}{}, p.ConfirmPlan(ctx, confirm.SessionID, confirm.PlanID)
	}))
}

func planMutation[Request, Response any](service contracts.PlanService, run func(contracts.PlanService, context.Context, Request) (Response, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
			http.Error(w, "plans unavailable", http.StatusNotImplemented)
			return
		}
		var input *Request
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, planRequestLimit))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&input) != nil || input == nil || decoder.Decode(new(any)) != io.EOF {
			http.Error(w, "invalid plan request", http.StatusBadRequest)
			return
		}
		reply, err := run(service, r.Context(), *input)
		writePlanReply(w, reply, err)
	}
}

func writePlanReply(w http.ResponseWriter, reply any, err error) {
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case errors.Is(err, contracts.ErrPlanChanged):
		writeProtocolError(w, http.StatusConflict, ProtocolError{Error: "plan-changed", Message: contracts.ErrPlanChanged.Error()})
	case err != nil:
		http.Error(w, err.Error(), http.StatusBadRequest)
	default:
		writeJSON(w, reply)
	}
}

func planRequest[T any](ctx context.Context, c *Client, method, path string, body any) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var empty T
	request, err := c.newRequest(ctx, method, path, body)
	if err != nil {
		return empty, err
	}
	response, err := c.sendAcceptingStatus(request, http.StatusConflict)
	if err != nil {
		return empty, err
	}
	if response.StatusCode == http.StatusConflict {
		_ = response.Body.Close()
		return empty, contracts.ErrPlanChanged
	}
	return decodeResponse[T](response, planRequestLimit)
}

func (c *Client) SetPlanMode(ctx context.Context, sessionID string, enabled bool) error {
	_, err := planRequest[struct{}](ctx, c, http.MethodPut, "/v1/plan-mode", planModeRequest{SessionID: sessionID, Enabled: &enabled})
	return err
}

func (c *Client) ReadPlan(ctx context.Context, sessionID string) (contracts.PlanDocument, error) {
	return planRequest[contracts.PlanDocument](ctx, c, http.MethodGet, "/v1/plan?sessionId="+url.QueryEscape(sessionID), nil)
}

func (c *Client) SavePlan(ctx context.Context, edit contracts.PlanEdit) (contracts.PlanDocument, error) {
	return planRequest[contracts.PlanDocument](ctx, c, http.MethodPut, "/v1/plan", edit)
}

func (c *Client) ExportPlan(ctx context.Context, export contracts.PlanExport) (string, error) {
	return planRequest[string](ctx, c, http.MethodPost, "/v1/plan/export", export)
}

func (c *Client) ConfirmPlan(ctx context.Context, sessionID, planID string) error {
	_, err := planRequest[struct{}](ctx, c, http.MethodPost, "/v1/plan/confirm", planConfirmation{SessionID: sessionID, PlanID: planID})
	return err
}
