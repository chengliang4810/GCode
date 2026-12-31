package host

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestBuiltinSubagentExecutesAfterReopeningWithNoSavedProfiles(t *testing.T) {
	var parentCalls, childCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		isParent := false
		for _, raw := range body["tools"].([]any) {
			function := raw.(map[string]any)["function"].(map[string]any)
			if function["name"] == "subagent" {
				isParent = true
			}
		}
		if isParent {
			if parentCalls.Add(1) == 1 {
				schema, _ := json.Marshal(delegationSchema(t, body))
				messages, _ := json.Marshal(body["messages"])
				for _, id := range []string{"general-purpose", "Explore", "Plan"} {
					if strings.Contains(string(schema), id) || !strings.Contains(string(messages), id+": ") {
						t.Errorf("built-in %s must appear in the role listing and stay out of the tool schema", id)
					}
				}
				subagentCall(w, `{"agent":"Explore","task":"Report the evidence."}`)
				return
			}
			subagentText(w, model.Chat, "Parent received evidence.")
			return
		}
		childCalls.Add(1)
		if body["model"] != "parent-model" {
			t.Error("built-in did not inherit its parent model")
		}
		encoded, _ := json.Marshal(body)
		if !strings.Contains(string(encoded), "Read only.") || !strings.Contains(string(encoded), `"name":"shell"`) || strings.Contains(string(encoded), `"name":"subagent"`) {
			t.Error("Explore must use read-only instructions, with shell access and no nested delegation")
		}
		subagentText(w, model.Chat, "Built-in investigation complete.")
	}))
	defer server.Close()
	original, _ := subagentCore(t, server.URL, server.URL, model.Chat)
	state, _ := original.Snapshot(context.Background())
	state.Settings.Subagents = nil
	if err := original.UpdateSettings(context.Background(), contracts.UpdateSettings{Settings: &state.Settings}); err != nil {
		t.Fatal(err)
	}
	directory := original.storage.Directory()
	if err := original.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(storage.Options{Directory: directory})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openTestHost(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	startSubagentParent(t, core)
	state = waitSubagentState(t, core, func(snapshot contracts.Snapshot) bool {
		return len(snapshot.Runs) == 2 && runsFinished(snapshot)
	})
	if parentCalls.Load() != 2 || childCalls.Load() != 1 {
		t.Fatal("reopened host did not execute the built-in subagent and return its result")
	}
	for _, session := range state.Sessions {
		if session.SubagentType == "Explore" && session.ModelID != "parent/parent-model" {
			t.Fatal("built-in child session did not retain its actual inherited model")
		}
	}
}

func TestSubagentSettingsControlActualInstructionsToolsAndAvailability(t *testing.T) {
	var parentCalls, childCalls atomic.Int32
	parent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		encoded, _ := json.Marshal(body)
		if !strings.Contains(string(encoded), "PROJECT_ONLY_INSTRUCTIONS") {
			t.Error("ordinary parent lost its project instructions")
		}
		if parentCalls.Add(1) == 1 {
			schema := delegationSchema(t, body)
			if _, hasEnum := schema["properties"].(map[string]any)["agent"].(map[string]any)["enum"]; hasEnum || strings.Contains(string(encoded), "disabled-worker") || !strings.Contains(string(encoded), "worker: Read evidence") {
				t.Error("agent listing did not match active roles or modified the tool schema")
			}
			subagentCall(w, `{"agent":"worker","task":"Read evidence.txt"}`)
		} else {
			subagentText(w, model.Chat, "Reviewed child evidence.")
		}
	}))
	defer parent.Close()
	child := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := subagentRequest(t, r)
		encoded, _ := json.Marshal(body)
		if strings.Contains(string(encoded), "PROJECT_ONLY_INSTRUCTIONS") {
			t.Error("subagent ignored the project-instruction setting")
		}
		tools, _ := body["tools"].([]any)
		var names []string
		for _, raw := range tools {
			function := raw.(map[string]any)["function"].(map[string]any)
			names = append(names, function["name"].(string))
		}
		if !slices.Equal(names, []string{"read"}) {
			t.Errorf("subagent ignored its tool selection: %v", names)
		}
		if childCalls.Add(1) == 1 {
			subagentWireCall(w, model.Chat, "read", `{"path":"evidence.txt"}`)
		} else {
			if !strings.Contains(string(encoded), "ACTUAL FILE EVIDENCE") {
				t.Error("selected read tool did not execute")
			}
			subagentText(w, model.Chat, "Child verified evidence.")
		}
	}))
	defer child.Close()
	core, workspace := subagentCore(t, parent.URL, child.URL, model.Chat)
	if err := os.WriteFile(filepath.Join(workspace, "AGENTS.md"), []byte("PROJECT_ONLY_INSTRUCTIONS"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "evidence.txt"), []byte("ACTUAL FILE EVIDENCE"), 0600); err != nil {
		t.Fatal(err)
	}
	state, _ := core.Snapshot(context.Background())
	state.Settings.Subagents = []contracts.SubagentProfile{
		{ID: "disabled-worker", Name: "Disabled", Description: "Unavailable", Disabled: true},
		{
			ID: "worker", Name: "Worker", Description: "Read evidence", Tools: []string{"read"}, SkipProjectInstructions: true,
			Model: &contracts.ModelSelection{ModelID: "child/child-model", Reasoning: "Low"},
		},
	}
	if err := core.UpdateSettings(context.Background(), contracts.UpdateSettings{Settings: &state.Settings}); err != nil {
		t.Fatal(err)
	}
	startSubagentParent(t, core)
	waitSubagentState(t, core, runsFinished)
	if parentCalls.Load() != 2 || childCalls.Load() != 2 {
		t.Fatalf("unexpected execution: parent=%d child=%d", parentCalls.Load(), childCalls.Load())
	}
}

func TestFileSubagentProjectInstructions(t *testing.T) {
	for _, tc := range []struct {
		name, directory, field string
		omit                   bool
	}{
		{name: "Local agent skipping instructions", directory: ".gcode/agents", field: "skipProjectInstructions: true\n", omit: true},
		{name: "GCode project file", directory: ".gcode/agents", field: "skipProjectInstructions: false\n"},
		{name: "global default", directory: "agents"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const filePrompt = "FILE_AGENT_SYSTEM_PROMPT"
			var parentCalls, childCalls atomic.Int32
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body := subagentRequest(t, r)
				encoded, _ := json.Marshal(body["messages"])
				messages := string(encoded)
				isChild := strings.Contains(messages, filePrompt)
				wantInstructions := !isChild || !tc.omit
				for _, instruction := range []string{"GLOBAL_INSTRUCTION_MARKER", "PROJECT_INSTRUCTION_MARKER"} {
					if got := strings.Contains(messages, instruction); got != wantInstructions {
						t.Errorf("child=%v: instruction %q present=%v, want %v", isChild, instruction, got, wantInstructions)
					}
				}
				if isChild {
					childCalls.Add(1)
				} else if parentCalls.Add(1) == 1 {
					subagentCall(w, `{"agent":"file-reviewer","task":"Review the evidence"}`)
					return
				}
				subagentText(w, model.Chat, "Review done.")
			}))
			defer provider.Close()
			core, workspace := subagentCore(t, provider.URL, provider.URL, model.Chat)
			configRoot := core.storage.ConfigDirectory()
			writeAgentFile(t, configRoot, "AGENTS.md", "GLOBAL_INSTRUCTION_MARKER")
			writeAgentFile(t, workspace, "AGENTS.md", "PROJECT_INSTRUCTION_MARKER")
			root := workspace
			if tc.directory == "agents" {
				root = configRoot
			}
			writeAgentFile(t, root, tc.directory+"/file-reviewer.md",
				"---\nname: file-reviewer\ndescription: Review evidence\n"+tc.field+"---\n"+filePrompt)
			startSubagentParent(t, core)
			waitSubagentState(t, core, runsFinished)
			if parentCalls.Load() != 2 || childCalls.Load() != 1 {
				t.Fatalf("unexpected execution: parent=%d child=%d", parentCalls.Load(), childCalls.Load())
			}
		})
	}
}
