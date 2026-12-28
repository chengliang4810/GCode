package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestToolResultOffloadIsDurableAndDedupUsesOnlyCurrentContext(t *testing.T) {
	text := "HEAD\n" + strings.Repeat("完整日志\n", 8000) + "\nTAIL"
	path := filepath.Join(t.TempDir(), "full.txt")
	stores := 0
	store := func(_ context.Context, content string) (string, error) {
		stores++
		return path, os.WriteFile(path, []byte(content), 0600)
	}
	call := model.Call{ID: "first", Name: "read"}
	first, err := prepareToolResult(t.Context(), store, nil, call, model.Message{Role: "tool", CallID: call.ID, Text: text})
	if err != nil || first.OutputFile != path || len(first.Text) >= len(text) || !strings.Contains(first.Text, "HEAD") || !strings.Contains(first.Text, "TAIL") {
		t.Fatalf("output was lost or not bounded: err=%v message=%+v", err, first)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != text {
		t.Fatal("full output is not readable")
	}
	data, _ := json.Marshal([]model.Message{first})
	var restored []model.Message
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	second, err := prepareToolResult(t.Context(), store, restored, model.Call{ID: "second", Name: "read"}, model.Message{Role: "tool", CallID: "second", Text: text})
	if err != nil || stores != 1 || second.ContentHash != "" || !strings.Contains(second.Text, "first") {
		t.Fatalf("resumed context was not deduplicated: %v %+v stores=%d", err, second, stores)
	}
	// A stub alone does not prove the original output is still visible.
	third, err := prepareToolResult(t.Context(), store, []model.Message{second}, model.Call{Name: "read"}, model.Message{Role: "tool", Text: text})
	if err != nil || stores != 2 || third.OutputFile != path {
		t.Fatal("compaction caused a dangling content reference")
	}
}

func TestToolImagesDeduplicateWithoutChangingOldMessages(t *testing.T) {
	image := model.Image{MIME: "image/png", Data: "identical bytes", Width: 10, Height: 20}
	history := []model.Message{{Role: "tool", CallID: "original", Images: []model.Image{image}}}
	message := model.Message{Role: "tool", CallID: "new", Images: []model.Image{image}}
	got, err := prepareToolResult(t.Context(), nil, history, model.Call{Name: "read"}, message)
	if err != nil || len(got.Images) != 0 || !strings.Contains(got.Text, "original") || len(message.Images) != 1 || history[0].Images[0] != image {
		t.Fatalf("image dedup modified a cached prefix: %+v %v", got, err)
	}
	again, err := prepareToolResult(t.Context(), nil, nil, model.Call{Name: "read"}, message)
	if err != nil || len(again.Images) != 1 {
		t.Fatal("image stayed suppressed after leaving context")
	}
}

func TestHookReplacementDoesNotExposeOriginalOutputFile(t *testing.T) {
	output := model.ToolOutput{Text: "original", OutputFile: "/private/raw.txt",
		Data: map[string]any{"stdout": "original", "stderr": "", "interrupted": false}}
	got := applyHookToolOutput("shell", output, json.RawMessage(`{"stdout":"redacted","stderr":"","interrupted":false}`))
	if got.OutputFile != "" || got.Text != "redacted" {
		t.Fatal("post-tool hook replacement exposed the original stream")
	}
}

func TestToolOutputStorageAndHookContext(t *testing.T) {
	for _, failure := range []bool{false, true} {
		t.Run(fmt.Sprintf("storage failure=%t", failure), func(t *testing.T) {
			path := t.TempDir()
			if !failure {
				path = filepath.Join(path, "output.txt")
			}
			page := strings.Repeat("log line\n", 15000) + "last line"
			instruction := strings.Repeat("preserve this instruction\n", 100)
			contextText := "\n<system-reminder>\n" + instruction + "\n</system-reminder>"
			var calls, gets atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/page" {
					gets.Add(1)
					w.Header().Set("Content-Type", "text/plain")
					fmt.Fprint(w, page)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if calls.Add(1) == 1 {
					fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"effect","function":{"name":"web_fetch","arguments":"{\"url\":\"http://%s/page\"}"}}]},"finish_reason":"tool_calls"}]}

data: [DONE]

`, r.Host)
					return
				}
				var req struct {
					Messages []struct{ Role, Content string }
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
					t.Errorf("cannot decode tool request: %v", err)
				} else if last := req.Messages[len(req.Messages)-1]; last.Role != "tool" || !strings.HasSuffix(last.Content, contextText) || strings.Count(last.Content, contextText) != 1 {
					t.Error("missing or duplicated lifecycle context in the model request")
				}
				fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"done"},"finish_reason":"stop"}]}

data: [DONE]

`)
			}))
			defer server.Close()
			p := model.Provider{ID: "p", Name: "P", Protocol: model.Chat, BaseURL: server.URL, Models: []model.Model{{ID: "m"}}}
			gateway, err := model.NewClient().Bind(p, p.Models[0])
			if err != nil {
				t.Fatal(err)
			}
			var recorded []model.Message
			err = Run(t.Context(), Options{
				Model: gateway, Tools: testTools(t), Request: model.Request{History: []model.Message{{Role: "user", Text: "fetch the page"}}},
				Hook: func(_ context.Context, input HookInput) (HookResult, error) {
					if input.Event == contracts.HookPostToolUse {
						return HookResult{Context: instruction}, nil
					}
					return HookResult{}, nil
				},
				StoreToolOutput: func(_ context.Context, text string) (string, error) {
					return path, os.WriteFile(path, []byte(text), 0600)
				},
				Record: func(message model.Message) error { recorded = append(recorded, message); return nil },
				Emit:   func(Event) error { return nil },
			})
			if gets.Load() != 1 || len(recorded) < 2 || recorded[1].Role != "tool" || recorded[1].IsError {
				t.Fatalf("effect not recorded exactly once: %v, reads=%d, messages=%d", err, gets.Load(), len(recorded))
			}
			want := server.URL + "/page\n\n" + page
			got := recorded[1]
			if failure {
				var pathErr *os.PathError
				if !errors.As(err, &pathErr) || calls.Load() != 1 || len(recorded) != 2 || got.Text != want+contextText || got.OutputFile != "" {
					t.Fatalf("storage failure replayed or lost the effect: %v, requests=%d, messages=%d", err, calls.Load(), len(recorded))
				}
				return
			}
			if err != nil || calls.Load() != 2 || len(recorded) != 3 || got.OutputFile != path || len(got.Text) >= len(want) {
				t.Fatalf("bounded result did not reach the model: %v, requests=%d, messages=%d, path=%q", err, calls.Load(), len(recorded), got.OutputFile)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != want {
				t.Fatalf("page lost before offload: %v, size=%d", err, len(data))
			}
		})
	}
}

func TestPrepareOutputLineAndByteLimits(t *testing.T) {
	fullLine := strings.Repeat("字", maxToolBytes/3) + strings.Repeat("x", maxToolBytes%3)
	fullPage := strings.Repeat("123\n", maxToolLines)
	for _, test := range []struct {
		name, text string
		large      bool
	}{
		{"exact bytes", fullLine, false},
		{"one more byte", fullLine + "!", true},
		{"crossing multibyte character", strings.Repeat("中", maxToolBytes/3+1), true},
		{"exact lines", fullPage, false},
		{"one more line", fullPage + "!", true},
		{"one more blank", fullPage + "\n", true},
		{"large lines", strings.Repeat("字", maxToolBytes) + "\n" + strings.Repeat("字", maxToolBytes), true},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "full.txt")
			output, err := PrepareOutput(t.Context(), func(_ context.Context, text string) (string, error) {
				return path, os.WriteFile(path, []byte(text), 0600)
			}, model.Message{Text: test.text})
			if err != nil || (output.OutputFile != "") != test.large {
				t.Fatalf("wrong offload: %v, path=%q", err, output.OutputFile)
			}
			if !test.large {
				if output.Text != test.text {
					t.Fatal("short result changed")
				}
				return
			}
			_, preview, ok := strings.Cut(output.Text, "\n\n")
			if !ok || len(preview) > maxToolBytes || !utf8.ValidString(preview) || strings.Count(strings.TrimSuffix(preview, "\n"), "\n") >= maxToolLines {
				t.Fatal("invalid preview")
			}
			if data, err := os.ReadFile(output.OutputFile); err != nil || string(data) != test.text {
				t.Fatalf("failed to preserve original text: %v", err)
			}
		})
	}
}
