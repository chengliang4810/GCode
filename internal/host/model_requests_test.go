package host

import (
	"context"
	"errors"
	"fmt"
	"gcode/internal/appusage"
	sessions "gcode/internal/session"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestModelRequestsAccountRetriesToolsModelsAndRestart(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The assertions below require a measurable physical attempt even on
		// hosts where an immediate loopback response fits in one clock tick.
		time.Sleep(20 * time.Millisecond)
		w.Header().Set("Content-Type", "text/event-stream")
		// Keep each response measurable even on hosts with a coarse clock.
		time.Sleep(20 * time.Millisecond)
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
	if len(state.ModelRequests) != 4 {
		t.Fatalf("lost retry or tool round: %+v", state.ModelRequests)
	}
	var total contracts.ModelRequestTotals
	for i, request := range state.ModelRequests {
		total.Add(request)
		want := "A"
		if i == 3 {
			want = "B"
		}
		if request.SessionID != sessionID || request.TurnID == "" || request.ProviderID != want || request.ProviderName != "Frozen "+want ||
			request.ModelID != "family/model" || !request.Usage.Known || request.DecodeDuration < 0 {
			t.Fatalf("wrong request ownership or identity: %+v", request)
		}
		if request.RequestDuration <= 0 || !request.FirstTokenObserved || request.FirstTokenLatency < 0 {
			t.Fatalf("actual model timing was not recorded: %+v", request)
		}
	}
	if total.Input+total.Output != 66 || total.Cached != 16 || total.UnknownUsage != 0 {
		t.Fatalf("actual attempts total=%+v", total)
	}
	if fraction, known := total.CacheHitFraction(); !known || fraction != .4 || total.CacheRequests != 2 {
		t.Fatalf("requests without cache fields diluted the persisted cache hit rate: %+v", total)
	}
	firstTurn := state.ModelRequests[0].TurnID
	if state.ModelRequests[1].TurnID != firstTurn || state.ModelRequests[2].TurnID != firstTurn || state.ModelRequests[3].TurnID == firstTurn {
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
	if err != nil || !reflect.DeepEqual(reloaded.ModelRequests, state.ModelRequests) {
		t.Fatalf("accounting changed on fork or restart: %v %+v", err, reloaded.ModelRequests)
	}
	report, err := restored.ReadApplicationUsage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sum := report.Report.Summary
	if sum.Total != 66 || sum.Cost.Incomplete || math.Abs(sum.Cost.Amount-.0000655) > 1e-12 || sum.Cost != total.Cost || reloaded.Metrics[sessionID].Total.Totals.Cost != total.Cost {
		t.Fatalf("application and conversation differ after price change, fork or restart: %+v %+v", sum, total)
	}
	rows := appusage.Providers(appusage.Window(report.Report, report.GeneratedAt, 2))
	if len(rows) != 2 || rows[0].ID != "A" || rows[1].ID != "B" || rows[0].Tokens != 41 || rows[1].Tokens != 25 || math.Abs(rows[0].Cost.Amount-.0000255) > 1e-12 || math.Abs(rows[1].Cost.Amount-.00004) > 1e-12 {
		t.Fatalf("provider totals = %+v", rows)
	}
	reloaded.ModelRequests[0].Usage.Input = 99999
	fresh, _ := restored.Snapshot(ctx, sessionID)
	if fresh.ModelRequests[0].Usage.Input != 1 {
		t.Fatal("consumer mutated host accounting")
	}
}

func TestModelRequestsRetainPartialUsageOnCancellation(t *testing.T) {
	store, err := storage.Open(storage.Options{Directory: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openTestHost(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	if err := core.CreateSession(t.Context(), contracts.CreateSession{Name: "Partial"}); err != nil {
		t.Fatal(err)
	}
	state, _ := core.Snapshot(t.Context())
	sessionID := state.Sessions[0].ID
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}],\"usage\":{\"completion_tokens\":7}}\n\n")
	}))
	defer server.Close()
	configured := model.Model{ID: "M"}
	provider := model.Provider{ID: "P", Name: "Original", Protocol: model.Chat, BaseURL: server.URL, Models: []model.Model{configured}}
	meter := sessionModel{
		core: core, sessionID: sessionID, run: &sessions.Execution{ID: "cancelled"},
		target: modelTarget{provider: provider, model: configured},
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result, err := meter.Stream(ctx, model.Request{History: []model.Message{{Role: "user", Text: "partial usage"}}}, func(delta model.Delta) error {
		if delta.Text == "partial" {
			cancel()
		}
		return ctx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("request not cancelled: %v", err)
	}
	state, _ = core.Snapshot(t.Context(), sessionID)
	if len(state.ModelRequests) != 1 || state.ModelRequests[0].Usage.Known || state.ModelRequests[0].Usage.Output != 7 ||
		state.ModelRequests[0].ProviderName != "Original" || !state.ModelRequests[0].FirstTokenObserved || state.ModelRequests[0].DecodeDuration != result.DecodeDuration || !state.ModelRequests[0].Usage.OutputKnown {
		t.Fatalf("cancellation lost partial request accounting: %+v", state.ModelRequests)
	}
}
