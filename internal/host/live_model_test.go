package host

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestInternalFeedbackKeepsAcceptedTaskModelUntilUserInput(t *testing.T) {
	var mu sync.Mutex
	var selected []string
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		mu.Lock()
		selected = append(selected, body["model"].(string))
		mu.Unlock()
		goalResponse(w, model.Chat, "Done.", nil, true)
	}))
	state, _ := core.Snapshot(t.Context())
	provider := state.CustomProviders[0].Provider
	provider.Models = append(provider.Models, model.Model{ID: "next"})
	saveModelCheckConfig(t, core, provider)
	sendGoal(t, core, "Initial task")
	state = waitIdle(t, core)
	sid, target := state.Sessions[0].ID, "goal/next"
	if err := core.UpdateSession(t.Context(), contracts.UpdateSession{ID: sid, ModelID: &target}); err != nil {
		t.Fatal(err)
	}
	if err := core.queueHookResult(sid, agent.HookExecution{
		Rule: contracts.HookRule{ID: "internal-feedback"}, Result: agent.HookResult{Context: "Internal result"},
	}, true); err != nil {
		t.Fatal(err)
	}
	state = waitIdle(t, core, sid)
	if err := core.SendMessage(t.Context(), contracts.SendMessage{SessionID: sid, Text: "New user task"}); err != nil {
		t.Fatal(err)
	}
	state = waitIdle(t, core, sid)
	mu.Lock()
	captured := strings.Join(selected, ",")
	mu.Unlock()
	if captured != "model,model,next" || state.Sessions[0].ModelID != target {
		t.Fatalf("internal feedback applied the pending selection: models=%s session=%+v", captured, state.Sessions[0])
	}
}

func TestEachQueuedUserInputRetainsItsSubmittedSelection(t *testing.T) {
	for _, delivery := range []string{"steer", "follow-up"} {
		t.Run(delivery, func(t *testing.T) {
			started, release := make(chan struct{}), make(chan struct{})
			var releaseOnce sync.Once
			unblock := func() { releaseOnce.Do(func() { close(release) }) }
			var mu sync.Mutex
			var selected []string
			core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body := subagentRequest(t, r)
				mu.Lock()
				selected = append(selected, body["model"].(string))
				first := len(selected) == 1
				mu.Unlock()
				if first {
					close(started)
					select {
					case <-release:
					case <-r.Context().Done():
						return
					}
				}
				goalResponse(w, model.Chat, "Done.", nil, true)
			}))
			t.Cleanup(unblock)
			state, _ := core.Snapshot(t.Context())
			provider := state.CustomProviders[0].Provider
			provider.Models = []model.Model{{ID: "model"}, {ID: "two"}, {ID: "three"}}
			saveModelCheckConfig(t, core, provider)
			sendGoal(t, core, "First task")
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("initial task did not start")
			}
			state, _ = core.Snapshot(t.Context())
			sid := state.Sessions[0].ID
			for _, selected := range []string{"goal/two", "goal/three"} {
				cmd := contracts.SendMessage{
					SessionID: sid, Text: "Task for " + selected, ModelID: selected,
				}
				cmd.SetActiveDelivery(state, delivery)
				if err := core.SendMessage(t.Context(), cmd); err != nil {
					t.Fatal(err)
				}
			}
			latest := "goal/model"
			if err := core.UpdateSession(t.Context(), contracts.UpdateSession{ID: sid, ModelID: &latest}); err != nil {
				t.Fatal(err)
			}
			unblock()
			state = waitQueueDone(t, core, sid)
			mu.Lock()
			captured := strings.Join(selected, ",")
			mu.Unlock()
			wantModels, wantRuns := "model,two,three", 3
			if delivery == "steer" {
				wantModels, wantRuns = "model,model", 1
			}
			if captured != wantModels || len(state.Runs) != wantRuns || len(state.Queue) != 0 || state.Sessions[0].ModelID != latest {
				t.Fatalf("queued user tasks were merged or overwritten: models=%s runs=%+v queue=%+v session=%+v", captured, state.Runs, state.Queue, state.Sessions[0])
			}
			attempts := committedAttempts(t, core, sid)
			turns := map[string]string{}
			for _, request := range attempts {
				turns[request.TurnID] = request.ModelID
			}
			if len(turns) != wantRuns {
				t.Fatalf("incorrect per-turn usage: %+v", attempts)
			}
		})
	}
}

func TestLiveModelChangeSuppliesNewProviderToInheritedSubagent(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	var calls atomic.Int32
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		switch calls.Add(1) {
		case 1:
			close(started)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			goalResponse(w, model.Chat, "", &model.Call{ID: "write", Name: "write", Arguments: `{"path":"first.txt","content":"done"}`}, true)
		case 2:
			subagentText(w, model.Chat, "Write finished.")
		case 3:
			subagentCall(w, `{"agent":"worker","task":"Inspect"}`)
		case 4:
			if body["model"] != "new-model" || body["reasoning_effort"] != "high" {
				t.Errorf("child did not inherit new request selection: %+v", body)
			}
			subagentText(w, model.Chat, "CHILD DONE")
		default:
			subagentText(w, model.Chat, "PARENT DONE")
		}
	}))
	t.Cleanup(unblock)
	state, _ := core.Snapshot(t.Context())
	settings := state.Settings
	settings.Subagents = []contracts.SubagentProfile{{ID: "worker", Name: "Worker", Description: "Independent task"}}
	if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	if err := core.SendMessage(t.Context(), contracts.SendMessage{
		Text: "Delegate after writing", ModelID: "goal/model", ProjectID: state.Projects[0].ID,
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("parent did not start")
	}
	state, _ = core.Snapshot(t.Context())
	sid, target, effort := state.Sessions[0].ID, "new-provider/new-model", "High"
	provider := state.CustomProviders[0].Provider
	provider.ID, provider.Models = "new-provider", []model.Model{{ID: "new-model", ReasoningLevels: []string{"high"}}}
	for _, command := range []contracts.Operation{
		contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}},
		contracts.UpdateSession{ID: sid, ModelID: &target, ReasoningLevel: &effort},
		contracts.SendMessage{SessionID: sid, RunID: contracts.ActiveRunID(state, sid), Text: "Delegate with the new model", Delivery: contracts.DeliveryFollowUp},
	} {
		if err := command.Apply(t.Context(), core); err != nil {
			t.Fatal(err)
		}
	}
	unblock()
	state = waitSubagentState(t, core, func(state contracts.Snapshot) bool { return runsFinished(state) && len(state.Runs) == 3 })
	if calls.Load() != 5 {
		t.Fatalf("inherited task did not execute: calls=%d runs=%+v", calls.Load(), state.Runs)
	}
	for _, session := range state.Sessions {
		if session.LastOutcome != "completed" || session.ModelID != target {
			t.Fatalf("inherited task used stale configuration: %+v", session)
		}
	}
}

func TestLiveModelChangeKeepsRetriesOnAdmittedRequest(t *testing.T) {
	var mu sync.Mutex
	var requests []map[string]any
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		mu.Lock()
		requests = append(requests, body)
		attempt := len(requests)
		mu.Unlock()
		switch attempt {
		case 1:
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusServiceUnavailable)
		case 2:
			goalResponse(w, model.Chat, "", &model.Call{ID: "retry-write", Name: "write", Arguments: `{"path":"retry.txt","content":"once"}`}, true)
		default:
			goalResponse(w, model.Chat, "Done.", nil, true)
		}
	}))
	state, _ := core.Snapshot(t.Context())
	provider := state.CustomProviders[0].Provider
	provider.Models = []model.Model{
		{ID: "model", ReasoningLevels: []string{"low", "high"}},
		{ID: "other", ReasoningLevels: []string{"low", "high"}},
	}
	saveModelCheckConfig(t, core, provider)
	if err := core.SendMessage(t.Context(), contracts.SendMessage{
		Text: "Write retry.txt", ModelID: "goal/model", ReasoningLevel: "Low",
	}); err != nil {
		t.Fatal(err)
	}
	state = waitForRetry(t, core, 1)
	sid, target, effort := state.Sessions[0].ID, "goal/other", "High"
	if err := core.UpdateSession(t.Context(), contracts.UpdateSession{
		ID: sid, ModelID: &target, ReasoningLevel: &effort,
	}); err != nil {
		t.Fatal(err)
	}
	state = waitIdle(t, core, sid)
	if err := core.SendMessage(t.Context(), contracts.SendMessage{SessionID: sid, Text: "Next task"}); err != nil {
		t.Fatal(err)
	}
	state = waitIdle(t, core, sid)
	mu.Lock()
	captured := append([]map[string]any(nil), requests...)
	mu.Unlock()
	if len(captured) != 4 || captured[0]["model"] != "model" || captured[1]["model"] != "model" ||
		requestEffort(captured[1], model.Chat) != "low" || captured[2]["model"] != "model" ||
		requestEffort(captured[2], model.Chat) != "low" || captured[3]["model"] != "other" ||
		requestEffort(captured[3], model.Chat) != "high" || state.Runs[0].Status != "completed" {
		t.Fatalf("retry changed the admitted request: requests=%+v runs=%+v", captured, state.Runs)
	}
}

func TestLiveModelChangesApplyAtUserInputBoundaries(t *testing.T) {
	for _, protocol := range []model.Protocol{model.Chat, model.Responses, model.Messages} {
		for _, change := range []string{"reasoning", "model", "provider", "provider-config", "steer", "follow-up"} {
			t.Run(string(protocol)+"/"+change, func(t *testing.T) {
				started, release := make(chan struct{}), make(chan struct{})
				var releaseOnce sync.Once
				unblock := func() { releaseOnce.Do(func() { close(release) }) }
				var mu sync.Mutex
				var requests []map[string]any
				var paths, keys []string
				nextProtocol := protocol
				if change == "provider" {
					switch protocol {
					case model.Chat:
						nextProtocol = model.Responses
					case model.Responses:
						nextProtocol = model.Messages
					default:
						nextProtocol = model.Chat
					}
				}
				core, workspace := goalTestCore(t, protocol, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
						return
					}
					mu.Lock()
					requests = append(requests, body)
					paths = append(paths, r.URL.Path)
					keys = append(keys, r.Header.Get("Authorization")+r.Header.Get("x-api-key"))
					first := len(requests) == 1
					mu.Unlock()
					if first {
						close(started)
						select {
						case <-release:
						case <-r.Context().Done():
							t.Error("changing settings canceled the current request")
							return
						}
						goalResponse(w, protocol, "", &model.Call{ID: "live-write", Name: "write", Arguments: `{"path":"live.txt","content":"preserved"}`}, true)
						return
					}
					responseProtocol := model.Chat
					switch r.URL.Path {
					case "/v1/responses":
						responseProtocol = model.Responses
					case "/v1/messages":
						responseProtocol = model.Messages
					}
					goalResponse(w, responseProtocol, "Done.", nil, true)
				}))
				// Release before the core/server cleanup, including failed assertions.
				t.Cleanup(unblock)
				state, _ := core.Snapshot(t.Context())
				provider := state.CustomProviders[0].Provider
				provider.APIKey = "old-fixture-key"
				provider.Models = []model.Model{
					{ID: "model", ReasoningLevels: []string{"low", "high"}, ContextWindow: 1000000, InputPrice: 1},
					{ID: "other", ReasoningLevels: []string{"low", "high"}, ContextWindow: 200000, InputPrice: 2},
				}
				save := func(p model.Provider) {
					t.Helper()
					saveModelCheckConfig(t, core, p)
				}
				save(provider)
				if change == "provider" {
					target := model.CloneProvider(provider)
					target.ID, target.Name, target.Protocol, target.APIKey = "target", "Target", nextProtocol, "new-fixture-key"
					save(target)
				}
				if err := core.SendMessage(t.Context(), contracts.SendMessage{
					Text: "Write live.txt", ProjectID: state.Projects[0].ID, ModelID: "goal/model", ReasoningLevel: "Low",
				}); err != nil {
					t.Fatal(err)
				}
				select {
				case <-started:
				case <-time.After(5 * time.Second):
					t.Fatal("first request did not start")
				}
				state, _ = core.Snapshot(t.Context())
				sid := state.Sessions[0].ID
				wantModel, wantReason, wantKey := "goal/model", "High", "old-fixture-key"
				switch change {
				case "model", "steer", "follow-up":
					wantModel = "goal/other"
				case "provider":
					wantModel, wantKey = "target/other", "new-fixture-key"
				case "provider-config":
					provider.APIKey = "new-fixture-key"
					provider.Models[0].ContextWindow = 300000
					provider.Models[0].InputPrice = 3
					save(provider)
					wantKey = "new-fixture-key"
				}
				if change == "steer" || change == "follow-up" {
					cmd := contracts.SendMessage{
						SessionID: sid, Text: "Keep going", ModelID: wantModel, ReasoningLevel: wantReason,
					}
					cmd.SetActiveDelivery(state, change)
					if err := core.SendMessage(t.Context(), cmd); err != nil {
						t.Fatalf("live send was rejected: %v", err)
					}
				} else if err := core.UpdateSession(t.Context(), contracts.UpdateSession{
					ID: sid, ModelID: &wantModel, ReasoningLevel: &wantReason,
				}); err != nil {
					t.Fatalf("live update was rejected: %v", err)
				}
				state, _ = core.Snapshot(t.Context(), sid)
				if state.Sessions[0].ModelID != wantModel || state.Sessions[0].ReasoningLevel != wantReason || state.Runs[0].Status != "running" {
					t.Fatalf("selection was not saved without stopping: %+v", state)
				}
				unblock()
				state = waitQueueDone(t, core, sid)
				if change != "follow-up" {
					if len(state.Runs) != 1 || state.Runs[0].Status != "completed" {
						t.Fatalf("picker edit interrupted the current task: %+v", state.Runs)
					}
					if err := core.SendMessage(t.Context(), contracts.SendMessage{SessionID: sid, Text: "Next task"}); err != nil {
						t.Fatal(err)
					}
					state = waitIdle(t, core, sid)
				}
				if len(state.Runs) != 2 || state.Runs[0].Status != "completed" || state.Runs[1].Status != "completed" {
					t.Fatalf("change interrupted or restarted the run: %+v", state.Runs)
				}
				data, err := os.ReadFile(filepath.Join(workspace, "live.txt"))
				if err != nil || string(data) != "preserved" {
					t.Fatalf("in-flight tool call was lost: %q, %v", data, err)
				}
				mu.Lock()
				captured, capturedPaths, capturedKeys := append([]map[string]any(nil), requests...), append([]string(nil), paths...), append([]string(nil), keys...)
				mu.Unlock()
				type selection struct {
					turn, modelID string
					protocol      model.Protocol
					effort, key   string
					window        int
					cost          float64
				}
				active := selection{
					turn: state.Runs[0].ID, modelID: "goal/model", protocol: protocol, effort: "low",
					key: "old-fixture-key", window: 1000000, cost: 5e-6,
				}
				next := selection{
					turn: state.Runs[1].ID, modelID: wantModel, protocol: nextProtocol, effort: "high",
					key: wantKey, window: 1000000, cost: 5e-6,
				}
				switch change {
				case "model", "provider", "steer", "follow-up":
					next.window, next.cost = 200000, 10e-6
				case "provider-config":
					next.window, next.cost = 300000, 15e-6
				}
				if active.turn == "" || next.turn == "" || active.turn == next.turn {
					t.Fatal("expected two distinct turns")
				}
				rounds := [...]selection{active, active, next}
				if len(captured) != len(rounds) {
					t.Fatalf("requests=%d, want %d", len(captured), len(rounds))
				}
				replies := liveModelRoundReplies(t, state.Messages[sid], change)
				core.mu.Lock()
				disk, err := core.journal.Read(state.Sessions[0], core.journal.Records[sid])
				core.mu.Unlock()
				if err != nil {
					t.Fatal(err)
				}
				saved := liveModelRoundReplies(t, disk.Messages, change)
				var replyIDs []string
				for _, message := range disk.History {
					if message.Role == "assistant" {
						replyIDs = append(replyIDs, message.ReplyID)
					}
				}
				if len(replyIDs) != len(rounds) || len(disk.Attempts) != len(rounds) {
					t.Fatalf("persisted assistant rounds=%d attempts=%d, want %d each", len(replyIDs), len(disk.Attempts), len(rounds))
				}
				for i, want := range rounds {
					body := captured[i]
					providerID, modelID, _ := strings.Cut(want.modelID, "/")
					if body["model"] != modelID || requestEffort(body, want.protocol) != want.effort || !strings.Contains(capturedKeys[i], want.key) {
						t.Fatalf("request %d used the wrong task settings for %s (%s)", i+1, want.modelID, want.effort)
					}
					encoded, _ := json.Marshal(body)
					payload := string(encoded)
					if i > 0 && (!strings.Contains(payload, "Write live.txt") || !strings.Contains(payload, "live-write") || !strings.Contains(payload, "Wrote")) {
						t.Fatal("model/provider switch lost the earlier user message or tool exchange")
					}
					if i == 1 && strings.Contains(payload, "Keep going") != (change == "steer") {
						t.Fatal("only steering should reach the active turn")
					}
					if i == 2 && change == "follow-up" && !strings.Contains(payload, "Keep going") {
						t.Fatal("the next turn lost the queued input")
					}
					path := map[model.Protocol]string{model.Chat: "/v1/chat/completions", model.Responses: "/v1/responses", model.Messages: "/v1/messages"}[want.protocol]
					if capturedPaths[i] != path {
						t.Fatalf("request used %s, want %s", capturedPaths[i], path)
					}
					reply, stored := replies[i], saved[i]
					if replyIDs[i] != reply.ID || stored.ID != reply.ID || stored.TurnID != reply.TurnID || stored.ModelID != reply.ModelID || stored.Usage != reply.Usage {
						t.Fatalf("round %d persisted reply or history differs from the snapshot", i+1)
					}
					if reply.TurnID != want.turn || reply.ModelID != want.modelID {
						t.Fatalf("round %d reply model=%s, want %s, correct turn=%t", i+1, reply.ModelID, want.modelID, reply.TurnID == want.turn)
					}
					if reply.Usage.ContextLimit != want.window || reply.Usage.Cost.Amount != want.cost {
						t.Fatalf("round %d reply window=%d cost=%g, want %d and %g", i+1, reply.Usage.ContextLimit, reply.Usage.Cost.Amount, want.window, want.cost)
					}
					attempt := disk.Attempts[i]
					if attempt.Failed || attempt.TurnID != want.turn || attempt.ProviderID != providerID || attempt.ModelID != body["model"] {
						t.Fatalf("attempt %d model=%s/%s, want %s, correct turn=%t failed=%t", i+1, attempt.ProviderID, attempt.ModelID, want.modelID, attempt.TurnID == want.turn, attempt.Failed)
					}
					if !attempt.Usage.Known || attempt.Usage.Input != 5 || attempt.Usage.Output != 3 || attempt.Cost.Amount != want.cost {
						t.Fatalf("attempt %d usage=%+v cost=%g, want 5 input, 3 output and %g", i+1, attempt.Usage, attempt.Cost.Amount, want.cost)
					}
				}
			})
		}
	}
}

func liveModelRoundReplies(t *testing.T, messages []contracts.Message, change string) [3]contracts.Message {
	t.Helper()
	inputs := []string{"Write live.txt", "Next task"}
	switch change {
	case "steer":
		inputs = []string{"Write live.txt", "Keep going", "Next task"}
	case "follow-up":
		inputs[1] = "Keep going"
	}
	if len(messages) != 2*len(inputs) {
		t.Fatalf("messages=%d, want %d user/reply pairs", len(messages), len(inputs))
	}
	seen := make(map[string]bool)
	for i, text := range inputs {
		user, reply := messages[2*i], messages[2*i+1]
		if user.Role != "user" || contracts.MessageText(user) != text || reply.Role != "assistant" || reply.ID == "" || seen[reply.ID] {
			t.Fatalf("missing input or distinct assistant reply at pair %d", i+1)
		}
		seen[reply.ID] = true
	}
	// The tool round and its answer share a reply unless steering intervenes.
	first, answer, next := messages[1], messages[len(messages)-3], messages[len(messages)-1]
	if len(first.Blocks) == 0 || first.Blocks[0].Tool == nil || first.Blocks[0].Tool.ID != "live-write" || first.Blocks[0].Tool.Status != "completed" {
		t.Fatal("the first reply lost the completed write")
	}
	if change == "steer" && (messages[2].TurnID != first.TurnID || contracts.MessageText(first) != "") {
		t.Fatal("steering must separate the write and the answer within the active turn")
	}
	if contracts.MessageText(answer) != "Done." || contracts.MessageText(next) != "Done." {
		t.Fatal("missing final text for the active or next turn")
	}
	return [3]contracts.Message{first, answer, next}
}

func requestEffort(body map[string]any, protocol model.Protocol) string {
	if protocol == model.Chat {
		effort, _ := body["reasoning_effort"].(string)
		return effort
	}
	key := "reasoning"
	if protocol == model.Messages {
		key = "output_config"
	}
	value, _ := body[key].(map[string]any)
	effort, _ := value["effort"].(string)
	return effort
}

func TestSteeringCarriesFileSummaryToFinalReply(t *testing.T) {
	first, releaseFirst := make(chan struct{}), make(chan struct{})
	correction, releaseCorrection := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			close(first)
			select {
			case <-releaseFirst:
			case <-r.Context().Done():
				return
			}
			goalResponse(w, model.Chat, "", &model.Call{ID: "first-write", Name: "write", Arguments: `{"path":"summary.txt","content":"before correction\n"}`}, true)
		case 2:
			close(correction)
			select {
			case <-releaseCorrection:
			case <-r.Context().Done():
				return
			}
			goalResponse(w, model.Chat, "", &model.Call{ID: "second-write", Name: "write", Arguments: `{"path":"summary.txt","content":"after correction\n"}`}, true)
		default:
			goalResponse(w, model.Chat, "Done.", nil, true)
		}
	}))
	var firstOnce, correctionOnce sync.Once
	unblockFirst := func() { firstOnce.Do(func() { close(releaseFirst) }) }
	unblockCorrection := func() { correctionOnce.Do(func() { close(releaseCorrection) }) }
	t.Cleanup(unblockFirst)
	t.Cleanup(unblockCorrection)
	wait := func(ready <-chan struct{}) {
		t.Helper()
		select {
		case <-ready:
		case <-time.After(5 * time.Second):
			t.Fatal("model request did not start")
		}
	}

	sendGoal(t, core, "Write the first version")
	wait(first)
	state, _ := core.Snapshot(t.Context())
	sessionID := state.Sessions[0].ID
	if err := core.SendMessage(t.Context(), contracts.SendMessage{
		SessionID: sessionID, RunID: contracts.ActiveRunID(state, sessionID), Delivery: "steer", Text: "Write the corrected version",
	}); err != nil {
		t.Fatal(err)
	}
	unblockFirst()
	wait(correction)
	state, _ = core.Snapshot(t.Context(), sessionID)
	for _, message := range state.Messages[sessionID] {
		if message.Role == "assistant" && len(message.FileChanges) != 0 {
			t.Fatalf("the steering boundary published a summary: %+v", message.FileChanges)
		}
	}
	unblockCorrection()
	state = waitIdle(t, core, sessionID)
	var summaries []contracts.ReplyFileChange
	for _, message := range state.Messages[sessionID] {
		summaries = append(summaries, message.FileChanges...)
	}
	if len(summaries) != 1 || summaries[0].Path != "summary.txt" || summaries[0].Status != "added" ||
		summaries[0].Before != "" || summaries[0].After != "after correction\n" {
		t.Fatalf("final file summary = %+v", summaries)
	}
}
