package agent

import (
	"encoding/json"
	"testing"

	"gcode/internal/contracts"
)

func TestHookConditionMatchesToolArguments(t *testing.T) {
	for _, test := range []struct {
		name, condition, tool, args string
		match                       bool
	}{
		{"simple", "shell(git commit *)", "shell", `{"command":"git commit -m done"}`, true},
		{"compound", "shell(git push *)", "shell", `{"command":"git status && git push origin main"}`, true},
		{"leading assignments", "shell(git *)", "shell", `{"command":"FOO='two words' BAR=1 git push origin main"}`, true},
		{"quoted text", "shell(git push *)", "shell", `{"command":"echo 'a && git push origin main'"}`, false},
		{"substitution", "shell(git push *)", "shell", `{"command":"echo \"$(git push origin main)\""}`, true},
		{"detailed pattern uncertain expansion", "shell(git push *)", "shell", `{"command":"echo $(date)"}`, true},
		{"command-only pattern known substitution", "shell(rm *)", "shell", `{"command":"echo $(date)"}`, false},
		{"quoted literal expansion", "shell(git push *)", "shell", `{"command":"echo '$USER'"}`, false},
		{"wrong tool", "shell(*)", "read", `{"path":"a"}`, false},
		{"path", "write(*.go)", "write", `{"path":"src/main.go"}`, true},
		{"literal metacharacters", "write(src/[x].go)", "write", `{"path":"src/[x].go"}`, true},
		{"wildcard excludes newline", "write(*.go)", "write", `{"path":"src/\nmain.go"}`, false},
		{"normalized path", "write(src/*.go)", "write", `{"path":"src\\main.go"}`, true},
		{"read path", "read(*src*)", "read", `{"path":"src/main.go"}`, true},
		{"search query", "web_search(*pattern*)", "web_search", `{"query":"typed pattern"}`, true},
		{"page URL", "web_fetch(https://example.org/*)", "web_fetch", `{"url":"https://example.org/page"}`, true},
		{"prefix", "shell(git:*)", "shell", `{"command":"git status"}`, true},
		{"prefix boundary", "shell(git:*)", "shell", `{"command":"github status"}`, false},
		{"strict command key", "shell(git:*)", "shell", `{"Command":"git push"}`, false},
		{"strict path key", "write(*.go)", "write", `{"Path":"main.go"}`, false},
		{"structured query with URL", "web_fetch(https://example.org/*)", "web_fetch", `{"query":{"value":1},"url":"https://example.org/page"}`, true},
		{"last command null", "shell(git:*)", "shell", `{"command":"git push","command":null}`, false},
		{"truncated after match", "shell(git:*)", "shell", `{"command":"git push","other":`, false},
		{"nested substitution", "shell(git:*)", "shell", `{"command":"echo $(echo $(git status))"}`, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := HookInput{Event: contracts.HookPreToolUse, ToolName: test.tool, ToolInput: json.RawMessage(test.args)}
			if got := compileHookCondition(test.condition).matches(input); got != test.match {
				t.Fatalf("got %v", got)
			}
			runner := NewHookRunner([]contracts.HookRule{{If: test.condition}}, nil)
			if got := runner.conditions[test.condition].matches(input); got != test.match {
				t.Fatalf("runner condition got %v", got)
			}
		})
	}
}

func TestHookConditionMatchesTheSameRulesDuringDiscoveryAndExecution(t *testing.T) {
	rule := testHookRule(t, contracts.HookPreToolUse, "output", "{}")
	rule.If = "write(*.go)"
	rules := []contracts.HookRule{rule}
	executions := 0
	runner := NewHookRunner(rules, func(execution HookExecution) error {
		executions++
		return execution.Err
	})
	rules[0].If = "write(*.txt)"
	input := HookInput{Event: contracts.HookPreToolUse, CWD: t.TempDir(), ToolName: "write"}
	for _, path := range []string{"notes.txt", "main.go"} {
		input.ToolInput, _ = json.Marshal(map[string]string{"path": path})
		match := path == "main.go"
		if runner.MatchesInput(input) != match {
			t.Fatalf("discovery mismatch for %s", path)
		}
		before := executions
		if _, err := runner.Run(t.Context(), input); err != nil {
			t.Fatal(err)
		}
		if (executions != before) != match {
			t.Fatalf("execution mismatch for %s", path)
		}
	}
}

func TestHookMCPInputSubstitutionPreservesJSON(t *testing.T) {
	result, err := substituteHookInput(json.RawMessage(`{"command":"${tool_input.command}","session":"${session_id}","meta":"${tool_input.meta}","missing":"${no_such_field}","nested":["${tool_name}"]}`),
		HookInput{SessionID: "s", ToolName: "shell", ToolInput: json.RawMessage(`{"command":"echo \"hi\"","meta":{"safe":true}}`)})
	if err != nil {
		t.Fatal(err)
	}
	var args map[string]any
	if err := json.Unmarshal(result, &args); err != nil {
		t.Fatal(err)
	}
	if args["command"] != `echo "hi"` || args["session"] != "s" || args["meta"] != `{"safe":true}` || args["missing"] != "" {
		t.Fatalf("%s", result)
	}
}
