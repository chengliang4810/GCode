package host

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/accounting"
	"gcode/internal/appusage"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestModelRequestsAccountRetriesToolsModelsAndRestart(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		switch calls.Add(1) {
		case 1:
			// Reported usage remains billable when this attempt is interrupted.
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"discarded attempt\"}}],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":2}}\n\n")
		case 2:
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"read\",\"function\":{\"name\":\"read\",\"arguments\":\"{\\\"path\\\":\\\"missing.txt\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":3}}\n\ndata: [DONE]\n\n")
		default:
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"finished\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":20,\"completion_tokens\":5,\"prompt_tokens_details\":{\"cached_tokens\":8}}}\n\ndata: [DONE]\n\n")
		}
	}))
	defer server.Close()
	directory := t.TempDir()
	open := func() *Host {
		store, err := storage.Open(storage.Options{Directory: directory})
		if err != nil {
			t.Fatal(err)
		}
		core, err := openTestHost(t, Options{Storage: store})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = core.Close() })
		return core
	}
	core := open()
	ctx := t.Context()
	for i, provider := range []string{"A", "B"} {
		if err := core.SaveProvider(ctx, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: model.Provider{
			ID: provider, Name: "Frozen " + provider, Protocol: model.Chat, BaseURL: server.URL, Models: []model.Model{{ID: "family/model", InputPrice: .5 + float64(i), OutputPrice: 1 + float64(i)}},
		}}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir(), Name: "Metering"}}); err != nil {
		t.Fatal(err)
	}
	state, _ := core.Snapshot(ctx)
	var sessionID string
	for _, provider := range []string{"A", "B"} {
		if err := core.SendMessage(ctx, contracts.SendMessage{
			ProjectID: state.Projects[0].ID, SessionID: sessionID, ModelID: provider + "/family/model", Text: "meter this turn",
		}); err != nil {
			t.Fatal(err)
		}
		if sessionID == "" {
			summary, err := core.Snapshot(ctx)
			if err != nil || len(summary.Sessions) != 1 {
				t.Fatalf("conversation was not created: %+v, %v", summary.Sessions, err)
			}
			sessionID = summary.Sessions[0].ID
		}
		state = waitIdle(t, core, sessionID)
		if state.Runs[len(state.Runs)-1].Status != "completed" {
			t.Fatalf("actual request failed: %+v", state.Runs)
		}
		sessionID = state.Sessions[0].ID
	}
	state, err := core.Snapshot(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	attempts := committedAttempts(t, core, sessionID)
	if len(state.Metrics[sessionID].Turns) != 2 || state.Metrics[sessionID].Summary.Totals.Requests != 4 {
		t.Fatal("snapshot missing request summaries")
	}
	if len(attempts) != 4 {
		t.Fatalf("lost retry or tool round: %+v", attempts)
	}
	var total contracts.ModelRequestTotals
	for i, request := range attempts {
		request.AddTo(&total)
		want := "A"
		if i == 3 {
			want = "B"
		}
		if request.TurnID == "" || request.ProviderID != want || request.ProviderName != "Frozen "+want ||
			request.ModelID != "family/model" || !request.Usage.Known {
			t.Fatalf("wrong request ownership or identity: %+v", request)
		}

	}
	if total.Input+total.Output != 66 || !total.CacheKnown || total.Cached != 16 || total.UnknownUsage != 0 {
		t.Fatalf("actual attempts total=%+v", total)
	}
	firstTurn := attempts[0].TurnID
	if attempts[1].TurnID != firstTurn || attempts[2].TurnID != firstTurn || attempts[3].TurnID == firstTurn {
		t.Fatal("tool steps/retries were not attached to the correct reply")
	}
	saveModelCheckConfig(t, core, model.Provider{
		ID: "A", Name: "Renamed later", Protocol: model.Chat, BaseURL: server.URL, Models: []model.Model{{ID: "family/model"}},
	})
	// A fork inherits text, never the original conversation's billable requests.
	if err := core.ForkSession(ctx, contracts.ForkSession{Action: contracts.ForkBranch, SessionID: sessionID}); err != nil {
		t.Fatal(err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	restored := open()
	reloaded, err := restored.Snapshot(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	detail := reloaded.Metrics[sessionID]
	if len(detail.Requests) != 4 || !detail.Requests[0].Failed || detail.Requests[1].Failed || detail.Requests[1].Tool != "read" || detail.Requests[1].HTTPStatus != 200 || detail.Requests[3].Totals.Cached != 8 || !detail.Summary.Totals.CacheIncomplete || len(detail.Sources) == 0 {
		t.Fatalf("request details not restored: %+v, sources=%d", detail.Requests, len(detail.Sources))
	}
	for i, request := range detail.Requests {
		if request.Duration != attempts[i].Duration || request.Duration < 0 {
			t.Fatalf("request %d duration after restart = %v, recorded %v", i, request.Duration, attempts[i].Duration)
		}
	}
	saved := committedAttempts(t, restored, sessionID)
	if !reflect.DeepEqual(saved, attempts) {
		t.Fatalf("accounting changed on fork or restart: %+v", saved)
	}
	report, err := restored.ReadApplicationUsage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sum := report.Summary
	if sum.Total != 66 || sum.Cost.Incomplete || math.Abs(sum.Cost.Amount-.0000655) > 1e-12 || sum.Cost != total.Cost || reloaded.Metrics[sessionID].Summary.Totals.Cost != total.Cost {
		t.Fatalf("application and conversation differ after price change, fork or restart: %+v %+v", sum, total)
	}
	rows := appusage.Providers(appusage.Window(report, report.GeneratedAt, 2))
	if len(rows) != 2 || rows[0].ID != "A" || rows[1].ID != "B" || rows[0].Tokens != 41 || rows[1].Tokens != 25 || math.Abs(rows[0].Cost.Amount-.0000255) > 1e-12 || math.Abs(rows[1].Cost.Amount-.00004) > 1e-12 {
		t.Fatalf("provider totals = %+v", rows)
	}
	delete(reloaded.Metrics[sessionID].Turns, firstTurn)
	fresh, err := restored.Snapshot(ctx, sessionID)
	if err != nil || fresh.Metrics[sessionID].Turns[firstTurn].Totals.Requests != 3 {
		t.Fatalf("snapshot shares mutable turn summaries: %v", err)
	}
	for _, session := range fresh.Sessions {
		if session.ID != sessionID && len(committedAttempts(t, restored, session.ID)) != 0 {
			t.Fatal("inherited messages copied charges into the branch")
		}
	}
}

func TestModelRequestsRetainPartialUsageOnCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"partial"}}],"usage":{"completion_tokens":7}}`+"\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-ctx.Done():
		case <-r.Context().Done():
		}
	}))
	defer server.Close()
	store, err := storage.Open(storage.Options{Directory: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openTestHost(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	saveModelCheckConfig(t, core, model.Provider{ID: "P", Name: "Original", Protocol: model.Chat, BaseURL: server.URL, Models: []model.Model{{ID: "M"}}})
	if err = core.CreateSession(ctx, contracts.CreateSession{Name: "Partial"}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id := state.Sessions[0].ID
	events, err := core.Subscribe(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err = core.SendMessage(ctx, contracts.SendMessage{SessionID: id, ModelID: "P/M", Text: "partial usage"}); err != nil {
		t.Fatal(err)
	}
	var runID string
	for event := range events {
		if event.SessionID == id && event.Kind == contracts.EventMessageDelta && event.Text == "partial" {
			runID = event.RunID
			break
		}
	}
	if runID == "" {
		t.Fatalf("missing run ID for partial text: %v", ctx.Err())
	}
	if err = core.StopMessage(ctx, contracts.StopMessage{SessionID: id, RunID: runID}); err != nil {
		t.Fatal(err)
	}
	state = waitIdle(t, core, id)
	total := state.Metrics[id].Summary.Totals
	if len(state.Runs) != 1 || state.Runs[0].ID != runID || state.Runs[0].Status != "interrupted" || total.Requests != 1 || total.UnknownUsage != 1 || total.Output != 7 {
		t.Fatalf("cancellation lost partial usage: runs=%+v totals=%+v", state.Runs, total)
	}
	attempts := committedAttempts(t, core, id)
	if len(attempts) != 1 || attempts[0].Usage.Known || attempts[0].Usage.Output != 7 || attempts[0].ProviderName != "Original" || !attempts[0].Usage.OutputKnown || attempts[0].TurnID != state.Runs[0].ID {
		t.Fatalf("cancellation lost partial request accounting: %+v", attempts)
	}
}

func committedAttempts(t *testing.T, core *Host, id string) []accounting.Attempt {
	t.Helper()
	core.mu.Lock()
	defer core.mu.Unlock()
	i := core.state.SessionIndex(id)
	if i < 0 {
		t.Fatalf("missing session %q", id)
	}
	disk, err := core.journal.Read(core.state.Sessions[i], core.journal.Records[id])
	if err != nil {
		t.Fatal(err)
	}
	return disk.Attempts
}
