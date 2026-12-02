package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestTeamModelLeadCoordinatesMemberThroughTaskAndSummary(t *testing.T) {
	var core *Engine
	var leadCalls, memberCalls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		encoded, _ := json.Marshal(body["messages"])
		w.Header().Set("Content-Type", "text/event-stream")
		state, err := core.Snapshot(r.Context())
		if err != nil {
			t.Error(err)
			return
		}
		const memberResult = "Reviewed the login tests and found two missing cases."
		if strings.Contains(string(encoded), "You are a team member") {
			if memberCalls.Add(1) == 1 && len(state.TeamRuns) == 1 && len(state.TeamRuns[0].Tasks) == 1 {
				args := fmt.Sprintf(`{"team_id":%q,"task_id":%q,"action":"complete","result":%q}`,
					state.TeamRuns[0].ID, state.TeamRuns[0].Tasks[0].ID, memberResult)
				teamFixtureCall(w, "task-complete", "TeamTask", args)
				return
			}
			subagentText(w, model.Chat, memberResult)
			return
		}
		switch leadCalls.Add(1) {
		case 1:
			teamFixtureCall(w, "team-create", "TeamCreate", `{"name":"Login review","goal":"Review the login tests"}`)
		case 2:
			if len(state.TeamRuns) != 1 {
				t.Errorf("model's authorized TeamCreate was not committed: %+v", state.TeamRuns)
				subagentText(w, model.Chat, "Team creation failed")
				return
			}
			args := fmt.Sprintf(`{"team_id":%q,"action":"add","title":"Review tests","description":"Read the login test suite"}`, state.TeamRuns[0].ID)
			teamFixtureCall(w, "task-create", "TeamTask", args)
		default:
			if len(state.TeamRuns) == 1 && state.TeamRuns[0].Status == "active" &&
				strings.Contains(string(encoded), memberResult) {
				args := fmt.Sprintf(`{"team_id":%q,"summary":"Two missing login test cases"}`, state.TeamRuns[0].ID)
				teamFixtureCall(w, "team-finish", "TeamFinish", args)
				return
			}
			subagentText(w, model.Chat, "Team review complete")
		}
	}))
	defer provider.Close()
	core = openStorageTestCore(t, t.TempDir())
	defer core.Close()
	if err := core.Execute(t.Context(), contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: model.Provider{
		ID: "team-local", Name: "Local fixture", Protocol: model.Chat, BaseURL: provider.URL,
		Models: []model.Model{{ID: "test"}},
	}}}); err != nil {
		t.Fatal(err)
	}
	if err := core.Execute(t.Context(), contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{
		Text: "Create an agent team to review the login tests.", ModelID: "team-local/test", RequestID: "team-intent",
	}}); err != nil {
		t.Fatal(err)
	}
	state := waitSubagentState(t, core, func(state contracts.Snapshot) bool {
		return len(state.TeamRuns) == 1 && state.TeamRuns[0].Status == "finished"
	})
	team := state.TeamRuns[0]
	if len(team.Members) != 1 || len(team.Tasks) != 1 || team.Tasks[0].Status != "completed" ||
		team.Tasks[0].OwnerID != team.Members[0].ID || team.Summary != "Two missing login test cases" ||
		team.MessageID == "" || memberCalls.Load() < 1 {
		t.Fatalf("team run did not finish with one member, one completed task and a lead summary: %+v", team)
	}
}

func teamFixtureCall(w http.ResponseWriter, id, name, arguments string) {
	sendSSE(w, map[string]any{"choices": []any{map[string]any{
		"delta": map[string]any{"tool_calls": []any{map[string]any{
			"index": 0, "id": id, "function": map[string]any{"name": name, "arguments": arguments},
		}}}, "finish_reason": "tool_calls",
	}}})
	fmt.Fprint(w, "data: [DONE]\n\n")
}
