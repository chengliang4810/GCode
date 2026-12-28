package host

import (
	"context"
	"encoding/json"
	registry "gcode/internal/providers"
	sessions "gcode/internal/session"
	"gcode/internal/session/hooks"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func boundHookModel(t *testing.T, core *Host) agent.Model {
	t.Helper()
	provider, configured, err := registry.Resolve(core.providers, "goal/model")
	if err != nil {
		t.Fatal(err)
	}
	gateway, err := core.client.Bind(provider, configured)
	if err != nil {
		t.Fatal(err)
	}
	return gateway
}

func TestHookRuntimeAgentUsesActualToolsAndInheritedModel(t *testing.T) {
	for _, repeat := range []bool{false, true} {
		t.Run(map[bool]string{true: "limit", false: "complete"}[repeat], func(t *testing.T) {
			var calls atomic.Int32
			core, cwd := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body := subagentRequest(t, r)
				var names []string
				for _, raw := range body["tools"].([]any) {
					fn := raw.(map[string]any)["function"].(map[string]any)
					names = append(names, fn["name"].(string))
				}
				if slices.Contains(names, "subagent") || slices.Contains(names, "ask_user_question") || !slices.Contains(names, "read") || !slices.Contains(names, "shell") {
					t.Errorf("wrong tools %v", names)
				}
				if calls.Add(1) == 1 || repeat {
					subagentWireCall(w, model.Chat, "read", `{"path":"proof.txt"}`)
					return
				}
				payload, _ := json.Marshal(body)
				if !strings.Contains(string(payload), "REAL FILE EVIDENCE") {
					t.Error("tool result absent")
				}
				subagentText(w, model.Chat, `{"ok":true}`)
			}))
			writeResourceFile(t, cwd, "proof.txt", "REAL FILE EVIDENCE")
			tools, tasks := agent.NewToolSet(t.Context(), agent.RunToolOptions{})
			defer tasks.Close()
			evaluate := hooks.Evaluator(hooks.Options{Model: boundHookModel(t, core), Tools: tools, Protocol: model.Chat}, contracts.Session{})
			result, err := evaluate(t.Context(), contracts.HookRule{Type: "agent", Prompt: "Read proof.txt and verify."}, agent.HookInput{CWD: cwd})
			if repeat {
				if err == nil || !strings.Contains(err.Error(), "50") || calls.Load() != 50 {
					t.Fatalf("calls=%d err=%v", calls.Load(), err)
				}
			} else if err != nil || result.Output != `{"ok":true}` || calls.Load() != 2 {
				t.Fatalf("evaluation=%+v calls=%d err=%v", result, calls.Load(), err)
			}
		})
	}
}

func TestHookRuntimeMCPUsesExactConnectedNamespace(t *testing.T) {
	var discovered, called atomic.Int32
	server := modernMCPFixture(t, &discovered, &called)
	defer server.Close()
	core, root := resourceCore(t)
	input := contracts.MCPServerInput{ID: "service", Name: "example__service", Transport: "http", URL: server.URL, Enabled: true}
	saveResource(t, core, contracts.SaveMCP, &contracts.ResourceInput{MCP: &input})
	tools, _, err := core.loadMCPTools(t.Context(), root, contracts.Session{ID: "hooks", CWD: t.TempDir()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	evaluate := hooks.Evaluator(hooks.Options{Tools: tools}, contracts.Session{})
	result, err := evaluate(t.Context(), contracts.HookRule{Type: "mcp_tool", MCPServer: input.Name, ToolName: "echo", ToolInput: json.RawMessage(`{"path":"proof.txt"}`)}, agent.HookInput{})
	if err != nil || called.Load() != 1 || !strings.Contains(result.Output, "MODERN MCP BUSINESS RESULT") {
		t.Fatalf("%+v %v", result, err)
	}
	_, err = evaluate(t.Context(), contracts.HookRule{Type: "mcp_tool", MCPServer: "service", ToolName: "echo"}, agent.HookInput{})
	if err == nil || called.Load() != 1 {
		t.Fatal("missing server matched a different tool")
	}
	_, err = evaluate(t.Context(), contracts.HookRule{Type: "mcp_tool", MCPServer: "example", ToolName: "service__echo"}, agent.HookInput{})
	if err == nil || called.Load() != 1 {
		t.Fatal("hook matched a different server and tool with the same normalized full name")
	}
}

func TestHookRuntimePromptUsesActualConfiguredProvider(t *testing.T) {
	var requests atomic.Int32
	var verification atomic.Int32
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		requests.Add(1)
		if body["model"] != "model" {
			t.Errorf("hook alias leaked to provider: %v", body["model"])
		}
		messages, _ := body["messages"].([]any)
		first, _ := messages[0].(map[string]any)
		system, _ := first["content"].(string)
		if strings.HasPrefix(system, "Evaluate the hook condition") {
			verification.Add(1)
			goalResponse(w, model.Chat, `{"ok":true}`, nil, true)
			return
		}
		goalResponse(w, model.Chat, "Completed.", nil, true)
	}))
	state, _ := core.Snapshot(context.Background())
	settings := state.Settings
	settings.Hooks = []contracts.HookRule{{ID: "prompt-check", Event: contracts.HookUserPromptSubmit, Type: "prompt", Prompt: "Check the submitted task. $ARGUMENTS", Model: "haiku", Enabled: true}}
	if err := core.UpdateSettings(context.Background(), contracts.UpdateSettings{Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	sendGoal(t, core, "Inspect the fixture")
	state = waitSubagentState(t, core, runsFinished)
	if state.Runs[0].Status != "completed" || verification.Load() != 1 || requests.Load() != 2 {
		t.Fatalf("requests=%d verification=%d runs=%+v", requests.Load(), verification.Load(), state.Runs)
	}
}

func TestHookRuntimeQueueIsInternalAndSurvivesObserverDisconnect(t *testing.T) {
	var requests atomic.Int32
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = subagentRequest(t, r)
		requests.Add(1)
		goalResponse(w, model.Chat, "Completed.", nil, true)
	}))
	sendGoal(t, core, "Initial task")
	state := waitSubagentState(t, core, runsFinished)
	sessionID := state.Sessions[0].ID
	observerCtx, cancel := context.WithCancel(context.Background())
	_, err := core.Subscribe(observerCtx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := core.queueHookResult(sessionID, agent.HookExecution{Rule: contracts.HookRule{ID: "async"}, Result: agent.HookResult{Context: "async facts"}}, false); err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	pending, err := core.pendingInputsLocked(sessionID)
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 1 || pending[0].UserInput || !strings.Contains(pending[0].Text, "async facts") {
		t.Fatalf("hook result became human input: %+v", pending)
	}
	if err := core.queueHookResult(sessionID, agent.HookExecution{Rule: contracts.HookRule{ID: "rewake"}, ExitCode: 2, Stderr: "verify the background result"}, true); err != nil {
		t.Fatal(err)
	}
	state = waitSubagentState(t, core, runsFinished, sessionID)
	if requests.Load() != 2 || state.Sessions[0].LastOutcome != "completed" {
		t.Fatalf("observer cancellation stopped continuation: requests=%d state=%+v", requests.Load(), state.Sessions[0])
	}
	releaseView := pinSessionView(t, core, sessionID)
	defer releaseView()
	core.mu.Lock()
	defer core.mu.Unlock()
	for _, text := range []string{"async facts", "verify the background result"} {
		found := 0
		for _, message := range core.journal.Transcripts[sessionID].History {
			if strings.Contains(message.Text, text) {
				found++
				if message.UserInput {
					t.Error("hook notification was marked human")
				}
			}
		}
		if found != 1 {
			t.Fatalf("hook notification %q recorded %d times", text, found)
		}
	}
	if pending, err := core.pendingInputsLocked(sessionID); err != nil || len(pending) != 0 {
		t.Fatalf("accepted hook notifications remained pending: %+v %v", pending, err)
	}
}

func TestHookRuntimeRedactsSensitiveOutputAndExportsBoundTranscript(t *testing.T) {
	core, workspace := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = subagentRequest(t, r)
		goalResponse(w, model.Chat, "Completed.", nil, true)
	}))
	sendGoal(t, core, "Initial task")
	state := waitSubagentState(t, core, runsFinished)
	session := state.Sessions[0]
	releaseView := pinSessionView(t, core, session.ID)
	defer releaseView()
	secret := "private-hook-credential"
	t.Setenv("GCODE_TEST_HOOK_API_TOKEN", secret)
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	rule := contracts.HookRule{ID: "sensitive", Event: contracts.HookSessionStart, Type: "command", Command: program, Enabled: true,
		AllowedEnvVars: []string{"GCODE_TEST_HOOK_API_TOKEN"}, Args: []string{"-test.run=^TestEngineHookProcessHelper$", "--", "host-hook-helper", filepath.Join(workspace, "hook.json"),
			`{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"` + secret + `"}}`}}
	run := &sessions.Execution{ID: "fixture-hook-run"}
	runner, invoke := core.runHookRunner(session, run, []contracts.HookRule{rule}, hooks.Options{})
	result, err := invoke(context.Background(), agent.HookInput{Event: contracts.HookSessionStart, Source: "startup"})
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.WaitBackground(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(result.Context, secret) || !strings.Contains(result.Context, "[REDACTED]") {
		t.Fatalf("model-facing secret leak: %+v", result)
	}
	state, _ = core.Snapshot(context.Background(), session.ID)
	public, _ := json.Marshal(state)
	if strings.Contains(string(public), secret) {
		t.Fatal("secret leaked into public diagnostics")
	}
	data, err := os.ReadFile(filepath.Join(workspace, "hook.json"))
	if err != nil {
		t.Fatal(err)
	}
	var input agent.HookInput
	if err := json.Unmarshal(data, &input); err != nil {
		t.Fatal(err)
	}
	root, err := core.storage.Resolve(session.StorageRootID)
	if err != nil {
		t.Fatal(err)
	}
	wantPath := filepath.Join(root, "sessions", session.ID, "hook-transcript.jsonl")
	if input.TranscriptPath != wantPath {
		t.Fatalf("transcript escaped session root: %q want %q", input.TranscriptPath, wantPath)
	}
	transcript, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(transcript)), "\n")
	if len(lines) < 2 {
		t.Fatalf("actual history missing: %s", transcript)
	}
	for _, line := range lines {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatal(err)
		}
		if record["message"] == nil {
			t.Fatalf("missing Claude message shape: %s", line)
		}
	}
}

func TestHookRuntimeSubagentStartPrecedesActualChildModel(t *testing.T) {
	var parentCalls, childCalls atomic.Int32
	core, workspace := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		raw, _ := json.Marshal(body)
		if strings.Contains(string(raw), "Subagent task instructions:") {
			childCalls.Add(1)
			if strings.Count(string(raw), "startup facts") != 1 {
				t.Errorf("child context missing or duplicated: %s", raw)
			}
			goalResponse(w, model.Chat, "Child completed.", nil, true)
			return
		}
		if parentCalls.Add(1) == 1 {
			goalResponse(w, model.Chat, "", &model.Call{ID: "delegate", Name: "subagent", Arguments: `{"agent":"worker","task":"Inspect the code"}`}, true)
			return
		}
		goalResponse(w, model.Chat, "Parent completed.", nil, true)
	}))
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	state, _ := core.Snapshot(context.Background())
	settings := state.Settings
	settings.Subagents = []contracts.SubagentProfile{{ID: "worker", Name: "Worker", Description: "Inspect code"}}
	for _, event := range []contracts.HookEvent{contracts.HookSubagentStart, contracts.HookSubagentStop} {
		output := `{}`
		if event == contracts.HookSubagentStart {
			output = `{"decision":"block","reason":"Start cannot block creation","hookSpecificOutput":{"hookEventName":"SubagentStart","additionalContext":"startup facts"}}`
		}
		settings.Hooks = append(settings.Hooks, contracts.HookRule{ID: string(event), Event: event, Matcher: "worker", Type: "command", Command: program, Enabled: true,
			Args: []string{"-test.run=^TestEngineHookProcessHelper$", "--", "host-hook-helper", filepath.Join(workspace, string(event)+".json"), output}})
	}
	if err := core.UpdateSettings(context.Background(), contracts.UpdateSettings{Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	sendGoal(t, core, "Delegate the inspection")
	state = waitSubagentState(t, core, runsFinished)
	if parentCalls.Load() != 2 || childCalls.Load() != 1 {
		t.Fatalf("parent=%d child=%d runs=%+v", parentCalls.Load(), childCalls.Load(), state.Runs)
	}
	var parent, child contracts.Session
	for _, session := range state.Sessions {
		if session.SubagentType == "worker" {
			child = session
		} else {
			parent = session
		}
	}
	for _, event := range []contracts.HookEvent{contracts.HookSubagentStart, contracts.HookSubagentStop} {
		data, err := os.ReadFile(filepath.Join(workspace, string(event)+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var input agent.HookInput
		if err := json.Unmarshal(data, &input); err != nil {
			t.Fatal(err)
		}
		if input.SessionID != parent.ID || input.AgentID != child.ID || input.SubagentType != "worker" {
			t.Fatalf("%s lost public parent/child identity: %+v", event, input)
		}
		if event == contracts.HookSubagentStop && input.AgentTranscriptPath == input.TranscriptPath {
			t.Fatalf("child transcript reused parent transcript: %+v", input)
		}
	}
}

func TestHookRuntimeManualCompactionTriggersActualLifecycle(t *testing.T) {
	var summaries atomic.Int32
	core, workspace := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		raw, _ := json.Marshal(body)
		if strings.Contains(string(raw), "Summarize this coding conversation") {
			summaries.Add(1)
			goalResponse(w, model.Chat, "Actual provider summary.", nil, true)
			return
		}
		goalResponse(w, model.Chat, "Completed.", nil, true)
	}))
	sendGoal(t, core, "Initial task")
	state := waitSubagentState(t, core, runsFinished)
	sessionID := state.Sessions[0].ID
	releaseView := pinSessionView(t, core, sessionID)
	defer releaseView()
	core.mu.Lock()
	for i := 0; i < 4; i++ {
		message := model.Message{Role: "user", Text: "fixture history"}
		core.journal.Transcripts[sessionID].History = append(core.journal.Transcripts[sessionID].History, message)
		core.journal.Transcripts[sessionID].Context = append(core.journal.Transcripts[sessionID].Context, message)
	}
	core.mu.Unlock()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	settings := state.Settings
	for _, event := range []contracts.HookEvent{contracts.HookPreCompact, contracts.HookPostCompact, contracts.HookSessionStart} {
		settings.Hooks = append(settings.Hooks, contracts.HookRule{ID: string(event), Event: event, Type: "command", Command: program, Enabled: true,
			Args: []string{"-test.run=^TestEngineHookProcessHelper$", "--", "host-hook-helper", filepath.Join(workspace, string(event)+".json"), `{}`}})
	}
	if err := core.UpdateSettings(context.Background(), contracts.UpdateSettings{Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	if err := core.SendMessage(context.Background(), contracts.SendMessage{SessionID: sessionID, Text: "/compact"}); err != nil {
		t.Fatal(err)
	}
	state = waitSubagentState(t, core, runsFinished, sessionID)
	if summaries.Load() != 1 {
		t.Fatalf("compaction did not call actual configured provider: %d runs=%+v", summaries.Load(), state.Runs)
	}
	for _, event := range []contracts.HookEvent{contracts.HookPreCompact, contracts.HookPostCompact, contracts.HookSessionStart} {
		data, err := os.ReadFile(filepath.Join(workspace, string(event)+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var input agent.HookInput
		if err := json.Unmarshal(data, &input); err != nil {
			t.Fatal(err)
		}
		if event == contracts.HookSessionStart && input.Source != "compact" {
			t.Fatalf("%+v", input)
		}
		if event != contracts.HookSessionStart && input.Trigger != "manual" {
			t.Fatalf("%+v", input)
		}
		if event == contracts.HookPostCompact && !strings.Contains(input.CompactSummary, "Actual provider summary.") {
			t.Fatalf("%+v", input)
		}
	}
}

func TestHookRuntimeEventsExposeActualProcessResultAndIdentity(t *testing.T) {
	core, workspace := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = subagentRequest(t, r)
		goalResponse(w, model.Chat, "Completed.", nil, true)
	}))
	sendGoal(t, core, "Initial task")
	state := waitSubagentState(t, core, runsFinished)
	session := state.Sessions[0]
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events, err := core.Subscribe(ctx, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	rule := contracts.HookRule{ID: "local/Stop/0/0", Name: "nonunique-name", Event: contracts.HookStop, Type: "command", Command: program, Enabled: true,
		Args: []string{"-test.run=^TestEngineHookProcessHelper$", "--", "host-hook-helper", filepath.Join(workspace, "event-input.json"), `{}`}}
	runner, invoke := core.runHookRunner(session, &sessions.Execution{ID: "hook-event"}, []contracts.HookRule{rule}, hooks.Options{})
	if _, err := invoke(context.Background(), agent.HookInput{Event: contracts.HookStop}); err != nil {
		t.Fatal(err)
	}
	if err := runner.WaitBackground(); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case event := <-events:
			if event.Kind != "hook.finished" {
				continue
			}
			if event.ResourceID != rule.ID || event.ExitCode == nil || *event.ExitCode != 0 || event.Error != "" || event.Text != `{}` {
				t.Fatalf("lost actual process evidence: %+v", event)
			}
			if event.Message == nil || len(event.Message.Blocks) != 1 {
				t.Fatalf("hook record missing from event: %+v", event)
			}
			block := event.Message.Blocks[0]
			if block.Kind != "hook" || block.Text != "" || block.Hook == nil ||
				block.Hook.RuleID != rule.ID || block.Hook.Event != contracts.HookStop ||
				block.Hook.Status != "completed" || block.Hook.Details != `{}` {
				t.Fatalf("hook event was rendered as reply text or lost its typed evidence: %+v", block)
			}
			return
		default:
			t.Fatal("hook.finished event missing")
		}
	}
}

func TestHookRuntimeRedactsExpandedMCPHeadersInSession(t *testing.T) {
	const secret = "resolved-mcp-header"
	t.Setenv("GCODE_HOOK_TEST_MCP", secret)
	var discovered, called, requests atomic.Int32
	server := modernMCPFixture(t, &discovered, &called)
	defer server.Close()
	core, cwd := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		requests.Add(1)
		raw, _ := json.Marshal(body["messages"])
		if strings.Contains(string(raw), secret) || !strings.Contains(string(raw), "observed [REDACTED]") {
			t.Error("expanded MCP token was not redacted from hook context")
		}
		goalResponse(w, model.Chat, "Done.", nil, true)
	}))
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	input := contracts.MCPServerInput{Name: "modern", ID: "modern", Transport: "http", URL: server.URL, Enabled: true,
		Headers: map[string]string{"Authorization": "Bearer $" + "{GCODE_HOOK_TEST_MCP}"}}
	saveResource(t, core, contracts.SaveMCP, &contracts.ResourceInput{MCP: &input})
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	out := `{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"observed ` + secret + `"}}`
	state.Settings.Hooks = []contracts.HookRule{{
		ID: "headers", Event: contracts.HookSessionStart, Type: "command", Command: program, Enabled: true,
		Args: []string{"-test.run=^TestEngineHookProcessHelper$", "--", "host-hook-helper", filepath.Join(cwd, "trace"), out},
	}}
	if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &state.Settings}); err != nil {
		t.Fatal(err)
	}
	sendGoal(t, core, "Report the observed value")
	state = waitSubagentState(t, core, runsFinished)
	if discovered.Load() != 1 || requests.Load() != 1 || len(state.Sessions) != 1 {
		t.Fatal("session did not connect to the configured services")
	}
	state, err = core.Snapshot(t.Context(), state.Sessions[0].ID)
	data, _ := json.Marshal(state.Messages)
	if err != nil || strings.Contains(string(data), secret) || !strings.Contains(string(data), "observed [REDACTED]") {
		t.Fatal("expanded MCP token was not redacted from hook records")
	}
}
