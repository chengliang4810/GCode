package engine

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestTeamModelToolResultReportsDecision(t *testing.T) {
	team := contracts.TeamRun{Tasks: []contracts.TeamTask{{
		ID:            "review",
		ModelDecision: &contracts.SubagentModelDecision{RequestedModel: "fixture/deep", ActualModel: "fixture/used"},
	}}}
	result, err := teamJSONOutput(teamData(team))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Text, "fixture/used") {
		t.Fatalf("team tool sent unwanted model configuration: %s", result.Text)
	}
}

func TestTeamModelIntentRequiresClearTargetAndScopeForPersistentChange(t *testing.T) {
	core := &Engine{state: contracts.Snapshot{TeamRuns: []contracts.TeamRun{{
		ID: "review", SessionID: "lead", Status: teamStatusActive,
		Members: []contracts.TeamMember{{ID: "quick", Name: "常规评审"},
			{ID: "deep", Name: "深度评审"}},
	}}}}
	providers := []model.Provider{{ID: "fixture", Models: []model.Model{{ID: "deep"}}}}
	run := &activeRun{providers: providers}
	tool := teamModelTool{engine: core, session: contracts.Session{ID: "lead"}, run: run}
	command := teamTaskInput{TeamID: "review", Action: "set_member_model", OwnerID: "deep", Model: "fixture/deep"}
	if _, _, err := tool.teamTaskModelIntent(command); err == nil {
		t.Fatal("persistent model change without a user request was allowed")
	}
	run.modelIntents = parseSubagentModelIntents("这个团队以后让 Reviewer 用 fixture/deep 模型", providers)
	if _, _, err := tool.teamTaskModelIntent(command); err == nil {
		t.Fatal("persistent change matched an unrelated profile name")
	}
	run.modelIntents = parseSubagentModelIntents("让深度评审这次用 fixture/deep 模型", providers)
	if _, _, err := tool.teamTaskModelIntent(command); err == nil {
		t.Fatal("one-task request authorized a lasting change")
	}
	run.modelIntents = parseSubagentModelIntents("这个团队以后让深度评审用 fixture/deep 模型", providers)
	intent, owner, err := tool.teamTaskModelIntent(command)
	if err != nil || owner != "deep" || !intent.lasting {
		t.Fatalf("explicit team request was rejected: %+v owner=%q err=%v", intent, owner, err)
	}
	selection := intent.selection()
	if err := core.teamTaskCommandLocked(contracts.TeamCommand{TeamID: "review", SessionID: "lead", MemberID: owner,
		Action: "set_member_model", Task: &contracts.TeamTask{ModelOverride: &selection}}); err != nil {
		t.Fatal(err)
	}
	members := core.state.TeamRuns[0].Members
	if members[0].ModelOverride != nil || teamMemberModelSelection(members[1]).ModelID != "fixture/deep" {
		t.Fatalf("persistent choice changed the wrong members: %+v", members)
	}
}

func TestTeamModelOverrideTargetsOneMemberAndOneTask(t *testing.T) {
	var core *Engine
	var leadCalls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		messages := fmt.Sprint(body["messages"])
		state, err := core.Snapshot(r.Context())
		if err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if strings.Contains(messages, "You are a team member") {
			if !strings.Contains(messages, "Team member instructions:\nReview the tests.") {
				t.Error("member model did not receive the instructions from the team definition")
			}
			team := state.TeamRuns[0]
			for _, task := range team.Tasks {
				if task.Status != "running" {
					continue
				}
				want := "base"
				if task.Title == "First review" {
					want = "deep"
				}
				if body["model"] != want {
					t.Errorf("task %s called model %v, want %s", task.Title, body["model"], want)
				}
				args := fmt.Sprintf(`{"team_id":%q,"task_id":%q,"action":"complete","result":%q}`,
					team.ID, task.ID, task.Title+" passed")
				teamFixtureCall(w, "complete-"+task.ID, "TeamTask", args)
				return
			}
			subagentText(w, model.Chat, "Member done.")
			return
		}
		switch leadCalls.Add(1) {
		case 1:
			teamFixtureCall(w, "create-model-team", "TeamCreate", `{"name":"Review","goal":"Review tests","members":[{"name":"常规评审","role":"review","prompt":"Review the tests."},{"name":"深度评审","role":"review","prompt":"Review the tests."}]}`)
		case 2:
			team := state.TeamRuns[0]
			args := fmt.Sprintf(`{"team_id":%q,"action":"add","title":"Wrong review","owner_id":%q,"model":"fixture/deep","effort":"high"}`,
				team.ID, team.Members[0].ID)
			teamFixtureCall(w, "wrong-member-model", "TeamTask", args)
		case 3:
			team := state.TeamRuns[0]
			if !strings.Contains(messages, "was not explicitly requested") || len(team.Tasks) != 0 {
				t.Errorf("wrong actor model change was not rejected: %+v", team.Tasks)
			}
			args := fmt.Sprintf(`{"team_id":%q,"action":"add","title":"First review","owner_id":%q,"model":"fixture/deep","effort":"high"}`,
				team.ID, team.Members[1].ID)
			teamFixtureCall(w, "correct-member-model", "TeamTask", args)
		case 4:
			team := state.TeamRuns[0]
			// Queue a second task for the same member. Depend on the first so
			// the fixture can distinguish the requests without timing guesses.
			args := fmt.Sprintf(`{"team_id":%q,"action":"add","title":"Second review","owner_id":%q,"depends_on":[%q]}`,
				team.ID, team.Members[1].ID, team.Tasks[0].ID)
			teamFixtureCall(w, "second-default-model", "TeamTask", args)
		default:
			subagentText(w, model.Chat, "Review tasks scheduled.")
		}
	}))
	defer provider.Close()
	core = openStorageTestCore(t, t.TempDir())
	defer core.Close()
	execute := func(command contracts.Command) {
		t.Helper()
		if err := core.Execute(t.Context(), command); err != nil {
			t.Fatal(err)
		}
	}
	execute(contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: model.Provider{
		ID: "fixture", Name: "Fixture", Protocol: model.Chat, BaseURL: provider.URL,
		Models: []model.Model{{ID: "base"}, {ID: "deep", ReasoningLevels: []string{"high"}}},
	}}})
	execute(contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{
		ModelID: "fixture/base", Text: "Create an agent team to review tests.\n让深度评审用 `fixture/deep` 模型，high 档。",
	}})
	state := waitSubagentState(t, core, func(state contracts.Snapshot) bool {
		return len(state.TeamRuns) == 1 && len(state.TeamRuns[0].Tasks) == 2 &&
			state.TeamRuns[0].Tasks[1].Status == "completed" && runsFinished(state)
	})
	team := state.TeamRuns[0]
	if team.Tasks[0].ModelDecision == nil || team.Tasks[0].ModelDecision.ActualModel != "fixture/deep" ||
		team.Tasks[1].ModelDecision == nil || team.Tasks[1].ModelDecision.ActualModel != "fixture/base" ||
		team.Members[1].ModelOverride != nil {
		t.Fatalf("one-task model override was not isolated: %+v", team)
	}
}
