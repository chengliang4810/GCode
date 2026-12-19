package remote

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"

	"gcode/internal/session/tree"
)

var _ tree.Service = (*Client)(nil)

type sessionNodeSelection struct {
	SessionID string `json:"sessionId"`
	NodeID    string `json:"nodeId"`
}

func (s Server) sessionTreeHandlers(mux *http.ServeMux) {
	service, _ := s.Core.(tree.Service)
	mux.HandleFunc("GET /v1/sessions/tree", func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
			http.Error(w, "conversation tree unavailable", http.StatusNotImplemented)
			return
		}
		values := r.URL.Query()["sessionId"]
		if len(values) != 1 || values[0] == "" {
			http.Error(w, "one session ID is required", http.StatusBadRequest)
			return
		}
		view, err := service.SessionTree(r.Context(), values[0])
		writeTreeResult(w, view, err)
	})
	mux.HandleFunc("PUT /v1/sessions/tree", treeMutation(service, func(s tree.Service, ctx context.Context, input sessionNodeSelection) (struct{}, error) {
		return struct{}{}, s.SwitchSessionNode(ctx, input.SessionID, input.NodeID)
	}))
	mux.HandleFunc("POST /v1/sessions/tree/fork", treeMutation(service, tree.Service.ForkSessionNode))
}

func treeMutation[Input, Result any](service tree.Service, apply func(tree.Service, context.Context, Input) (Result, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
			http.Error(w, "conversation tree unavailable", http.StatusNotImplemented)
			return
		}
		var input *Input
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || input == nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "invalid conversation tree request", http.StatusBadRequest)
			return
		}
		result, err := apply(service, r.Context(), *input)
		writeTreeResult(w, result, err)
	}
}

func writeTreeResult(w http.ResponseWriter, value any, err error) {
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case errors.Is(err, tree.ErrBusy):
		writeProtocolError(w, http.StatusConflict, ProtocolError{Error: "session-busy", Message: tree.ErrBusy.Error()})
	case err != nil:
		http.Error(w, err.Error(), http.StatusBadRequest)
	default:
		writeJSON(w, value)
	}
}

func (c *Client) SessionTree(ctx context.Context, sessionID string) (tree.View, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return requestJSON[tree.View](ctx, c, http.MethodGet, "/v1/sessions/tree?sessionId="+url.QueryEscape(sessionID), nil, 0)
}

func (c *Client) SwitchSessionNode(ctx context.Context, sessionID, nodeID string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	request, err := c.newRequest(ctx, http.MethodPut, "/v1/sessions/tree", sessionNodeSelection{sessionID, nodeID})
	if err != nil {
		return err
	}
	response, err := c.sendAcceptingStatus(request, http.StatusConflict)
	if err != nil {
		return err
	}
	if response.StatusCode == http.StatusConflict {
		_ = response.Body.Close()
		return tree.ErrBusy
	}
	_, err = decodeResponse[struct{}](response, 1024)
	return err
}

func (c *Client) ForkSessionNode(ctx context.Context, request tree.Fork) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return requestJSON[string](ctx, c, http.MethodPost, "/v1/sessions/tree/fork", request, 1024)
}
