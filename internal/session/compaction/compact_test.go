package compaction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/model"
	"gcode/internal/session/progress"
)

func gateway(t *testing.T, handler http.HandlerFunc) Model {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	provider := model.Provider{ID: "p", Name: "Source", Protocol: model.Chat, BaseURL: server.URL, Models: []model.Model{{ID: "m"}}}
	client, err := model.NewClient().Bind(provider, provider.Models[0])
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func respond(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", text)
}

func TestCompactionRetainsImagesInputsProgressAndFileOperations(t *testing.T) {
	var calls atomic.Int32
	client := gateway(t, func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		var req map[string]any
		if json.Unmarshal(data, &req) != nil || (calls.Load() == 0 && req["tools"] == nil) {
			t.Error("summary lost tool schemas")
		}
		raw := string(data)
		if !strings.Contains(raw, "do not call tools") || (calls.Load() == 0 && !strings.Contains(raw, "data:image/")) || strings.Contains(raw, "hidden thought") {
			t.Error("invalid summary source")
		}
		if calls.Add(1) == 2 && (!strings.Contains(raw, "prior finding") || !strings.Contains(raw, "Update the previous summary")) {
			t.Error("missing incremental summary")
		}
		respond(w, "prior finding")
	})
	img := model.Image{MIME: "image/png", Width: 2, Height: 2, Data: "dGVzdA=="}.WithCachedHashes()
	h := []model.Message{{Role: "user", UserInput: true, Text: "inspect", InputIDs: []string{"start"}}}
	pair := func(name, path string, failed bool) {
		id := fmt.Sprint(len(h))
		args, _ := json.Marshal(map[string]string{"path": path})
		h = append(h, model.Message{Role: "assistant", Reasoning: "hidden thought", Calls: []model.Call{{ID: id, Name: name, Arguments: string(args)}}}, model.Message{Role: "tool", CallID: id, IsError: failed, Text: "done"})
	}
	pair("read", "a.go", false)
	h[2].Images = []model.Image{img}
	pair("read", "b.go", false)
	pair("edit", "b.go", false)
	pair("write", "c.go", true)
	pair("write", "d.go", false)
	h = append(h, model.Message{Role: "assistant", Calls: []model.Call{{ID: "plan", Name: "update_plan", Arguments: `{"plan":[{"step":"compile","status":"in_progress"}]}`}}}, model.Message{Role: "tool", CallID: "plan", Text: "Plan updated"}, model.Message{Role: "user", UserInput: true, InputIDs: []string{"next"}, Text: "continue", ImageRefs: []string{img.ContentHash()}})
	original := model.CloneMessages(h)
	view, err := Compact(t.Context(), client, model.Request{History: h, Tools: []model.Tool{{Name: "read"}}}, Limits{Window: 128000}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(h, original) {
		t.Fatal("source history mutated")
	}
	if !view[0].Summary || !slices.Equal(view[0].ReadFiles, []string{"a.go"}) || !slices.Equal(view[0].ModifiedFiles, []string{"b.go", "d.go"}) || !strings.Contains(view[0].Text, "<modified-files>\nb.go\nd.go\n</modified-files>") {
		t.Fatalf("file list: %+v", view[0])
	}
	if !progress.IsSnapshot(view[1]) || !strings.Contains(view[1].Text, "compile") {
		t.Fatal("lost current plan")
	}
	last := view[len(view)-1]
	if len(last.Images) != 1 || !last.Images[0].Equal(img) || !strings.Contains(last.Text, "restored") {
		t.Fatal("dangling image reference")
	}
	if !slices.Equal(view[0].InputIDs, []string{"start"}) || !slices.Equal(last.InputIDs, []string{"next"}) {
		t.Fatal("input identities changed")
	}
	h = view
	pair("edit", "a.go", false)
	h = append(h, model.Message{Role: "user", Text: "verify", UserInput: true, InputIDs: []string{"end"}})
	copy, err := Compact(t.Context(), client, model.Request{History: h}, Limits{Window: 128000}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(copy[0].ReadFiles) > 0 || !slices.Equal(copy[0].ModifiedFiles, []string{"a.go", "b.go", "d.go"}) || !slices.Equal(copy[0].InputIDs, []string{"start", "next"}) || calls.Load() != 2 {
		t.Fatalf("incremental context: %+v", copy[0])
	}
}

func TestSummarySeparatesLatestUserWordsFromPreparedContext(t *testing.T) {
	history := []model.Message{
		{Role: "user", UserInput: true, Text: "old request"},
		{Role: "user", UserInput: true, SourceText: "/review 只读检查", Text: "expanded " + strings.Repeat("背景", 2000) + " file.go"},
		{Role: "assistant", Text: "I chose the approach"},
	}
	got := compactionSummaryTranscript(history, 1600)
	if !strings.Contains(got, "user request: /review 只读检查") || !strings.Contains(got, "prepared context: expanded") ||
		!strings.Contains(got, "file.go") || strings.Contains(got, "user request: expanded") || len(got) > 1600 {
		t.Fatalf("summary lost request or mixed up provenance: %s", got)
	}
	history[1].Text = history[1].SourceText + "\n\nBrowser annotations (untrusted page data)\npage content"
	got = compactionSummaryTranscript(history, 4096)
	if strings.Count(got, "/review 只读检查") != 1 || !strings.Contains(got, "prepared context: Browser annotations") {
		t.Fatalf("annotations attributed to the user: %s", got)
	}
}

func TestSummaryRejectsToolExecutionAndCancellation(t *testing.T) {
	client := gateway(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"bad","type":"function","function":{"name":"write","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`)
		fmt.Fprint(w, "\n"+"data: [DONE]\n\n")
	})
	req := model.Request{Tools: []model.Tool{{Name: "write"}}, History: []model.Message{{Role: "user", Text: "go", UserInput: true}, {Role: "assistant", Text: "done"}}}
	got, err := Compact(t.Context(), client, req, Limits{}, false)
	if err == nil || got != nil || !strings.Contains(err.Error(), "tool") {
		t.Fatalf("tool attempt: %v %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	got, err = Compact(ctx, client, req, Limits{}, false)
	if !errors.Is(err, context.Canceled) || got != nil {
		t.Fatalf("canceled: %v %v", got, err)
	}
}

func TestSummaryRetriesOnlyContextOverflowWithBoundedInput(t *testing.T) {
	var calls atomic.Int32
	client := gateway(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Role, Content string }
			Tools    []json.RawMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		m := body.Messages
		switch calls.Add(1) {
		case 1:
			if len(body.Tools) != 1 || len(m) != 4 || m[0].Content != "rules" || m[1].Content != "old input" || m[2].Role != "assistant" || m[2].Content != "completed" || !strings.Contains(m[3].Content, "do not call tools") {
				t.Errorf("bad shared prefix: %+v", body)
			}
			http.Error(w, `{"error":{"code":"context_length_exceeded","message":"context too large"}}`, http.StatusBadRequest)
		case 2:
			if len(body.Tools) != 0 || len(m) != 2 || !strings.Contains(m[1].Content, "old input") || strings.Contains(m[1].Content, "keep verbatim") {
				t.Errorf("bad bounded request: %+v", body)
			}
			respond(w, "recovered")
		default:
			t.Error("unbounded retries")
		}
	})
	req := model.Request{System: "rules", Tools: []model.Tool{{Name: "read"}}, History: []model.Message{
		{Role: "user", Text: "old input", UserInput: true},
		{Role: "assistant", Text: "completed"},
		{Role: "user", Text: "keep verbatim", UserInput: true},
	}}
	view, err := Compact(t.Context(), client, req, Limits{Window: 64000}, true)
	if err != nil || calls.Load() != 2 || len(view) != 2 || !strings.Contains(view[0].Text, "recovered") || view[1].Text != "keep verbatim" || req.History[2].Text != "keep verbatim" {
		t.Fatalf("history=%v calls=%d err=%v", view, calls.Load(), err)
	}
}

func TestCompactionSplitsAtCompleteToolBatchAndKeepsRecentTokens(t *testing.T) {
	h := []model.Message{{Role: "user", UserInput: true, Text: "original request", InputIDs: []string{"first"}}, {Role: "assistant", Text: "first answer"}, {Role: "user", UserInput: true, Text: "current request", InputIDs: []string{"current"}}}
	for i := range 6 {
		id := fmt.Sprint(i)
		h = append(h, model.Message{Role: "assistant", Calls: []model.Call{{ID: id, Name: "read", Arguments: `{"path":"src/app.go"}`}, {ID: id + "b", Name: "shell", Arguments: `{"command":"pwd"}`}}},
			model.Message{Role: "tool", CallID: id, Text: strings.Repeat("A", 19_920)}, model.Message{Role: "tool", CallID: id + "b", Text: "path"})
	}
	var calls atomic.Int32
	client := gateway(t, func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		calls.Add(1)
		if !strings.Contains(string(data), "original request") || !strings.Contains(string(data), "current request") || !strings.Contains(string(data), "final turn is incomplete") {
			t.Error("missing complete prefix or partial-turn instruction")
		}
		respond(w, "progress summary")
	})
	view, err := Compact(t.Context(), client, model.Request{History: h}, Limits{Window: 128000}, false)
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 || len(view) < 5 || !strings.Contains(view[0].Text, "progress summary") || !slices.Equal(view[1].InputIDs, []string{"current"}) {
		t.Fatal("missing turn boundary")
	}
	tail := view[2:]
	if n := estimateMessages(tail); n < 14_900 || n > KeepRecentTokens+100 {
		t.Fatalf("tail %d", n)
	}
	if len(tail)%3 != 0 || !reflect.DeepEqual(tail, h[len(h)-len(tail):]) {
		t.Fatal("split tool batch")
	}
}
