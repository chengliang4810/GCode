package host

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func waitProjectWork(t *testing.T, core *Host, ready func(contracts.Snapshot) bool) contracts.Snapshot {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		s, err := core.Snapshot(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if ready(s) {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("work did not settle, boards=%+v legion=%+v runs=%+v", s.Boards, s.Legion.Operations, s.Runs)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestBoardIndependentSessionsAwaitAcceptance(t *testing.T) {
	var active atomic.Int32
	release := make(chan struct{})
	finish := sync.OnceFunc(func() { close(release) })
	defer finish()
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		request := fmt.Sprint(body["messages"])
		var title string
		for _, candidate := range []string{"North-card", "South-card", "East-card"} {
			if strings.Contains(request, candidate) {
				if title != "" {
					t.Error("different card prompts leaked across conversations")
				}
				title = candidate
			}
		}
		if title == "" || strings.Contains(request, "Related memories") {
			t.Error("incorrect card prompt")
		}
		active.Add(1)
		defer active.Add(-1)
		select {
		case <-release:
			subagentText(w, model.Chat, "checked "+title)
		case <-r.Context().Done():
		}
	}))
	state, _ := core.Snapshot(t.Context())
	b := contracts.Board{ProjectID: state.Projects[0].ID, Name: "Independent checks", Parallel: 2}
	edit := func(cmd contracts.EditBoard) {
		t.Helper()
		if err := core.EditBoard(t.Context(), cmd); err != nil {
			t.Fatal(err)
		}
	}
	edit(contracts.EditBoard{Action: contracts.SaveBoard, Board: &b})
	state, _ = core.Snapshot(t.Context())
	b = state.Boards[0]
	for _, title := range []string{"North-card", "South-card", "East-card"} {
		edit(contracts.EditBoard{Action: contracts.SaveBoardCard, BoardID: b.ID, Card: &contracts.BoardCard{Title: title}})
	}
	state, _ = core.Snapshot(t.Context())
	if len(state.Sessions) != 0 {
		t.Fatal("a manually managed board ran a card before it was started")
	}
	b.AutoRun = true
	edit(contracts.EditBoard{Action: contracts.SaveBoard, Board: &b})
	state = waitProjectWork(t, core, func(s contracts.Snapshot) bool { return active.Load() == 2 && len(s.Sessions) == 2 })
	if len(state.Boards[0].Cards) != 3 || state.Boards[0].Cards[0].Column != contracts.BoardTodo {
		t.Fatal("auto-run did not keep the third card waiting")
	}
	finish()
	state = waitProjectWork(t, core, func(s contracts.Snapshot) bool {
		return len(s.Sessions) == 3 && !slices.ContainsFunc(s.Boards[0].Cards, func(c contracts.BoardCard) bool { return c.Column != contracts.BoardReview })
	})
	seen := map[string]bool{}
	for _, card := range state.Boards[0].Cards {
		if seen[card.SessionID] || card.SessionID == "" || card.Result != "checked "+card.Title || card.Error != "" {
			t.Fatalf("incorrect completion %+v", card)
		}
		seen[card.SessionID] = true
	}
	card := state.Boards[0].Cards[0]
	edit(contracts.EditBoard{Action: contracts.AcceptBoardCard, BoardID: b.ID, CardID: card.ID})
	state, _ = core.Snapshot(t.Context())
	if state.Boards[0].Cards[2].ID != card.ID || state.Boards[0].Cards[2].Column != contracts.BoardDone {
		t.Fatal("accepting a card did not complete it")
	}
	edit(contracts.EditBoard{Action: contracts.RejectBoardCard, BoardID: b.ID, CardID: state.Boards[0].Cards[0].ID, Feedback: "Check tests"})
	state = waitProjectWork(t, core, func(s contracts.Snapshot) bool { return len(s.Runs) == 4 && runsFinished(s) })
	if len(state.Sessions) != 4 {
		t.Fatalf("rework did not create an isolated session")
	}
}

func TestBoardAssignmentsUseEffectiveAgentAndModel(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		text := fmt.Sprint(body["messages"])
		tools := make(map[string]bool)
		for _, raw := range body["tools"].([]any) {
			tools[raw.(map[string]any)["function"].(map[string]any)["name"].(string)] = true
		}
		if tools["subagent"] || tools["send_message"] {
			t.Error("independent task offered nested delegation")
		}
		switch {
		case strings.Contains(text, "Audit-card"):
			if tools["write"] || tools["edit"] || body["model"] != "audit" {
				t.Errorf("inherited read-only agent: model=%v tools=%v", body["model"], tools)
			}
		case strings.Contains(text, "Build-card"):
			if !tools["write"] || !tools["edit"] || body["model"] != "model" {
				t.Errorf("card override: model=%v tools=%v", body["model"], tools)
			}
		default:
			t.Errorf("unexpected task: %.100s", text)
		}
		subagentText(w, model.Chat, "reported")
	}))
	s, _ := core.Snapshot(t.Context())
	provider := s.CustomProviders[0].Provider
	provider.Models = append(provider.Models, model.Model{ID: "audit"})
	saveModelCheckConfig(t, core, provider)
	s, _ = core.Snapshot(t.Context())
	settings := s.Settings
	for i := range settings.Subagents {
		if settings.Subagents[i].ID == "Explore" {
			settings.Subagents[i].Model = &contracts.ModelSelection{ModelID: "goal/audit"}
			settings.Subagents[i].ModelSet = true
		}
	}
	if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	if err := core.EditBoard(t.Context(), contracts.EditBoard{Action: contracts.SaveBoard, Board: &contracts.Board{
		Name: "Release", ProjectID: s.Projects[0].ID, Agent: "Explore", AutoRun: true, Parallel: 2,
	}}); err != nil {
		t.Fatal(err)
	}
	s, _ = core.Snapshot(t.Context())
	for _, card := range []contracts.BoardCard{{Title: "Audit-card"}, {Title: "Build-card", Agent: "general-purpose", ModelID: "goal/model"}} {
		if err := core.EditBoard(t.Context(), contracts.EditBoard{Action: contracts.SaveBoardCard, BoardID: s.Boards[0].ID, Card: &card}); err != nil {
			t.Fatal(err)
		}
	}
	state := waitProjectWork(t, core, func(s contracts.Snapshot) bool {
		return len(s.Runs) == 2 && runsFinished(s) && !slices.ContainsFunc(s.Boards[0].Cards, func(c contracts.BoardCard) bool { return c.Column != contracts.BoardReview })
	})
	for _, card := range state.Boards[0].Cards {
		want := map[string]string{"Audit-card": "Explore", "Build-card": "general-purpose"}[card.Title]
		if card.AssignedAgent != want || card.Result != "reported" {
			t.Fatalf("incorrect agent binding: %+v", card)
		}
	}
}

func TestBoardManualCompactKeepsReviewAndResult(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request := subagentRequest(t, r)
		reply := "card result"
		if strings.Contains(fmt.Sprint(request["messages"]), "Summarize this coding conversation") {
			reply = "compact summary"
		}
		subagentText(w, model.Chat, reply)
	}))
	s, _ := core.Snapshot(t.Context())
	err := core.EditBoard(t.Context(), contracts.EditBoard{
		Action: contracts.SaveBoard, Board: &contracts.Board{ProjectID: s.Projects[0].ID, Name: "Daily", AutoRun: true, Parallel: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	s, _ = core.Snapshot(t.Context())
	err = core.EditBoard(t.Context(), contracts.EditBoard{
		Action: contracts.SaveBoardCard, BoardID: s.Boards[0].ID, Card: &contracts.BoardCard{Title: "Check"},
	})
	if err != nil {
		t.Fatal(err)
	}
	s = waitProjectWork(t, core, func(s contracts.Snapshot) bool {
		return s.Boards[0].Cards[0].Column == contracts.BoardReview
	})
	card := s.Boards[0].Cards[0]
	if err := core.SendMessage(t.Context(), contracts.SendMessage{SessionID: card.SessionID, Text: "/compact"}); err != nil {
		t.Fatal(err)
	}
	waitProjectWork(t, core, func(s contracts.Snapshot) bool { return len(s.Runs) == 2 && runsFinished(s) })
	if err := core.deliverWorkNotes(t.Context()); err != nil {
		t.Fatal(err)
	}
	s, _ = core.Snapshot(t.Context())
	got := s.Boards[0].Cards[0]
	if got.Column != contracts.BoardReview || got.Result != "card result" || len(got.History) != len(card.History) {
		t.Fatalf("manual compaction counted as another attempt: %+v", got)
	}
}

func TestLegionRunsRolesInStages(t *testing.T) {
	engineers := regexp.MustCompile(`memberId="([^"]+)"`)
	release := make(chan struct{})
	finish := sync.OnceFunc(func() { close(release) })
	defer finish()
	var active atomic.Int32
	core, root := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		tools := map[string]bool{}
		for _, entry := range body["tools"].([]any) {
			name := entry.(map[string]any)["function"].(map[string]any)["name"].(string)
			tools[name] = true
		}
		var input string
		for _, m := range body["messages"].([]any) {
			item := m.(map[string]any)
			if item["role"] == "user" && !strings.HasPrefix(fmt.Sprint(item["content"]), "<system-reminder>") {
				input = fmt.Sprint(item["content"])
				break
			}
		}
		implement := strings.Contains(input, "本次负责实施")
		if tools["write"] != implement || tools["edit"] != implement || tools["subagent"] || tools["send_message"] || tools["memory"] {
			t.Errorf("incorrect military role permissions: %v", tools)
		}
		reply := func(s string) { subagentText(w, model.Chat, s) }
		switch {
		case strings.Contains(input, "本次负责侦察"):
			reply("SCOUTED")
		case strings.Contains(input, "本次负责制定计划"):
			matches := engineers.FindAllStringSubmatch(input, -1)
			if len(matches) != 2 || !strings.Contains(input, "SCOUTED") {
				t.Error("missing scout report or engineers")
				reply("missing")
				return
			}
			var assignments []contracts.LegionAssignment
			for i, m := range matches {
				name := fmt.Sprintf("item-%d.txt", i)
				assignments = append(assignments, contracts.LegionAssignment{MemberID: m[1], Task: name, Paths: []string{name}})
			}
			plan, _ := json.Marshal(map[string]any{"plan": "Create independent files", "assignments": assignments})
			reply(string(plan))
		case implement:
			if strings.Contains(fmt.Sprint(body["messages"]), "role:tool") {
				reply("IMPLEMENTED")
				return
			}
			active.Add(1)
			defer active.Add(-1)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			index := 0
			if strings.Contains(input, "Bravo（") {
				index = 1
			}
			subagentWireCall(w, model.Chat, "write", fmt.Sprintf(`{"path":"item-%d.txt","content":"done"}`, index))
		case strings.Contains(input, "本次负责审查"):
			if strings.Count(input, "IMPLEMENTED") != 2 {
				t.Error("review ran before both reports were available")
			}
			reply(`{"approved":true,"review":"REVIEWED"}`)
		case strings.Contains(input, "本次负责总结"):
			if !strings.Contains(input, "REVIEWED") {
				t.Error("missing reviewer result")
			}
			reply("All checks passed")
		default:
			t.Errorf("unknown legion instruction %.100s", input)
			reply("unknown")
		}
	}))
	state, _ := core.Snapshot(t.Context())
	edit := func(cmd contracts.EditLegion) {
		t.Helper()
		if err := core.EditLegion(t.Context(), cmd); err != nil {
			t.Fatal(err)
		}
	}
	edit(contracts.EditLegion{Action: contracts.LegionCreateSquad, ProjectID: state.Projects[0].ID, Template: contracts.LegionStandard, Name: "Crew"})
	state, _ = core.Snapshot(t.Context())
	edit(contracts.EditLegion{Action: contracts.LegionDeploy, SquadID: state.Legion.Squads[0].ID, Task: "Create two files"})
	wait := func(stage contracts.LegionStage) contracts.LegionOperation {
		t.Helper()
		state = waitProjectWork(t, core, func(s contracts.Snapshot) bool {
			return s.Legion.Operations[0].Stage == stage || s.Legion.Operations[0].Stage == contracts.LegionFailed
		})
		op := state.Legion.Operations[0]
		if op.Stage != stage {
			t.Fatalf("failed stage: %s (%+v)", op.Error, op.Jobs)
		}
		return op
	}
	op := wait(contracts.LegionAwaitingPlan)
	if len(state.Sessions) != 2 || len(op.Assignments) != 2 {
		t.Fatal("invalid pre-implementation state")
	}
	edit(contracts.EditLegion{Action: contracts.LegionConfirm, OperationID: op.ID})
	waitProjectWork(t, core, func(s contracts.Snapshot) bool { return active.Load() == 2 })
	finish()
	op = wait(contracts.LegionAwaitingAcceptance)
	if len(op.Jobs) != 6 || len(state.Sessions) != 6 || op.Summary != "All checks passed" || op.Review != "REVIEWED" {
		t.Fatalf("incomplete operation %+v", op)
	}
	for i := range 2 {
		data, err := os.ReadFile(filepath.Join(root, fmt.Sprintf("item-%d.txt", i)))
		if err != nil || string(data) != "done" {
			t.Fatalf("missing change %d: %v", i, err)
		}
	}
	edit(contracts.EditLegion{Action: contracts.LegionAccept, OperationID: op.ID})
	wait(contracts.LegionAccepted)
	if state.Legion.Squads[0].Stats.Wins != 1 {
		t.Fatal("accepted operation missing from history")
	}
}

func TestLegionWaitsForFollowUpAndCancelsActiveWork(t *testing.T) {
	planning, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	implementing, canceled := make(chan struct{}), make(chan struct{})
	candidate := regexp.MustCompile(`memberId="([^"]+)"`)
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := subagentRequest(t, r)
		text := fmt.Sprint(req["messages"])
		if strings.Contains(text, "本次负责实施") {
			close(implementing)
			<-r.Context().Done()
			close(canceled)
			return
		}
		match := candidate.FindStringSubmatch(text)
		if len(match) != 2 {
			t.Errorf("unexpected legion stage: %.120s", text)
			subagentText(w, model.Chat, "invalid")
			return
		}
		plan := "initial"
		if strings.Contains(text, "include logging") {
			plan = "revised"
		} else {
			close(planning)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		subagentText(w, model.Chat, fmt.Sprintf(`{"plan":%q,"assignments":[{"memberId":%q,"task":"Check tests","paths":["tests"]}]}`, plan, match[1]))
	}))
	wait := func(signal <-chan struct{}) {
		t.Helper()
		select {
		case <-signal:
		case <-time.After(20 * time.Second):
			t.Fatal("legion did not reach the expected stage")
		}
	}
	edit := func(cmd contracts.EditLegion) {
		t.Helper()
		if err := core.EditLegion(t.Context(), cmd); err != nil {
			t.Fatal(err)
		}
	}
	state, _ := core.Snapshot(t.Context())
	edit(contracts.EditLegion{Action: contracts.LegionCreateSquad, Template: contracts.LegionLight, ProjectID: state.Projects[0].ID})
	state, _ = core.Snapshot(t.Context())
	edit(contracts.EditLegion{Action: contracts.LegionDeploy, SquadID: state.Legion.Squads[0].ID, Task: "Test the change"})
	wait(planning)
	state, _ = core.Snapshot(t.Context())
	op := state.Legion.Operations[0]
	sessionID := op.Jobs[0].SessionID
	if err := core.SendMessage(t.Context(), contracts.SendMessage{
		SessionID: sessionID, RunID: contracts.ActiveRunID(state, sessionID), Text: "include logging", Delivery: contracts.DeliveryFollowUp,
	}); err != nil {
		t.Fatal(err)
	}
	unblock()
	state = waitProjectWork(t, core, func(s contracts.Snapshot) bool {
		return len(s.Runs) == 2 && runsFinished(s) && s.Legion.Operations[0].Stage != contracts.LegionPlanning
	})
	if result := state.Legion.Operations[0]; result.Plan != "revised" || result.Stage != contracts.LegionAwaitingPlan || len(result.Jobs) != 1 {
		t.Fatalf("settled before the queued instruction finished: %+v", result)
	}
	edit(contracts.EditLegion{Action: contracts.LegionConfirm, OperationID: op.ID})
	wait(implementing)
	edit(contracts.EditLegion{Action: contracts.LegionStop, OperationID: op.ID})
	wait(canceled)
	state = waitProjectWork(t, core, func(s contracts.Snapshot) bool {
		return s.Legion.Operations[0].Stage == contracts.LegionStopped
	})
	if jobs := state.Legion.Operations[0].Jobs; len(jobs) != 2 || jobs[1].Status != contracts.LegionJobStopped {
		t.Fatalf("stopped operation continued into review: %+v", jobs)
	}
}

func TestLegionAssaultUsesIndependentWorktrees(t *testing.T) {
	repo := temporaryGitRepository(t)
	id := regexp.MustCompile(`你的成员 ID 是 ([^。]+)。`)
	first := regexp.MustCompile(`成员 ([^，]+)，写入范围`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := subagentRequest(t, r)
		messages := req["messages"].([]any)
		var input string
		for _, raw := range messages {
			if m := raw.(map[string]any); m["role"] == "user" && !strings.HasPrefix(fmt.Sprint(m["content"]), "<system-reminder>") {
				input = fmt.Sprint(m["content"])
				break
			}
		}
		var reply string
		switch {
		case strings.Contains(input, "本次负责制定计划"):
			reply = `{"plan":"Each candidate edits the same tracked file."}`
		case strings.Contains(input, "本次负责实施"):
			match := id.FindStringSubmatch(input)
			if len(match) != 2 {
				t.Errorf("missing candidate identity in %q", input)
				break
			}
			last := messages[len(messages)-1].(map[string]any)
			if last["role"] != "tool" {
				goalResponse(w, model.Chat, "", &model.Call{ID: "read-tracked", Name: "read", Arguments: `{"path":"tracked.txt"}`}, true)
				return
			}
			if last["tool_call_id"] == "read-tracked" {
				subagentWireCall(w, model.Chat, "write", fmt.Sprintf(`{"path":"tracked.txt","content":%q}`, match[1]))
				return
			}
			reply = "Updated tracked.txt in " + match[1]
		case strings.Contains(input, "本次负责审查"):
			match := first.FindStringSubmatch(input)
			if len(match) != 2 || strings.Count(input, "候选工作树 ") != 3 || strings.Count(input, "Updated tracked.txt") != 3 {
				t.Errorf("review should include all three candidates: %q", input)
				break
			}
			reply = fmt.Sprintf(`{"approved":true,"review":"Reviewed each tree","winnerId":%q}`, match[1])
		case strings.Contains(input, "本次负责总结"):
			reply = "Ready for inspection"
		default:
			t.Errorf("unexpected stage %q", input)
		}
		subagentText(w, model.Chat, reply)
	}))
	t.Cleanup(server.Close)
	core := openRetentionHost(t, t.TempDir())
	saveModelCheckConfig(t, core, modelCheckConfig(model.Chat, server.URL))
	if err := core.CreateProject(t.Context(), contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: repo}}); err != nil {
		t.Fatal(err)
	}
	state := waitForProjectFiles(t, core)
	edit := func(cmd contracts.EditLegion) {
		t.Helper()
		if err := core.EditLegion(t.Context(), cmd); err != nil {
			t.Fatal(err)
		}
	}
	wait := func(stage contracts.LegionStage) contracts.LegionOperation {
		t.Helper()
		state = waitProjectWork(t, core, func(s contracts.Snapshot) bool {
			return s.Legion.Operations[0].Stage == stage || s.Legion.Operations[0].Stage == contracts.LegionFailed
		})
		op := state.Legion.Operations[0]
		if op.Stage != stage {
			t.Fatalf("expected %s: %s (%+v)", stage, op.Error, op.Jobs)
		}
		return op
	}
	edit(contracts.EditLegion{Action: contracts.LegionCreateSquad, Template: contracts.LegionAssault, ProjectID: state.Projects[0].ID})
	state, _ = core.Snapshot(t.Context())
	edit(contracts.EditLegion{Action: contracts.LegionDeploy, SquadID: state.Legion.Squads[0].ID, Task: "Compete on tracked.txt"})
	op := wait(contracts.LegionAwaitingPlan)
	edit(contracts.EditLegion{Action: contracts.LegionConfirm, OperationID: op.ID})
	op = wait(contracts.LegionAwaitingAcceptance)
	paths := map[string]string{}
	branches := map[string]bool{}
	for _, job := range op.Jobs {
		if job.Stage != contracts.LegionImplementing {
			continue
		}
		if job.WorktreePath == "" || job.WorktreePath == repo || job.Branch == "" || branches[job.Branch] {
			t.Fatalf("candidate is not isolated: %+v", job)
		}
		data, err := os.ReadFile(filepath.Join(job.WorktreePath, "tracked.txt"))
		if err != nil || string(data) != job.MemberID {
			t.Fatalf("member %s wrote %q in %q: %v", job.MemberID, data, job.WorktreePath, err)
		}
		paths[job.MemberID] = job.WorktreePath
		branches[job.Branch] = true
	}
	if len(paths) != 3 || paths[op.WinnerID] == "" {
		t.Fatalf("missing winning worktree: %+v", op)
	}
	edit(contracts.EditLegion{Action: contracts.LegionRework, OperationID: op.ID, MemberID: op.WinnerID, Feedback: "Verify the same file again"})
	revised := wait(contracts.LegionAwaitingAcceptance)
	if revised.Round != 2 || len(revised.Jobs) != len(op.Jobs)+3 || revised.Jobs[len(op.Jobs)].WorktreePath != paths[op.WinnerID] {
		t.Fatalf("targeted rework should reuse only the chosen candidate: %+v", revised.Jobs)
	}
	edit(contracts.EditLegion{Action: contracts.LegionAccept, OperationID: op.ID})
	wait(contracts.LegionAccepted)
	if got := runGitTest(t, repo, "status", "--porcelain"); got != "" {
		t.Fatalf("unexpected main checkout changes after accepting a candidate: %s", got)
	}
}
