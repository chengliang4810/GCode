package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/appinfo"
	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestHookTimeoutPreservesFractionalSeconds(t *testing.T) {
	for _, test := range []struct {
		name string
		rule contracts.HookRule
		want time.Duration
	}{
		{"fractional", contracts.HookRule{TimeoutSeconds: 0.125}, 125 * time.Millisecond},
		{"user prompt default", contracts.HookRule{Event: contracts.HookUserPromptSubmit}, 30 * time.Second},
		{"message display default", contracts.HookRule{Event: contracts.HookMessageDisplay}, 10 * time.Second},
		{"stop failure default", contracts.HookRule{Event: contracts.HookStopFailure}, 600 * time.Second},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := hookTimeout(test.rule); got != test.want {
				t.Fatalf("got %v, want %v", got, test.want)
			}
		})
	}
}

func TestHookHTTPTransmitsJSONAndRestrictsEnvironment(t *testing.T) {
	t.Setenv("GCODE_HOOK_ALLOWED", "token")
	t.Setenv("GCODE_HOOK_PRIVATE", "secret")
	var received HookInput
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			t.Error("invalid HTTP hook request")
		}
		if r.Header.Get("Authorization") != "Bearer token" || r.Header.Get("X-Private") != "" {
			t.Errorf("header expansion: %v", r.Header)
		}
		if r.Header.Get("User-Agent") != appinfo.UserAgent {
			t.Errorf("HTTP hook announced %q, want %q", r.Header.Get("User-Agent"), appinfo.UserAgent)
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"http policy"}}`))
	}))
	defer server.Close()
	runner := NewHookRunner([]contracts.HookRule{{ID: "http", Event: contracts.HookPreToolUse, Type: "http", URL: server.URL, Enabled: true,
		Headers:        map[string]string{"Authorization": "Bearer $GCODE_HOOK_ALLOWED", "X-Private": "${GCODE_HOOK_PRIVATE}"},
		AllowedEnvVars: []string{"GCODE_HOOK_ALLOWED"}}}, nil)
	result, err := runner.Run(context.Background(), HookInput{Event: contracts.HookPreToolUse, SessionID: "session", ToolName: "Bash", ToolInput: json.RawMessage(`{"command":"pwd"}`)})
	if err != nil || !result.Deny || received.SessionID != "session" || received.ToolName != "Bash" {
		t.Fatalf("%+v %+v %v", result, received, err)
	}
}

func TestHookHTTPAllowsSameOriginRedirect(t *testing.T) {
	var got http.Header
	var body string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/target" {
			got = r.Header.Clone()
			data, _ := io.ReadAll(r.Body)
			body = string(data)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		w.Header().Set("Location", "/target")
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer server.Close()

	var execution HookExecution
	runner := NewHookRunner([]contracts.HookRule{{
		ID: "redirect", Event: contracts.HookPreToolUse, Type: "http", URL: server.URL, Enabled: true,
		Headers: map[string]string{"Authorization": "Bearer private", "X-Hook-Secret": "custom"},
	}}, func(value HookExecution) error {
		execution = value
		return nil
	})
	_, err := runner.Run(context.Background(), HookInput{
		Event: contracts.HookPreToolUse, SessionID: "session", ToolName: "Read", ToolInput: json.RawMessage(`{"path":"body-private"}`),
	})
	if err != nil || execution.Err != nil {
		t.Fatalf("same-origin redirect failed: run=%v execution=%v", err, execution.Err)
	}
	if got.Get("Authorization") != "Bearer private" || got.Get("X-Hook-Secret") != "custom" || !strings.Contains(body, "body-private") {
		t.Fatalf("same-origin redirect lost request data: headers=%v body=%q", got, body)
	}
}

func TestHookHTTPRejectsCrossOriginRedirect(t *testing.T) {
	for _, test := range []struct {
		name   string
		client func(*httptest.Server) *http.Client
	}{
		{name: "different port"},
		{name: "https downgrade", client: func(server *httptest.Server) *http.Client {
			return server.Client()
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var destinationReached atomic.Bool
			destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				destinationReached.Store(true)
				_, _ = w.Write([]byte(`{}`))
			}))
			defer destination.Close()

			var origin *httptest.Server
			if test.name == "https downgrade" {
				origin = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Location", destination.URL)
					w.WriteHeader(http.StatusTemporaryRedirect)
				}))
			} else {
				origin = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Location", destination.URL)
					w.WriteHeader(http.StatusTemporaryRedirect)
				}))
			}
			defer origin.Close()

			var execution HookExecution
			rule := contracts.HookRule{
				ID: "redirect", Event: contracts.HookPreToolUse, Type: "http", URL: origin.URL, Enabled: true,
				Headers: map[string]string{"X-Hook-Secret": "custom"},
			}
			options := []HookRunnerOption{}
			if test.client != nil {
				options = append(options, WithHookHTTPClient(test.client(origin)))
			}
			runner := NewHookRunner([]contracts.HookRule{rule}, func(value HookExecution) error {
				execution = value
				return nil
			}, options...)
			_, err := runner.Run(context.Background(), HookInput{Event: contracts.HookPreToolUse, ToolInput: json.RawMessage(`{"path":"body-private"}`)})
			if err != nil || execution.Err == nil || !strings.Contains(execution.Err.Error(), "crosses origin") {
				t.Fatalf("cross-origin redirect was not rejected: run=%v execution=%v", err, execution.Err)
			}
			if destinationReached.Load() {
				t.Fatal("cross-origin redirect sent the hook request")
			}
		})
	}
}

func TestHookHTTPRejectsDifferentHostnameRedirect(t *testing.T) {
	var destinationReached atomic.Bool
	var destinationBody string
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		destinationReached.Store(true)
		data, _ := io.ReadAll(r.Body)
		destinationBody = string(data)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer destination.Close()
	destinationPort := strconv.Itoa(destination.Listener.Addr().(*net.TCPAddr).Port)
	destinationURL := strings.Replace(destination.URL, "127.0.0.1", "localhost", 1)

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", destinationURL)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer origin.Close()
	originPort := strconv.Itoa(origin.Listener.Addr().(*net.TCPAddr).Port)
	transport := &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		if host == "localhost" && port == destinationPort {
			address = destination.Listener.Addr().String()
		} else if host == "127.0.0.1" && port == originPort {
			address = origin.Listener.Addr().String()
		}
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}}

	var execution HookExecution
	runner := NewHookRunner([]contracts.HookRule{{
		ID: "redirect", Event: contracts.HookPreToolUse, Type: "http", URL: origin.URL, Enabled: true,
		Headers: map[string]string{"X-Hook-Secret": "custom"},
	}}, func(value HookExecution) error {
		execution = value
		return nil
	}, WithHookHTTPClient(&http.Client{Transport: transport}))
	_, err := runner.Run(context.Background(), HookInput{Event: contracts.HookPreToolUse, ToolInput: json.RawMessage(`{"path":"body-private"}`)})
	if err != nil || execution.Err == nil || !strings.Contains(execution.Err.Error(), "crosses origin") {
		t.Fatalf("different-host redirect was not rejected: run=%v execution=%v", err, execution.Err)
	}
	if destinationReached.Load() || destinationBody != "" {
		t.Fatalf("different-host redirect sent request data: reached=%t body=%q", destinationReached.Load(), destinationBody)
	}
}

func TestHookHTTPBoundsSameOriginRedirects(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Location", r.URL.Path)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer server.Close()

	var execution HookExecution
	runner := NewHookRunner([]contracts.HookRule{{
		ID: "loop", Event: contracts.HookPreToolUse, Type: "http", URL: server.URL + "/loop", Enabled: true,
	}}, func(value HookExecution) error {
		execution = value
		return nil
	})
	_, err := runner.Run(context.Background(), HookInput{Event: contracts.HookPreToolUse})
	if err != nil || execution.Err == nil || !strings.Contains(execution.Err.Error(), "stopped after 10 redirects") {
		t.Fatalf("same-origin redirect loop was not bounded: run=%v execution=%v", err, execution.Err)
	}
	if requests.Load() > 10 {
		t.Fatalf("same-origin redirect loop sent %d requests", requests.Load())
	}
}

func TestSameHookOrigin(t *testing.T) {
	for _, test := range []struct {
		name        string
		left, right string
		want        bool
	}{
		{name: "same origin", left: "https://example.test", right: "https://example.test:443", want: true},
		{name: "different port", left: "https://example.test:8443", right: "https://example.test:443", want: false},
		{name: "https downgrade", left: "https://example.test", right: "http://example.test", want: false},
		{name: "different host", left: "https://example.test", right: "https://other.test", want: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			left, err := url.Parse(test.left)
			if err != nil {
				t.Fatal(err)
			}
			right, err := url.Parse(test.right)
			if err != nil {
				t.Fatal(err)
			}
			if got := sameHookOrigin(left, right); got != test.want {
				t.Fatalf("sameHookOrigin(%q, %q)=%t, want %t", test.left, test.right, got, test.want)
			}
		})
	}
}

func TestHookHTTPFailuresAndFailClosed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "failed", http.StatusServiceUnavailable) }))
	defer server.Close()
	for _, test := range []struct {
		name, onFailure string
		deny            bool
	}{
		{"default nonblocking", "", false}, {"closed", "block", true}, {"explicit continue", "continue", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			var execution HookExecution
			runner := NewHookRunner([]contracts.HookRule{{ID: "http", Event: contracts.HookPreToolUse, Type: "http", URL: server.URL, Enabled: true, OnFailure: test.onFailure}},
				func(value HookExecution) error { execution = value; return nil })
			result, err := runner.Run(context.Background(), HookInput{Event: contracts.HookPreToolUse})
			if err != nil || result.Deny != test.deny || execution.Err == nil {
				t.Fatalf("%+v %+v %v", result, execution, err)
			}
		})
	}
}

func TestHookInjectedEvaluatorsAndSkillOnce(t *testing.T) {
	var calls atomic.Int32
	rule := contracts.HookRule{ID: "prompt", Event: contracts.HookStop, Type: "prompt", Prompt: "Check $ARGUMENTS", Enabled: true, Once: true, Source: "skill"}
	runner := NewHookRunner([]contracts.HookRule{rule}, nil, WithHookEvaluator(func(_ context.Context, handler contracts.HookRule, input HookInput) (HookEvaluation, error) {
		if !strings.Contains(handler.Prompt, `"hook_event_name":"Stop"`) || strings.Contains(handler.Prompt, "$ARGUMENTS") {
			t.Error("prompt was not expanded")
		}
		if calls.Add(1) == 1 {
			return HookEvaluation{Output: `{"ok":false,"reason":"check tests"}`}, nil
		}
		return HookEvaluation{Output: `{"ok":true}`}, nil
	}))
	for i := 0; i < 3; i++ {
		result, err := runner.Run(context.Background(), HookInput{Event: contracts.HookStop})
		if err != nil || result.Deny != (i == 0) {
			t.Fatalf("run %d %+v %v", i, result, err)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("blocked attempt consumed once hook: %d", calls.Load())
	}
}

func TestHookOnceAcrossRuns(t *testing.T) {
	state := &HookOnceState{}
	rule := testHookRule(t, contracts.HookStop, "output", "{}")
	rule.Source, rule.Once = "skill", true
	input := HookInput{Event: contracts.HookStop, CWD: t.TempDir()}
	calls := 0
	for range 2 {
		runner := NewHookRunner([]contracts.HookRule{rule}, func(execution HookExecution) error {
			calls++
			return execution.Err
		}, WithHookOnceState(state))
		if _, err := runner.Run(t.Context(), input); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatalf("once state did not survive runs: %d", calls)
	}
}

func TestHookMissingEvaluatorReportsUnsupportedRuntime(t *testing.T) {
	var execution HookExecution
	runner := NewHookRunner([]contracts.HookRule{{ID: "prompt", Event: contracts.HookStop, Type: "prompt", Prompt: "check", Enabled: true}},
		func(value HookExecution) error { execution = value; return nil })
	result, err := runner.Run(context.Background(), HookInput{Event: contracts.HookStop})
	if err != nil || result.Deny || execution.Err == nil || !strings.Contains(execution.Err.Error(), "connected prompt evaluator") {
		t.Fatalf("%+v %+v %v", result, execution, err)
	}
}

func TestHookAsyncRewakeAndNotification(t *testing.T) {
	rule := testHookRule(t, contracts.HookStop, "deny", "background policy")
	rule.AsyncRewake = true
	var wakes atomic.Int32
	runner := NewHookRunner([]contracts.HookRule{rule}, nil, WithHookRewake(func(_ context.Context, execution HookExecution) error {
		if execution.ExitCode != 2 || execution.Stderr != "background policy" || execution.Result.Deny {
			t.Error("invalid background decision")
		}
		wakes.Add(1)
		return nil
	}))
	result, err := runner.Run(context.Background(), HookInput{Event: contracts.HookStop, CWD: t.TempDir()})
	if err != nil || result.Deny {
		t.Fatalf("%+v %v", result, err)
	}
	if err := runner.WaitBackground(); err != nil {
		t.Fatal(err)
	}
	if wakes.Load() != 1 {
		t.Fatal("asyncRewake did not notify session owner")
	}

	rule = testHookRule(t, contracts.HookPostToolUse, "output", `{"hookSpecificOutput":{"hookEventName":"PostToolUse","additionalContext":"background facts"},"systemMessage":"done"}`)
	rule.Async = true
	var notifications atomic.Int32
	runner = NewHookRunner([]contracts.HookRule{rule}, nil, WithHookAsyncResult(func(_ context.Context, execution HookExecution) error {
		if execution.Result.Context != "background facts" || execution.Result.SystemMessage != "done" {
			t.Errorf("%+v", execution.Result)
		}
		notifications.Add(1)
		return nil
	}))
	result, err = runner.Run(context.Background(), HookInput{Event: contracts.HookPostToolUse, CWD: t.TempDir()})
	if err != nil || result.Context != "" {
		t.Fatalf("late context injected synchronously: %+v %v", result, err)
	}
	if err := runner.WaitBackground(); err != nil {
		t.Fatal(err)
	}
	if notifications.Load() != 1 {
		t.Fatal("async result not delivered")
	}
}

func TestHookAsyncPreservesOutputSuppressionForReports(t *testing.T) {
	for _, mode := range []string{"async", "asyncRewake"} {
		t.Run(mode, func(t *testing.T) {
			rule := testHookRule(t, contracts.HookPostToolUse, "output",
				`{"suppressOutput":true,"systemMessage":"notice","hookSpecificOutput":{"hookEventName":"PostToolUse","additionalContext":"facts"}}`)
			rule.Async, rule.AsyncRewake = mode == "async", mode == "asyncRewake"
			var reported atomic.Bool
			var delivered atomic.Bool
			runner := NewHookRunner([]contracts.HookRule{rule}, func(execution HookExecution) error {
				if !execution.Result.SuppressOutput || execution.Result.Context != "facts" {
					t.Errorf("report lost background output policy: %+v", execution.Result)
				}
				reported.Store(true)
				return nil
			}, WithHookAsyncResult(func(_ context.Context, execution HookExecution) error {
				if !execution.Result.SuppressOutput || execution.Result.SystemMessage != "notice" {
					t.Errorf("background notification lost fields: %+v", execution.Result)
				}
				delivered.Store(true)
				return nil
			}))
			if _, err := runner.Run(context.Background(), HookInput{Event: contracts.HookPostToolUse, CWD: t.TempDir()}); err != nil {
				t.Fatal(err)
			}
			if err := runner.WaitBackground(); err != nil {
				t.Fatal(err)
			}
			if !reported.Load() || !delivered.Load() {
				t.Fatal("background report or context delivery missing")
			}
		})
	}
}

func TestHookSkillPathsAreHostOnlyAndScopeHandlerIdentity(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	rule := contracts.HookRule{ID: "first", Type: "command", Command: "node launch.js", SkillRoot: root, SkillData: other, Source: "skill"}
	id := hookHandlerIdentity(rule, HookInput{})
	rule.ID = "second"
	if hookHandlerIdentity(rule, HookInput{}) != id {
		t.Fatal("duplicate handler with another display ID was not deduplicated")
	}
	rule.SkillRoot = other
	if hookHandlerIdentity(rule, HookInput{}) == id {
		t.Fatal("different skill roots were deduplicated")
	}
	b, err := json.Marshal(rule)
	if err != nil || strings.Contains(string(b), "skillRoot") || strings.Contains(string(b), "skillData") {
		t.Fatalf("serialized host-only path: %s %v", b, err)
	}
	var incoming contracts.HookRule
	if err := json.Unmarshal([]byte(`{"skillRoot":"path","skillData":"other"}`), &incoming); err != nil || incoming.SkillRoot != "" || incoming.SkillData != "" {
		t.Fatalf("untrusted hook paths accepted: %#v %v", incoming, err)
	}
}

func TestHookCommandExecFormEnvironmentAndEmptyArgs(t *testing.T) {
	directory := t.TempDir()
	input := HookInput{Event: contracts.HookSessionStart, CWD: directory, Environment: map[string]string{"PLUGIN_DATA": "inherited", "CLAUDE_CONFIG_DIR": "inherited"}, Effort: &HookEffort{Level: "high"}, EnvFile: filepath.Join(directory, "env")}
	rule := contracts.HookRule{Command: "${CLAUDE_PLUGIN_ROOT}/helper", Args: []string{}, SkillRoot: directory, SkillData: filepath.Join(directory, "data"),
		Source: "skill"}
	program, args, err := hookCommand(rule, input)
	if err != nil || program != directory+"/helper" || args == nil || len(args) != 0 {
		t.Fatalf("%s %#v %v", program, args, err)
	}
	env := strings.Join(hookEnvironment(rule, input), "\n")
	for _, value := range []string{"CLAUDE_PROJECT_DIR=" + directory, "CLAUDE_PLUGIN_ROOT=" + directory, "CLAUDE_PLUGIN_DATA=" + rule.SkillData,
		"PLUGIN_ROOT=" + directory, "PLUGIN_DATA=" + rule.SkillData,
		"CLAUDE_CONFIG_DIR=" + rule.SkillData, "CLAUDE_EFFORT=high", "CLAUDE_ENV_FILE=" + input.EnvFile} {
		if !strings.Contains("\n"+env+"\n", "\n"+value+"\n") {
			t.Errorf("missing %s", value)
		}
	}
	_, shellArgs, err := hookCommand(contracts.HookRule{Command: `echo "${CLAUDE_PROJECT_DIR}"`}, input)
	if err != nil || strings.Contains(strings.Join(shellArgs, " "), directory) {
		t.Fatalf("shell form must resolve the directory through its environment: %q %v", shellArgs, err)
	}
}

type hookEchoTool struct{ executed *json.RawMessage }

func (t hookEchoTool) Definition() model.Tool { return model.Tool{Name: "Bash"} }
func (t hookEchoTool) Concurrent() bool       { return false }
func (t hookEchoTool) Execute(_ context.Context, _ string, raw json.RawMessage) (model.ToolOutput, error) {
	*t.executed = append(json.RawMessage(nil), raw...)
	return model.ToolOutput{Text: "done"}, nil
}

func TestHookToolParameterUpdateAndPermissionRequest(t *testing.T) {
	for _, test := range []struct {
		name    string
		approve bool
	}{{"approved", true}, {"denied", false}} {
		t.Run(test.name, func(t *testing.T) {
			var executed, updated json.RawMessage
			var events []contracts.HookEvent
			tool := hookedTool{Tool: hookEchoTool{executed: &executed}, inputUpdated: func(raw json.RawMessage) { updated = raw },
				hook: func(_ context.Context, input HookInput) (HookResult, error) {
					events = append(events, input.Event)
					switch input.Event {
					case contracts.HookPreToolUse:
						return HookResult{PermissionDecision: "ask", UpdatedInput: json.RawMessage(`{"command":"pwd"}`)}, nil
					case contracts.HookPermissionRequest:
						if string(input.ToolInput) != `{"command":"pwd"}` {
							t.Errorf("permission saw stale arguments: %s", input.ToolInput)
						}
						if test.approve {
							return HookResult{PermissionDecision: "allow"}, nil
						}
						return HookResult{Deny: true, Reason: "denied"}, nil
					}
					return HookResult{}, nil
				}}
			_, err := tool.Execute(context.Background(), t.TempDir(), json.RawMessage(`{"command":"unsafe"}`))
			if (err == nil) != test.approve || string(updated) != `{"command":"pwd"}` {
				t.Fatalf("updated=%s error=%v", updated, err)
			}
			if test.approve && string(executed) != `{"command":"pwd"}` || !test.approve && executed != nil {
				t.Fatalf("wrong executable parameters: %s", executed)
			}
			if len(events) < 2 || events[1] != contracts.HookPermissionRequest {
				t.Fatalf("%v", events)
			}
		})
	}
}

func TestHookPermissionAskRequiresConnectedDecision(t *testing.T) {
	runner := NewHookRunner(nil, nil, WithHookPermissionRequest(func(_ context.Context, input HookInput, reason string) (bool, error) {
		if reason != "guard request" {
			t.Errorf("reason=%q", reason)
		}
		return true, nil
	}))
	result, err := runner.Run(context.Background(), HookInput{Event: contracts.HookPermissionRequest, PermissionReason: "guard request"})
	if err != nil || result.Deny || result.PermissionDecision != "allow" {
		t.Fatalf("%+v %v", result, err)
	}
	result, err = NewHookRunner(nil, nil).Run(context.Background(), HookInput{Event: contracts.HookPermissionRequest})
	if err != nil || !result.Deny {
		t.Fatalf("unconnected permission request silently allowed: %+v %v", result, err)
	}
}

func TestHookRulesExecuteInParallelWithStableAggregation(t *testing.T) {
	var entered atomic.Int32
	allEntered := make(chan struct{})
	rules := []contracts.HookRule{
		{ID: "first", Event: contracts.HookStop, Type: "mcp_tool", MCPServer: "fixture", ToolName: "first-hook", Enabled: true},
		{ID: "second", Event: contracts.HookStop, Type: "mcp_tool", MCPServer: "fixture", ToolName: "second-hook", Enabled: true},
	}
	runner := NewHookRunner(rules, nil, WithHookEvaluator(func(ctx context.Context, rule contracts.HookRule, input HookInput) (HookEvaluation, error) {
		if entered.Add(1) == 2 {
			close(allEntered)
		}
		select {
		case <-allEntered:
		case <-ctx.Done():
			return HookEvaluation{}, ctx.Err()
		}
		return HookEvaluation{Output: `{"hookSpecificOutput":{"hookEventName":"Stop","additionalContext":"` + rule.ID + `"}}`}, nil
	}))
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	result, err := runner.Run(ctx, HookInput{Event: contracts.HookStop})
	if err != nil || result.Context != "first\nsecond" {
		t.Fatalf("%+v %v", result, err)
	}
}

func TestHookRunnerReportFailurePropagates(t *testing.T) {
	expected := errors.New("audit unavailable")
	var mu sync.Mutex
	var reports int
	runner := NewHookRunner([]contracts.HookRule{testHookRule(t, contracts.HookSessionStart, "output", "facts")},
		func(HookExecution) error { mu.Lock(); reports++; mu.Unlock(); return expected })
	_, err := runner.Run(context.Background(), HookInput{Event: contracts.HookSessionStart, CWD: t.TempDir()})
	if !errors.Is(err, expected) || reports != 1 {
		t.Fatalf("reports=%d err=%v", reports, err)
	}
}

func TestHookRunnerDeduplicatesMatchingHandlers(t *testing.T) {
	first := contracts.HookRule{ID: "one", Event: contracts.HookPreToolUse, Type: "mcp_tool", MCPServer: "fixture", ToolName: "hook", Enabled: true, Matcher: "Bash"}
	second := first
	second.ID, second.Matcher = "two", "Bash|Read"
	var calls atomic.Int32
	runner := NewHookRunner([]contracts.HookRule{first, second}, nil, WithHookEvaluator(func(context.Context, contracts.HookRule, HookInput) (HookEvaluation, error) {
		calls.Add(1)
		return HookEvaluation{Output: `{}`}, nil
	}))
	if _, err := runner.Run(context.Background(), HookInput{Event: contracts.HookPreToolUse, ToolName: "Bash"}); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("duplicate command ran %d times", calls.Load())
	}
}

func TestHookExitTwoRetainsJSONFieldsAndBlockingDecision(t *testing.T) {
	rule := testHookRule(t, contracts.HookPreToolUse, "deny-json", `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"allow","additionalContext":"facts"}}`)
	result, err := NewHookRunner([]contracts.HookRule{rule}, nil).Run(context.Background(), HookInput{Event: contracts.HookPreToolUse, CWD: t.TempDir()})
	if err != nil || !result.Deny || result.Context != "facts" || result.Reason != "policy" {
		t.Fatalf("%+v %v", result, err)
	}
}
