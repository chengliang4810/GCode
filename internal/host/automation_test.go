package host

import (
	"net/http"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func saveReview(t *testing.T, core *Host, once bool) contracts.Automation {
	t.Helper()
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	job := contracts.Automation{Name: "Review", Prompt: "Review changes", ProjectID: state.Projects[0].ID, Cron: "0 9 29 2 *", Enabled: true, Timezone: "Asia/Shanghai", Once: once}
	job.ID = contracts.NewID("automation")
	if err := core.EditAutomation(t.Context(), contracts.EditAutomation{Action: contracts.SaveAutomation, Create: true, Automation: &job}); err != nil {
		t.Fatal(err)
	}
	state, err = core.Snapshot(t.Context())
	if err != nil || len(state.Automations) != 1 {
		t.Fatalf("save: %v %+v", err, state.Automations)
	}
	return state.Automations[0]
}

func TestAutomationSingleDeliveryAndIndependentConversations(t *testing.T) {
	core, cwd := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = subagentRequest(t, r)
		goalResponse(w, model.Chat, "Done", nil, true)
	}))
	job := saveReview(t, core, false)
	var previous string
	for range 2 {
		if err := core.fireAutomation(t.Context(), job, job.NextAt); err != nil {
			t.Fatal(err)
		}
		if err := core.fireAutomation(t.Context(), job, job.NextAt); err != nil {
			t.Fatal(err)
		}
		state, _ := core.Snapshot(t.Context())
		next := state.Automations[0]
		if next.LastSessionID == "" || next.LastSessionID == previous || !next.NextAt.After(job.NextAt) {
			t.Fatalf("next: %+v", next)
		}
		state = waitIdle(t, core, next.LastSessionID)
		s := state.Sessions[state.SessionIndex(next.LastSessionID)]
		if s.CWD != cwd || s.ModelID != "goal/model" || lastReplyText(state.Messages[s.ID]) != "Done" {
			t.Fatalf("session: %+v body: %+v", s, state.Messages[s.ID])
		}
		previous = next.LastSessionID
		job = next
	}
	if err := core.EditAutomation(t.Context(), contracts.EditAutomation{Action: contracts.DeleteAutomation, ID: job.ID}); err != nil {
		t.Fatal(err)
	}
	state, _ := core.Snapshot(t.Context())
	if len(state.Automations) != 0 || len(state.Sessions) != 2 {
		t.Fatalf("delete: %d jobs %d sessions", len(state.Automations), len(state.Sessions))
	}
}

func TestAutomationOnceReportsUnavailableDirectoryAndKeepsNoEmptySession(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.NotFoundHandler())
	job := saveReview(t, core, true)
	if err := core.DeleteProject(t.Context(), contracts.DeleteProject{ID: job.ProjectID}); err != nil {
		t.Fatal(err)
	}
	if err := core.fireAutomation(t.Context(), job, job.NextAt); err != nil {
		t.Fatal(err)
	}
	state, _ := core.Snapshot(t.Context())
	got := state.Automations[0]
	if got.Error == "" || got.Enabled || !got.NextAt.IsZero() || len(state.Sessions) > 0 {
		t.Fatalf("failure: %+v sessions=%d", got, len(state.Sessions))
	}
}

func TestAutomationPauseStopsAcceptedExecutionAndInvalidatesTimer(t *testing.T) {
	started := make(chan struct{})
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = subagentRequest(t, r)
		close(started)
		<-r.Context().Done()
	}))
	job := saveReview(t, core, false)
	if err := core.fireAutomation(t.Context(), job, job.NextAt); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("execution did not start")
	}
	if next := core.nextAutomation(); next.ID != "" {
		t.Fatalf("overlapping job: %+v", next)
	}
	if err := core.EditAutomation(t.Context(), contracts.EditAutomation{Action: contracts.ToggleAutomation, ID: job.ID, Enabled: false}); err != nil {
		t.Fatal(err)
	}
	if err := core.fireAutomation(t.Context(), job, job.NextAt); err != nil {
		t.Fatal(err)
	}
	state := waitIdle(t, core)
	if len(state.Sessions) != 1 || state.Automations[0].Enabled || state.Sessions[0].LastOutcome != contracts.RunStatusInterrupted {
		t.Fatalf("status: %+v sessions: %+v", state.Automations, state.Sessions)
	}
}

func TestAutomationForgetsDeletedConversation(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = subagentRequest(t, r)
		goalResponse(w, model.Chat, "Done", nil, true)
	}))
	job := saveReview(t, core, false)
	if err := core.fireAutomation(t.Context(), job, job.NextAt); err != nil {
		t.Fatal(err)
	}
	state, _ := core.Snapshot(t.Context())
	id := state.Automations[0].LastSessionID
	waitIdle(t, core, id)
	if err := core.DeleteSession(t.Context(), contracts.DeleteSession{ID: id}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(t.Context())
	if err != nil || len(state.Sessions) != 0 || len(state.Automations) != 1 || state.Automations[0].LastSessionID != "" || !state.Automations[0].Enabled {
		t.Fatalf("delete generated conversation: %v %+v", err, state.Automations)
	}
}
