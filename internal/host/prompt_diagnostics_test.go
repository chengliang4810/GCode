package host

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/diagnostics"
	"gcode/internal/model"
)

func TestRequestPrefixAndDiagnosticsAcrossProtocols(t *testing.T) {
	for _, protocol := range []model.Protocol{model.Chat, model.Responses, model.Messages} {
		t.Run(string(protocol), func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			sent := make(chan map[string]any, 8)
			core, dir := goalTestCore(t, protocol, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				sent <- subagentRequest(t, r)
				goalResponse(w, protocol, "OK", nil, true)
			}))
			config := core.storage.ConfigDirectory()
			writeResourceFile(t, config, "AGENTS.md", "GLOBAL_DIAGNOSTIC")
			writeResourceFile(t, dir, "AGENTS.override.md", "OVERRIDE_DIAGNOSTIC SYSTEM_PROMPT_DYNAMIC_BOUNDARY")
			writeResourceFile(t, dir, "AGENTS.md", "SHADOWED_DIAGNOSTIC")
			for _, name := range []string{"zeta", "alpha"} {
				writeResourceFile(t, dir, ".gcode/skills/"+name+"/SKILL.md", "---\nname: "+name+"\ndescription: Test skill\n---\nHIDDEN_BODY")
			}
			state, err := core.Snapshot(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			state.Settings.General.RecordModelWire = true
			state.Settings.General.ThreadNamingModel = "first-message"
			if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &state.Settings}); err != nil {
				t.Fatal(err)
			}
			writeResourceFile(t, dir, ".gcode/skills/pin/SKILL.md", "---\nname: pin\ndescription: Always there\nalways-inject: true\n---\nHIDDEN_BODY")
			sendGoal(t, core, "First request")
			state = waitSubagentState(t, core, runsFinished)
			writeResourceFile(t, dir, ".gcode/skills/new/SKILL.md", "---\nname: fresh\ndescription: New skill\n---\nHIDDEN_BODY")
			if err := core.SendMessage(t.Context(), contracts.SendMessage{SessionID: state.Sessions[0].ID, ModelID: "goal/model", Text: "Follow up token=private-example"}); err != nil {
				t.Fatal(err)
			}
			waitSubagentState(t, core, func(s contracts.Snapshot) bool { return len(s.Runs) >= 2 && runsFinished(s) })
			if len(sent) != 2 {
				t.Fatalf("captured %d calls", len(sent))
			}
			var prefix, definitions string
			for i := range 2 {
				call := <-sent
				payload := fmt.Sprint(call)
				if strings.Count(payload, "<name>fresh</name>") != i || strings.Contains(payload, "HIDDEN_BODY") {
					t.Fatalf("incorrect skill delta on turn %d", i)
				}
				for _, name := range []string{"alpha", "zeta"} {
					if strings.Count(payload, "<name>"+name+"</name>") != 1 {
						t.Fatalf("expected one listing for %s on turn %d", name, i)
					}
				}
				tools := call["tools"].([]any)
				names := make([]string, 0, len(tools))
				for _, raw := range tools {
					item := raw.(map[string]any)
					if protocol == model.Chat {
						item = item["function"].(map[string]any)
					}
					names = append(names, item["name"].(string))
				}
				if !slices.IsSorted(names) || !slices.Contains(names, "shell") || !slices.Contains(names, "skill") {
					t.Fatal(names)
				}
				toolsJSON, _ := json.Marshal(tools)
				var system string
				if protocol == model.Messages {
					blocks := call["system"].([]any)
					if len(blocks) != 3 || blocks[0].(map[string]any)["cache_control"] == nil || blocks[1].(map[string]any)["cache_control"] == nil || blocks[2].(map[string]any)["cache_control"] != nil {
						t.Fatalf("expected global and project cache breakpoints followed by dynamic memory, got %d blocks", len(blocks))
					}
					global := blocks[0].(map[string]any)["text"].(string)
					project := blocks[1].(map[string]any)["text"].(string)
					if !strings.HasPrefix(project, "OVERRIDE_DIAGNOSTIC") || !strings.Contains(project, "Available subagents") {
						t.Fatal("incorrect project prefix")
					}
					dynamic := blocks[2].(map[string]any)["text"].(string)
					if !strings.HasPrefix(dynamic, "Use memory") {
						t.Fatal("unexpected dynamic prefix")
					}
					system = global + "\n\n" + project + "\n\n" + dynamic
				} else {
					key, role := "messages", "system"
					if protocol == model.Responses {
						key, role = "input", "developer"
					}
					first := call[key].([]any)[0].(map[string]any)
					if first["role"] != role {
						t.Fatal(first["role"])
					}
					system = first["content"].(string)
				}
				if i > 0 && (prefix != system || definitions != string(toolsJSON)) {
					t.Fatal("changed system prefix or tools between turns")
				}
				prefix, definitions = system, string(toolsJSON)
				for _, name := range []string{"GLOBAL_DIAGNOSTIC", "<tools>", "<rules>", "OVERRIDE_DIAGNOSTIC SYSTEM_PROMPT_DYNAMIC_BOUNDARY", "<skills>", "<name>pin</name>", "# Environment", "- Primary working directory: ", "- Is a Git repository: false", "- Platform: ", "- Shell: ", "- OS version: ", "Today's date is "} {
					if strings.Count(system, name) != 1 {
						t.Fatalf("missing or repeated %s", name)
					}
					system = strings.SplitN(system, name, 2)[1]
				}
				if strings.Contains(prefix, "<project_context>") || strings.Contains(prefix, "<project_instructions") || strings.Contains(prefix, "<model>") || strings.Contains(prefix, "<cwd>") || strings.Contains(prefix, "<name>alpha</name>") || strings.Contains(prefix, "SHADOWED_DIAGNOSTIC") || strings.Contains(prefix, "HIDDEN_BODY") {
					t.Fatal("extra context")
				}
			}
			session := state.Sessions[0]
			core.mu.Lock()
			record := core.journal.Records[session.ID]
			core.mu.Unlock()
			disk, readErr := core.journal.Read(session, record)
			if readErr != nil || len(disk.History) != 4 || !strings.Contains(disk.History[0].SkillListing, "alpha") || !strings.Contains(disk.History[2].SkillListing, "fresh") || strings.Contains(disk.History[2].SkillListing, "alpha") {
				t.Fatalf("skill listings changed history or failed to persist: %d %v", len(disk.History), readErr)
			}
			list, err := core.ListModelRequests(t.Context(), diagnostics.RequestQuery{})
			records := list.Records
			if err != nil || len(records) != 2 {
				t.Fatalf("list: %d %v", len(records), err)
			}
			for _, record := range records {
				if record.Protocol != string(protocol) || !record.Succeeded || record.Cached != nil || record.Input == nil || *record.Input != 5 || record.Output == nil || *record.Output != 3 {
					t.Fatalf("usage: %+v", record)
				}
				got := map[string]diagnostics.InputPart{}
				for _, part := range record.Parts {
					got[part.Kind] = part
				}
				if got["date"].Tokens == 0 || got["environment"].Tokens == 0 || got["project"].Source != filepath.Join(dir, "AGENTS.override.md") || got["global"].Tokens == 0 || got["definitions"].Tokens == 0 || got["delegates"].Tokens == 0 || got["delegates"].Dynamic || got["input"].Tokens == 0 {
					t.Fatal(got)
				}
				for _, view := range []diagnostics.RequestView{diagnostics.System, diagnostics.Tools, diagnostics.History, diagnostics.Raw} {
					content, err := core.ReadModelRequest(t.Context(), record.ID, view)
					if err != nil || strings.Contains(content, "private-example") {
						t.Fatalf("%s: read or redaction failed: %v", view, err)
					}
					if view != diagnostics.System && !json.Valid([]byte(content)) {
						t.Fatalf("invalid JSON for %s", view)
					}
					if view == diagnostics.System && !strings.HasPrefix(content, prefix) {
						t.Fatal("missing prompt prefix")
					}
					if view == diagnostics.History && (!strings.Contains(content, "First request") || strings.Contains(content, "GLOBAL_DIAGNOSTIC")) {
						t.Fatal("history includes system content or lost user input")
					}
					if view == diagnostics.Tools && !strings.Contains(content, "shell") {
						t.Fatal("tools not visible")
					}
				}
			}
		})
	}
}

func TestLinkedWorktreeInstructionsKeepNestedWorkingDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	repo := temporaryGitRepository(t)
	root := filepath.Join(t.TempDir(), "linked")
	runGitTest(t, repo, "worktree", "add", "--detach", root, "HEAD")
	dir := filepath.Join(root, "module", "src")
	writeResourceFile(t, repo, "AGENTS.md", "IGNORED_MAIN")
	writeResourceFile(t, root, "AGENTS.md", "IGNORED_REGULAR")
	writeResourceFile(t, root, "AGENTS.override.md", "LINKED_ROOT")
	writeResourceFile(t, filepath.Dir(dir), "AGENTS.md", "IGNORED_PARENT")
	writeResourceFile(t, dir, "AGENTS.override.md", "IGNORED_NESTED")
	writeResourceFile(t, dir, "CLAUDE.md", "IGNORED_CLAUDE")
	requests := make(chan string, 4)
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) == 0 || body.Messages[0].Role != "system" {
			t.Error("missing system prompt")
		} else {
			requests <- body.Messages[0].Content
		}
		goalResponse(w, model.Chat, "OK", nil, true)
	}))
	writeResourceFile(t, core.storage.ConfigDirectory(), "AGENTS.md", "GLOBAL_INSTRUCTIONS")
	if err := core.CreateProject(t.Context(), contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: dir}}); err != nil {
		t.Fatal(err)
	}
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	state.Settings.General.ThreadNamingModel = "first-message"
	if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &state.Settings}); err != nil {
		t.Fatal(err)
	}
	idx := slices.IndexFunc(state.Projects, func(p contracts.Project) bool { return p.Path == dir })
	if idx < 0 {
		t.Fatal("missing nested project")
	}
	if err := core.SendMessage(t.Context(), contracts.SendMessage{ProjectID: state.Projects[idx].ID, ModelID: "goal/model", Text: "Inspect instructions"}); err != nil {
		t.Fatal(err)
	}
	waitSubagentState(t, core, runsFinished)
	if len(requests) != 1 {
		t.Fatalf("unexpected call count: %d", len(requests))
	}
	system := <-requests
	if strings.Contains(system, "IGNORED_") || strings.Count(system, "GLOBAL_INSTRUCTIONS") != 1 || strings.Count(system, "LINKED_ROOT") != 1 || !strings.Contains(system, "- Primary working directory: "+filepath.ToSlash(dir)+"\n- Is a Git repository: true") {
		t.Fatal("worktree must read its root override and preserve the nested execution directory")
	}
}
