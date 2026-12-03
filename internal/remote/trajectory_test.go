package remote

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

type trajectorySummaryCore struct {
	*domainStateCore
	read func(string) (contracts.ModelTrajectory, error)
}

func (c trajectorySummaryCore) ReadModelTrajectory(_ context.Context, id string) (contracts.ModelTrajectory, error) {
	return c.read(id)
}

func TestModelTrajectorySummaryRemotePrivacyAndScope(t *testing.T) {
	const private = "private-diagnostic-fixture"
	now := time.Now()
	core := trajectorySummaryCore{domainStateCore: newDomainStateCore(), read: func(id string) (contracts.ModelTrajectory, error) {
		if id == "read-error" {
			return contracts.ModelTrajectory{}, errors.New(private)
		}
		record := contracts.ModelInvocation{SessionID: id, TurnID: private, Source: "compact", Invocation: model.Invocation{
			ID: "call", StartedAt: now, Attempt: 2, ModelID: "test-model", Provider: "Test",
			CompletedAt: &now, HTTPStatus: http.StatusTooManyRequests, Error: private, System: private,
			Messages: []model.Message{{Text: private, Reasoning: private}}, Tools: []model.Tool{{Description: private}},
			Response: &model.Result{Message: model.Message{Text: private}, Usage: model.Usage{Known: true, Output: 2}},
		}}
		if id == "other-session" {
			record.SessionID = "different-session"
		}
		return contracts.ModelTrajectory{SessionID: id, Records: []contracts.ModelInvocation{record}, Truncated: true}, nil
	}}
	devices, token := testPairedDevices(t, ScopeRead)
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	t.Cleanup(host.Close)
	client, err := NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	result, err := client.ReadModelTrajectorySummary(t.Context(), "chat")
	if err != nil || len(result.Calls) != 1 || !result.Truncated {
		t.Fatalf("summary = %+v, %v", result, err)
	}
	call := result.Calls[0]
	if call.Status != contracts.ModelCallFailed || call.DurationMS == nil || *call.DurationMS != 0 ||
		call.ModelID != "test-model" || call.Source != "compact" || call.HTTPStatus != 429 || call.Attempt != 2 ||
		call.Usage == nil || !call.Usage.Known || call.Usage.Output != 2 {
		t.Fatalf("call metadata = %+v", call)
	}
	for _, tc := range []struct {
		query string
		want  int
	}{
		{query: "?sessionId=chat", want: http.StatusOK},
		{query: "?sessionId=read-error", want: http.StatusBadRequest},
		{query: "?sessionId=other-session", want: http.StatusBadRequest},
		{query: "?sessionId=chat&sessionId=other", want: http.StatusBadRequest},
		{query: "?sessionId=", want: http.StatusBadRequest},
		{want: http.StatusBadRequest},
	} {
		response, err := client.request(t.Context(), http.MethodGet, modelTrajectorySummaryPath+tc.query, nil)
		if tc.want != http.StatusOK {
			if err == nil || !strings.Contains(err.Error(), "HTTP 400") || strings.Contains(err.Error(), private) {
				t.Fatalf("summary %q: expected a generic bad request", tc.query)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if err != nil || strings.Contains(string(body), private) || response.Header.Get("Cache-Control") != "no-store" {
			t.Fatal("summary sent private diagnostic content or allowed caching")
		}
	}
}
