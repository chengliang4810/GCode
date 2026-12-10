package remote

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"gcode/internal/contracts"
)

const assistancePath = "/v1/prompt-assistance"

type assistanceFrame struct {
	Delta  string                            `json:"delta,omitempty"`
	Reset  bool                              `json:"reset,omitempty"`
	Result *contracts.PromptAssistanceResult `json:"result,omitempty"`
	Error  string                            `json:"error,omitempty"`
}

func (s Server) promptAssistance(w http.ResponseWriter, r *http.Request) {
	service, ok := s.Core.(contracts.PromptAssistanceService)
	if !ok {
		http.Error(w, "prompt assistance unavailable", http.StatusNotImplemented)
		return
	}
	var in contracts.PromptAssistanceRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&in) != nil || decoder.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid assistance request", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	var progress func(string) error
	if r.URL.Query().Get("stream") == "1" {
		previous := ""
		progress = func(text string) error {
			delta, ok := strings.CutPrefix(text, previous)
			if err := enc.Encode(assistanceFrame{Delta: delta, Reset: !ok}); err != nil {
				return err
			}
			previous = text
			return http.NewResponseController(w).Flush()
		}
	}
	result, err := service.AssistPrompt(r.Context(), in, progress)
	if err != nil {
		_ = enc.Encode(assistanceFrame{Error: err.Error()})
		return
	}
	_ = enc.Encode(assistanceFrame{Result: &result})
}

func (c *Client) AssistPrompt(ctx context.Context, in contracts.PromptAssistanceRequest, onText func(string) error) (contracts.PromptAssistanceResult, error) {
	var empty contracts.PromptAssistanceResult
	path := assistancePath
	if onText != nil {
		path += "?stream=1"
	}
	resp, err := c.request(ctx, http.MethodPost, path, in)
	if err != nil {
		return empty, err
	}
	defer resp.Body.Close()
	dec := json.NewDecoder(io.LimitReader(resp.Body, 16<<20))
	var visible strings.Builder
	for {
		var frame assistanceFrame
		if err := dec.Decode(&frame); err != nil {
			return empty, err
		}
		if frame.Error != "" {
			return empty, errors.New(frame.Error)
		}
		if frame.Result != nil {
			return *frame.Result, nil
		}
		if onText != nil {
			if frame.Reset {
				visible.Reset()
			}
			visible.WriteString(frame.Delta)
			if err := onText(visible.String()); err != nil {
				return empty, err
			}
		}
	}
}
