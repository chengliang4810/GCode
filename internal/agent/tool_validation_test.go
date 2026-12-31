package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"gcode/internal/model"
)

func TestToolSchemaRequiresBooleanBackground(t *testing.T) {
	tools, taskSet := NewToolSet(t.Context(), RunToolOptions{})
	defer taskSet.Close()
	def := ownedTool(t, tools, "shell").Definition()
	for _, test := range []struct {
		name, args, wantError string
		background            bool
	}{
		{"boolean", `{"command":"task","description":"Run task","run_in_background":true}`, "", true},
		{"string true", `{"command":"task","description":"Run task","run_in_background":"true"}`, "expected boolean", false},
		{"string false", `{"command":"task","description":"Run task","run_in_background":"false"}`, "expected boolean", false},
		{"omitted", `{"command":"task","description":"Run task"}`, "", false},
		{"bad string", `{"command":"task","description":"Run task","run_in_background":"yes"}`, "expected boolean", false},
		{"null", `{"command":"task","description":"Run task","run_in_background":null}`, "expected boolean", false},
		{"number", `{"command":"task","description":"Run task","run_in_background":1}`, "expected boolean", false},
		{"wrong command", `{"command":5,"description":"Run task"}`, "command argument type is wrong", false},
		{"missing", `{}`, "required", false},
		{"unknown", `{"command":"task","description":"Run task","extra":true}`, "additionalProperties", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw, err := PrepareToolArguments(def, json.RawMessage(test.args))
			if test.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantError) {
					t.Fatalf("validation error=%v want %q", err, test.wantError)
				}
				return
			}
			var args struct {
				Background bool `json:"run_in_background"`
			}
			if err != nil || json.Unmarshal(raw, &args) != nil || args.Background != test.background {
				t.Fatalf("background flag: %s (%v)", raw, err)
			}
		})
	}
}

func TestToolSchemaRejectsHookRewrittenType(t *testing.T) {
	dir := t.TempDir()
	_, err := ExecuteHookedTool(t.Context(), writeTool{new(fileVersions)}, dir, json.RawMessage(`{"path":"result","content":"ok"}`),
		func(context.Context, HookInput) (HookResult, error) {
			return HookResult{UpdatedInput: json.RawMessage(`{"path":"result","content":false}`)}, nil
		}, "call")
	if err == nil || !strings.Contains(err.Error(), "content argument type is wrong") {
		t.Fatalf("validation error=%v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "result")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("invalid input wrote to disk")
	}
}

func TestToolSchemaNestedConstraintsAndNoGeneralCoercion(t *testing.T) {
	def := model.Tool{Name: "Other", Parameters: map[string]any{
		"type": "object", "properties": map[string]any{
			"items": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
			"flag":  map[string]any{"type": "boolean"},
		},
	}}
	for _, raw := range []string{`{"items":[1,"secret"]}`, `{"flag":"true"}`} {
		_, err := PrepareToolArguments(def, json.RawMessage(raw))
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("invalid input accepted or value leaked: %v", err)
		}
	}
}

func TestToolSchemaCacheTracksDefinitionChanges(t *testing.T) {
	parameters := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"value": map[string]any{"type": "string"},
		},
	}
	def := model.Tool{Name: "Mutable", Parameters: parameters}
	if _, err := PrepareToolArguments(def, json.RawMessage(`{"value":"ok"}`)); err != nil {
		t.Fatal(err)
	}
	parameters["properties"].(map[string]any)["value"] = map[string]any{"type": "integer"}
	if _, err := PrepareToolArguments(def, json.RawMessage(`{"value":"stale"}`)); err == nil || !strings.Contains(err.Error(), "value argument type is wrong") {
		t.Fatalf("changed definition reused stale schema: %v", err)
	}
}

func TestToolSchemaCacheConcurrentValidation(t *testing.T) {
	def := model.Tool{Name: "Concurrent", Parameters: map[string]any{
		"type": "object", "properties": map[string]any{
			"value": map[string]any{"type": "integer"},
		},
	}}
	const workers = 16
	var group sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		group.Add(1)
		go func() {
			defer group.Done()
			for range 50 {
				if _, err := PrepareToolArguments(def, json.RawMessage(`{"value":1}`)); err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	group.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

func TestToolSchemaCacheHasBoundedCapacity(t *testing.T) {
	for i := 0; i < compiledToolSchemaCacheLimit+8; i++ {
		property := fmt.Sprintf("field_%d", i)
		def := model.Tool{Name: "Bounded", Parameters: map[string]any{
			"type": "object", "properties": map[string]any{
				property: map[string]any{"type": "string"},
			},
		}}
		if _, err := PrepareToolArguments(def, json.RawMessage(`{"`+property+`":"ok"}`)); err != nil {
			t.Fatal(err)
		}
	}
	compiledToolSchemas.Lock()
	entries, order := len(compiledToolSchemas.entries), len(compiledToolSchemas.order)
	compiledToolSchemas.Unlock()
	if entries > compiledToolSchemaCacheLimit || order > compiledToolSchemaCacheLimit {
		t.Fatalf("schema cache exceeded bound: entries=%d order=%d limit=%d", entries, order, compiledToolSchemaCacheLimit)
	}
}

func TestCoreToolSchemasCompileForExecutionValidation(t *testing.T) {
	for _, tool := range testTools(t) {
		t.Run(tool.Definition().Name, func(t *testing.T) {
			_, err := PrepareToolArguments(tool.Definition(), json.RawMessage(`{}`))
			if err != nil && (strings.Contains(err.Error(), "tool schema is invalid") ||
				strings.Contains(err.Error(), "tool schema cannot")) {
				t.Fatal(err)
			}
		})
	}
}

func TestRunReturnsSchemaErrorToModelForCorrection(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "result")
	backend := chatService(t,
		chatStep{calls: []model.Call{{ID: "bad", Name: "write", Arguments: `{"path":"result","content":false}`}}},
		chatStep{contains: []string{"content argument type is wrong"}, inspect: func(string) {
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Error("bad arguments already wrote the file")
			}
		}, calls: []model.Call{{ID: "fixed", Name: "write", Arguments: `{"path":"result","content":"verified"}`}}},
		chatStep{reply: "finished"})
	err := Run(t.Context(), Options{Model: backend, Tools: testTools(t), CWD: dir,
		Record: func(model.Message) error { return nil }, Emit: func(Event) error { return nil }})
	data, readErr := os.ReadFile(path)
	if err != nil || readErr != nil || string(data) != "verified" {
		t.Fatalf("correction failed: %v %v %s", err, readErr, data)
	}
}
