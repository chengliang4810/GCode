package host

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/tree"
	"gcode/internal/storage"
)

func checkCompactionPrefix(t *testing.T, protocol model.Protocol, before, after map[string]any) {
	t.Helper()
	for _, key := range []string{"tools", "system", "model", "prompt_cache_key", "thinking", "output_config", "reasoning", "reasoning_effort", "max_tokens", "max_completion_tokens", "max_output_tokens"} {
		if !reflect.DeepEqual(before[key], after[key]) {
			t.Errorf("compaction changed %s", key)
		}
	}
	if protocol == model.Messages {
		return
	}
	field := "messages"
	if protocol == model.Responses {
		field = "input"
	}
	if !reflect.DeepEqual(before[field].([]any)[0], after[field].([]any)[0]) {
		t.Error("compaction changed the system prefix")
	}
}

func sessionHeaderCheck(t *testing.T, protocol model.Protocol) func(*http.Request) {
	var mu sync.Mutex
	var first string
	return func(r *http.Request) {
		t.Helper()
		id := r.Header.Get("X-Session-Id")
		if protocol != model.Messages {
			if id != "" {
				t.Error("unexpected Messages session header")
			}
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if first == "" {
			first = id
		}
		if len(id) != 36 || id != first {
			t.Error("missing or changed Messages session header")
		}
	}
}

func TestCacheStableToolOutputAndManualSummaryAcrossProtocols(t *testing.T) {
	for _, protocol := range []model.Protocol{model.Chat, model.Responses, model.Messages} {
		t.Run(string(protocol), func(t *testing.T) {
			var mu sync.Mutex
			var bodies []map[string]any
			checkHeader := sessionHeaderCheck(t, protocol)
			core, workspace := goalTestCore(t, protocol, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				checkHeader(r)
				body := subagentRequest(t, r)
				mu.Lock()
				bodies = append(bodies, body)
				step := len(bodies)
				mu.Unlock()
				raw, _ := json.Marshal(body)
				if strings.Contains(string(raw), "Summarize this coding conversation") {
					goalResponse(w, protocol, "Preserved task summary.", nil, true)
					return
				}
				if step <= 2 {
					id := "first-read"
					if step == 2 {
						id = "second-read"
					}
					goalResponse(w, protocol, "", &model.Call{ID: id, Name: "read", Arguments: `{"path":"large.txt","limit":2000}`}, true)
					return
				}
				goalResponse(w, protocol, "Done.", nil, true)
			}))
			if err := os.WriteFile(filepath.Join(workspace, "large.txt"), []byte(strings.Repeat("important source data retained in full\n", 1800)), 0600); err != nil {
				t.Fatal(err)
			}
			sendGoal(t, core, "Read the same large file twice")
			state := waitSubagentState(t, core, runsFinished)
			session := state.Sessions[0]
			release := pinSessionView(t, core, session.ID)
			defer release()
			core.mu.Lock()
			history := model.CloneMessages(core.journal.Transcripts[session.ID].Context)
			prompt := model.ClonePrompt(core.journal.Transcripts[session.ID].Prompt)
			core.mu.Unlock()
			var outputs []model.Message
			for _, message := range history {
				if message.Role == "tool" {
					outputs = append(outputs, message)
				}
			}
			if len(outputs) != 2 || outputs[0].OutputFile == "" || outputs[1].ContentHash != "" ||
				!strings.Contains(outputs[1].Text, "first-read") {
				t.Fatalf("tool results were not frozen/deduplicated: %+v", outputs)
			}
			if content, err := os.ReadFile(outputs[0].OutputFile); err != nil || !strings.Contains(string(content), "important source data") || len(content) <= len(outputs[0].Text) {
				t.Fatal("complete tool result is not readable")
			}
			if prompt.System == "" || len(prompt.Tools) == 0 {
				t.Fatal("manual compaction has no durable request prefix")
			}
			if err := core.SendMessage(t.Context(), contracts.SendMessage{SessionID: session.ID, Text: "/compact"}); err != nil {
				t.Fatal(err)
			}
			after := waitSubagentState(t, core, runsFinished, session.ID)
			if after.ContextUsage[session.ID].Tokens != nil {
				t.Fatal("context still reports the pre-compaction input count")
			}
			mu.Lock()
			defer mu.Unlock()
			if len(bodies) != 4 {
				t.Fatalf("unexpected model calls: %d", len(bodies))
			}
			before, summary := bodies[2], bodies[3]
			for i, body := range bodies {
				key, ok := body["prompt_cache_key"].(string)
				if ok != (protocol == model.Responses) || (ok && (len(key) != 64 || key != before["prompt_cache_key"] || strings.Contains(key, session.ID))) {
					t.Fatalf("request %d used the wrong cache key for %s", i, protocol)
				}
			}
			checkCompactionPrefix(t, protocol, before, summary)
		})
	}
}

func TestCacheRootSurvivesNestedForksAndRestart(t *testing.T) {
	for _, protocol := range []model.Protocol{model.Responses, model.Messages} {
		t.Run(string(protocol), func(t *testing.T) {
			checkCacheRootRestart(t, protocol)
		})
	}
}

func checkCacheRootRestart(t *testing.T, protocol model.Protocol) {
	t.Helper()
	var mu sync.Mutex
	var keys []string
	core, workspace := goalTestCore(t, protocol, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		key, _ := body["prompt_cache_key"].(string)
		if protocol == model.Messages {
			key = r.Header.Get("X-Session-Id")
		}
		mu.Lock()
		raw, _ := json.Marshal(body)
		if strings.Contains(string(raw), "original-project-rule") != (len(keys) < 4) || strings.Contains(string(raw), "replacement-project-rule") != (len(keys) > 0) {
			t.Errorf("request %d used the wrong project instructions after fork or restart", len(keys))
		}
		keys = append(keys, key)
		mu.Unlock()
		goalResponse(w, protocol, "Done.", nil, true)
	}))
	writeResourceFile(t, workspace, "AGENTS.md", "original-project-rule")
	sendGoal(t, core, "Original conversation")
	original := waitSubagentState(t, core, runsFinished).Sessions[0]
	child, err := core.fork(t.Context(), tree.Fork{SessionID: original.ID, RequestID: "branch", Title: "Branch"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	nested, err := core.fork(t.Context(), tree.Fork{SessionID: child, RequestID: "nested", Title: "Nested side chat", SideChat: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := core.storage.Directory()
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	writeResourceFile(t, workspace, "AGENTS.md", "replacement-project-rule")
	store, err := storage.Open(storage.Options{Directory: dir})
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := openTestHost(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	for _, id := range []string{nested, child, original.ID} {
		if err := reopened.SendMessage(t.Context(), contracts.SendMessage{SessionID: id, Text: "Continue here", ModelID: "goal/model"}); err != nil {
			t.Fatal(err)
		}
		waitSubagentState(t, reopened, runsFinished, id)
	}
	sendGoal(t, reopened, "Unrelated conversation")
	waitSubagentState(t, reopened, runsFinished)
	mu.Lock()
	defer mu.Unlock()
	if len(keys) != 5 || keys[0] == "" || keys[0] != keys[1] || keys[0] != keys[2] || keys[0] != keys[3] || keys[4] == "" || keys[4] == keys[0] {
		t.Fatalf("expected four related requests and one independent request, got keys %v", keys)
	}
}

func TestCacheRootSharedWithSubagentOnSameProvider(t *testing.T) {
	for _, protocol := range []model.Protocol{model.Responses, model.Messages} {
		t.Run(string(protocol), func(t *testing.T) {
			checkSubagentCacheRoot(t, protocol)
		})
	}
}

func checkSubagentCacheRoot(t *testing.T, protocol model.Protocol) {
	t.Helper()
	var mu sync.Mutex
	var keys []string
	core, _ := goalTestCore(t, protocol, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		key, _ := body["prompt_cache_key"].(string)
		if protocol == model.Messages {
			key = r.Header.Get("X-Session-Id")
		}
		mu.Lock()
		keys = append(keys, key)
		step := len(keys)
		mu.Unlock()
		switch step {
		case 1:
			goalResponse(w, protocol, "", &model.Call{ID: "delegate", Name: "subagent", Arguments: `{"agent":"Explore","task":"Check the project."}`}, true)
		case 2:
			goalResponse(w, protocol, "Child result.", nil, true)
		default:
			input, _ := json.Marshal(body)
			if !strings.Contains(string(input), "Child result.") {
				t.Error("parent did not receive child result")
			}
			goalResponse(w, protocol, "Parent done.", nil, true)
		}
	}))
	sendGoal(t, core, "Delegate the check")
	waitSubagentState(t, core, runsFinished)
	mu.Lock()
	defer mu.Unlock()
	if len(keys) != 3 || keys[0] == "" || keys[0] != keys[1] || keys[0] != keys[2] {
		t.Fatalf("child did not inherit the parent cache key: %v", keys)
	}
}
