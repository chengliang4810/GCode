package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestGoalCommandAttachmentsReturnError(t *testing.T) {
	for _, text := range []string{"/goal Inspect the project", "Inspect the project [Goal](gcode://command/goal)"} {
		t.Run(text, func(t *testing.T) {
			core := &Engine{}
			handled, err := core.goalTextLocked(contracts.SendRequest{
				Text: text, Attachments: []contracts.Attachment{{}},
			}, nil)
			if !handled || err == nil || !strings.Contains(err.Error(), "attachments") {
				t.Fatalf("goal silently fell through: handled=%v err=%v", handled, err)
			}
		})
	}
}

func TestGoalSelectedCommandPosition(t *testing.T) {
	for _, tc := range []struct {
		name, text, objective string
	}{
		{"leading", "[Goal](gcode://command/goal) Inspect the project", "Inspect the project"},
		{"middle", "Inspect [Goal](gcode://command/goal) the project", "Inspect  the project"},
		{"trailing", "使用子Agent排查项目中的问题 [Goal](gcode://command/goal)", "使用子Agent排查项目中的问题"},
		{"ordinary mention", "Explain /goal syntax", ""},
		{"ordinary trailing", "Inspect the project /goal", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.objective != "" && calls.Add(1) == 1 {
					goalResponse(w, model.Chat, "", &model.Call{ID: "finish", Name: "update_goal", Arguments: `{"status":"complete"}`}, true)
					return
				}
				goalResponse(w, model.Chat, "Checked the project", nil, true)
			}))
			sendGoal(t, core, tc.text)
			summary, err := core.Snapshot(t.Context())
			if err != nil || len(summary.Sessions) != 1 {
				t.Fatalf("session missing: %+v, %v", summary.Sessions, err)
			}
			state := waitSubagentState(t, core, runsFinished, summary.Sessions[0].ID)
			goal := state.Sessions[0].Goal
			if tc.objective == "" {
				if goal != nil {
					t.Fatalf("ordinary text created a goal: %+v", goal)
				}
				return
			}
			if goal == nil || goal.Objective != tc.objective || goal.Status != contracts.GoalComplete {
				t.Fatalf("selected goal was not executed: %+v", goal)
			}
			messages := state.Messages[summary.Sessions[0].ID]
			if len(messages) == 0 || messages[0].Blocks[0].Text != tc.text {
				t.Fatal("goal recognition changed the displayed user input")
			}
		})
	}
}

func goalTestCore(t *testing.T, protocol model.Protocol, handler http.Handler) (*Engine, string) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionFixture(t, Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	if err = core.Execute(context.Background(), contracts.Command{
		Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: model.Provider{
			ID: "goal", Name: "Local provider", Protocol: protocol, BaseURL: server.URL,
			Models: []model.Model{{ID: "model"}},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	workspace := t.TempDir()
	if err = core.Execute(context.Background(), contracts.Command{
		Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: workspace},
	}); err != nil {
		t.Fatal(err)
	}
	return core, workspace
}

func sendGoal(t *testing.T, core *Engine, text string) {
	t.Helper()
	state, _ := core.Snapshot(context.Background())
	if err := core.Execute(context.Background(), contracts.Command{
		Kind: "message.send", Send: &contracts.SendRequest{
			Text: text, ModelID: "goal/model", ProjectID: state.Projects[0].ID,
		},
	}); err != nil {
		t.Fatal(err)
	}
}

func goalResponse(
	w http.ResponseWriter,
	protocol model.Protocol,
	text string,
	call *model.Call,
	known bool,
) {
	w.Header().Set("Content-Type", "text/event-stream")
	switch protocol {
	case model.Chat:
		delta, stop := map[string]any{"content": text}, "stop"
		if call != nil {
			delta, stop = map[string]any{"tool_calls": []any{map[string]any{
				"index": 0, "id": call.ID, "function": map[string]any{"name": call.Name, "arguments": call.Arguments},
			}}}, "tool_calls"
		}
		event := map[string]any{"choices": []any{map[string]any{"delta": delta, "finish_reason": stop}}}
		if known {
			event["usage"] = map[string]any{"prompt_tokens": 5, "completion_tokens": 3}
		}
		sendSSE(w, event)
		fmt.Fprint(w, "data: [DONE]\n\n")
	case model.Responses:
		output := []any{}
		if call != nil {
			output = append(output, map[string]any{
				"type": "function_call", "call_id": call.ID, "name": call.Name, "arguments": call.Arguments,
			})
		} else {
			sendSSE(w, map[string]any{"type": "response.output_text.delta", "delta": text})
		}
		response := map[string]any{"status": "completed", "output": output}
		if known {
			response["usage"] = map[string]any{"input_tokens": 5, "output_tokens": 3}
		}
		sendSSE(w, map[string]any{"type": "response.completed", "response": response})
	case model.Messages:
		message := map[string]any{}
		if known {
			message["usage"] = map[string]any{"input_tokens": 5}
		}
		sendSSE(w, map[string]any{"type": "message_start", "message": message})
		stop := "end_turn"
		if call != nil {
			var input any
			_ = json.Unmarshal([]byte(call.Arguments), &input)
			sendSSE(w, map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{
				"type": "tool_use", "id": call.ID, "name": call.Name, "input": input,
			}})
			stop = "tool_use"
		} else {
			sendSSE(w, map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": text}})
		}
		event := map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": stop}}
		if known {
			event["usage"] = map[string]any{"output_tokens": 3}
		}
		sendSSE(w, event)
		sendSSE(w, map[string]any{"type": "message_stop"})
	}
}
