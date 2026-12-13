package engine

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestPromptAssistanceAcrossProtocols(t *testing.T) {
	for _, protocol := range []model.Protocol{model.Chat, model.Responses, model.Messages} {
		t.Run(string(protocol), func(t *testing.T) {
			var failed, predicted, rewritten atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body := subagentRequest(t, r)
				raw, _ := json.Marshal(body)
				switch {
				case strings.Contains(string(raw), suggestionTool):
					limit := map[model.Protocol]string{model.Chat: "max_completion_tokens", model.Responses: "max_output_tokens", model.Messages: "max_tokens"}[protocol]
					if body[limit] != float64(800) || !strings.Contains(string(raw), "original task") {
						t.Errorf("prediction has wrong history or token cap: %s", raw)
					}
					if body["model"] == "selected/model" {
						failed.Add(1)
						http.Error(w, "unavailable", http.StatusServiceUnavailable)
						return
					}
					predicted.Add(1)
					goalResponse(w, protocol, "", &model.Call{ID: "pick", Name: suggestionTool, Arguments: `{"suggestions":["下一步"," 下一步 ",17,"Run checks","","Show results","Other"]}`}, true)
				case strings.Contains(string(raw), "Rewrite the draft"):
					rewritten.Add(1)
					definitions, _ := body["tools"].([]any)
					if body["temperature"] != 0.4 || !strings.Contains(string(raw), "keep it short") || len(definitions) > 0 {
						t.Errorf("unexpected rewrite request %s", raw)
					}
					goalResponse(w, protocol, "“Clearer draft”", nil, true)
				default:
					goalResponse(w, protocol, "Normal reply", nil, true)
				}
			}))
			t.Cleanup(server.Close)
			core := modelCheckCore(t, protocol, server.URL)
			summary, _ := core.Snapshot(t.Context())
			settings := summary.Settings
			settings.General.PromptPrediction = true
			settings.General.PredictionModel = contracts.ModelSelection{ModelID: "checks/selected/model"}
			if err := core.Execute(t.Context(), contracts.Command{Kind: "settings.update", Settings: &settings}); err != nil {
				t.Fatal(err)
			}
			input := contracts.PromptAssistanceRequest{Kind: contracts.OptimizeDraft, Model: contracts.ModelSelection{ModelID: "checks/unselected"}, Draft: "draft", Guidance: "keep it short"}
			var progress []string
			result, err := core.AssistPrompt(t.Context(), input, func(text string) error { progress = append(progress, text); return nil })
			if err != nil || result.Text != "Clearer draft" || len(progress) == 0 {
				t.Fatalf("rewrite=%+v, progress=%v, err=%v", result, progress, err)
			}
			summary, _ = core.Snapshot(t.Context())
			if len(summary.Sessions) != 0 {
				t.Fatal("optimizing an unsent draft created a session")
			}
			project := createNamingProject(t, core)
			if err := core.Execute(t.Context(), contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{ProjectID: project.ID, ModelID: "checks/unselected", Text: "original task"}}); err != nil {
				t.Fatal(err)
			}
			summary, _ = core.Snapshot(t.Context())
			id := summary.Sessions[0].ID
			state := waitSubagentState(t, core, runsFinished, id)
			in := contracts.PromptAssistanceRequest{Kind: contracts.PredictNextPrompt, SessionID: id, TurnID: state.Runs[len(state.Runs)-1].ID}
			for range 2 {
				choices, err := core.AssistPrompt(t.Context(), in, nil)
				if err != nil || !slices.Equal(choices.Suggestions, []string{"下一步", "Run checks", "Show results"}) {
					t.Fatalf("suggestions: %+v, %v", choices, err)
				}
			}
			settings = currentSettings(t, core)
			settings.General.PromptPrediction = false
			if err := core.Execute(t.Context(), contracts.Command{Kind: "settings.update", Settings: &settings}); err != nil {
				t.Fatal(err)
			}
			if off, err := core.AssistPrompt(t.Context(), in, nil); err != nil || len(off.Suggestions) != 0 {
				t.Fatalf("disabled: %+v, %v", off, err)
			}
			settings = currentSettings(t, core)
			settings.General.PromptPrediction = true
			if err := core.Execute(t.Context(), contracts.Command{Kind: "settings.update", Settings: &settings}); err != nil {
				t.Fatal(err)
			}
			in.TurnID = "old turn"
			if stale, err := core.AssistPrompt(t.Context(), in, nil); err != nil || len(stale.Suggestions) != 0 {
				t.Fatalf("stale: %+v, %v", stale, err)
			}
			if failed.Load() != 1 || predicted.Load() != 2 || rewritten.Load() != 1 {
				t.Fatalf("requests sent, failed=%d predicted=%d rewritten=%d", failed.Load(), predicted.Load(), rewritten.Load())
			}
		})
	}
}

func TestPromptAssistanceExcerptsAndReferences(t *testing.T) {
	var history []contracts.Message
	for _, text := range []string{"too old", "one", "two", "three"} {
		history = append(history, contracts.Message{Role: "user", Blocks: []contracts.Block{{Kind: "text", Text: text}, {Kind: "tool", Text: "private tool data"}}}, contracts.Message{Role: "assistant", Blocks: []contracts.Block{{Kind: "reasoning", Text: "private reasoning"}, {Kind: "text", Text: strings.Repeat("中", 1600) + "末尾"}}})
	}
	next, rewrite := predictionExcerpt(history), contracts.RewriteConversation(history)
	for _, s := range []string{next, rewrite} {
		if strings.Contains(s, "private") || strings.Contains(s, "too old") || len([]rune(s)) > 4000 || !strings.Contains(s, "three") {
			t.Fatalf("invalid excerpt, chars=%d", len([]rune(s)))
		}
	}
	if !strings.Contains(rewrite, "末尾") || !strings.Contains(rewrite, "…") {
		t.Fatal("long text lost its ending")
	}
	ref := contracts.PromptReference{Kind: "skill", ID: "review", Label: "Review"}.Markdown()
	if !samePromptReferences("review "+ref, ref+" please") || samePromptReferences(ref, "review") || samePromptReferences(ref, ref+ref) {
		t.Fatal("rewrites must preserve reference identity and multiplicity")
	}
	got := readSuggestions(model.Message{Text: "\x60\x60\x60json\n[\"one\",\"two\"]\n\x60\x60\x60"})
	if !slices.Equal(got, []string{"one", "two"}) {
		t.Fatalf("visible JSON list: %v", got)
	}
	if out := readSuggestions(model.Message{Text: "Here is some unrelated text", Reasoning: "[\"private\"]"}); len(out) != 0 {
		t.Fatalf("unexpected suggestions: %v", out)
	}
}

func TestPromptPredictionUsesLowestEffortAndThreeAvailableModels(t *testing.T) {
	p := modelCheckConfig(model.Chat, "http://127.0.0.1:1")
	p.Models = []model.Model{
		{ID: "disabled", Disabled: true},
		{ID: "another"},
		{ID: "current", ReasoningLevels: []string{"high", "low"}},
		{ID: "preferred", ReasoningLevels: []string{"none", "max"}},
		{ID: "fourth"},
	}
	core := &Engine{providers: []model.Provider{p}}
	s := contracts.Session{ModelID: "checks/current", ReasoningLevel: "high"}
	preferred := contracts.ModelSelection{ModelID: "checks/preferred", Reasoning: "max"}
	candidates := core.predictionModelsLocked(s, preferred)
	var selections []contracts.ModelSelection
	for _, candidate := range candidates {
		selections = append(selections, candidate.run.selection)
	}
	want := []contracts.ModelSelection{preferred, {ModelID: "checks/current", Reasoning: "low"}, {ModelID: "checks/another"}}
	if !slices.Equal(selections, want) {
		t.Fatalf("prediction candidates = %+v, want %+v", selections, want)
	}
}
