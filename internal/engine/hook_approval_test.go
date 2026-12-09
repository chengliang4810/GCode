package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/remote"
)

// hookApprovalAsker answers every permission question with the same scripted
// text and records the pages the host would actually show.
type hookApprovalAsker struct {
	answer string
	asked  []contracts.QuestionPage
}

func (a *hookApprovalAsker) ask(_ context.Context, pages []contracts.QuestionPage) ([]contracts.QuestionAnswer, error) {
	a.asked = append(a.asked, pages...)
	return []contracts.QuestionAnswer{{Text: a.answer}}, nil
}

func (a *hookApprovalAsker) permission(approvals *hookPermissionApprovals, sessionID string) func(context.Context, agent.HookInput, string) (bool, error) {
	tools := append(agent.CoreTools(), agent.QuestionTool{Ask: a.ask}, hookFixtureTool{name: "CustomTool"})
	return hookRuntimePermission(hookRuntimeOptions{Tools: tools,
		Approvals: approvals, ApprovalScope: "test-host", SessionID: sessionID, PermissionRedact: func(s string) string { return s }})
}

func hookApprovalKey(t *testing.T, input agent.HookInput) string {
	t.Helper()
	for _, tool := range agent.CoreTools() {
		if tool.Definition().Name == input.ToolName {
			key := hookPermissionRequestKey(input, tool.Definition())
			if key == "" {
				t.Fatal("valid fixture has no approval key")
			}
			return key
		}
	}
	t.Fatal("fixture tool is not registered")
	return ""
}

func (a *hookApprovalAsker) pages() []contracts.QuestionPage { return a.asked }

func hookApprovalInput(t *testing.T, tool string, raw string, cwd string) agent.HookInput {
	t.Helper()
	input := agent.HookInput{ToolName: tool, ToolInput: json.RawMessage(raw), CWD: cwd}
	if !json.Valid(input.ToolInput) {
		t.Fatalf("invalid fixture tool input: %s", raw)
	}
	return input
}

func hookApprovalOption(t *testing.T, page contracts.QuestionPage, label string) contracts.QuestionOption {
	t.Helper()
	for _, option := range page.Options {
		if option.Label == label {
			return option
		}
	}
	t.Fatalf("option %q missing from %+v", label, page.Options)
	return contracts.QuestionOption{}
}

func TestHookApprovalDisclosesCommandPathAndReversibility(t *testing.T) {
	directory := t.TempDir()
	existing := filepath.Join(directory, "existing.txt")
	if err := os.WriteFile(existing, []byte("current content"), 0600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(directory, "missing.txt")
	for _, test := range []struct {
		name, tool, raw string
		questionHas     []string
		scopeHas        []string
		effectHas       []string
	}{
		{
			name: "shell command", tool: "Bash", raw: `{"command":"pwd","description":"Show directory"}`,
			questionHas: []string{`"command":"pwd"`},
			scopeHas:    []string{"pwd", directory},
			effectHas:   []string{"shell command", "not automatically reversible"},
		},
		{
			name: "overwrites existing file", tool: "Write", raw: `{"file_path":"existing.txt","content":"replacement"}`,
			scopeHas:  []string{existing, "existing file"},
			effectHas: []string{"existing file", "previous content is lost"},
		},
		{
			name: "creates new file", tool: "Write", raw: `{"file_path":"missing.txt","content":"new"}`,
			scopeHas:  []string{missing},
			effectHas: []string{"Creates a new file", "Deleting the file reverts this change"},
		},
		{
			name: "read only", tool: "Read", raw: `{"file_path":"existing.txt"}`,
			scopeHas:  []string{existing},
			effectHas: []string{"Reads only. No file content changes."},
		},
		{
			name: "opaque input keeps its effect disclosure", tool: "CustomTool", raw: `{"opaque":"value"}`,
			scopeHas:  []string{"CustomTool"},
			effectHas: []string{"cannot infer the effect", "may not be reversible"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			asker := &hookApprovalAsker{answer: hookPermissionDeny}
			allowed, err := asker.permission(&hookPermissionApprovals{}, "session-a")(context.Background(), hookApprovalInput(t, test.tool, test.raw, directory), "guard")
			if err != nil || allowed || len(asker.pages()) != 1 {
				t.Fatalf("allowed=%v pages=%d err=%v", allowed, len(asker.pages()), err)
			}
			page := asker.pages()[0]
			if page.Header != hookPermissionHeader || len(page.Options) != 3 || page.MultiSelect {
				t.Fatalf("permission page changed shape: %+v", page)
			}
			// The question stays the answer key, so its previous text survives.
			if !strings.HasPrefix(page.Question, "Allow "+test.tool+"?") {
				t.Fatalf("question no longer starts with the previous text: %q", page.Question)
			}
			for _, want := range test.questionHas {
				if !strings.Contains(page.Question, want) {
					t.Fatalf("question lost %q: %q", want, page.Question)
				}
			}
			for _, label := range []string{hookPermissionAllowOnce, hookPermissionAllowSession, hookPermissionDeny} {
				option := hookApprovalOption(t, page, label)
				disclosed := option.Description + "\n" + option.Preview
				for _, want := range test.scopeHas {
					if !strings.Contains(disclosed, want) {
						t.Fatalf("%s option lost scope %q: %+v", label, want, option)
					}
				}
				for _, want := range test.effectHas {
					if !strings.Contains(disclosed, want) {
						t.Fatalf("%s option lost effect %q: %+v", label, want, option)
					}
				}
			}
			session := hookApprovalOption(t, page, hookPermissionAllowSession)
			if !strings.Contains(session.Description, "restarting the host") && !strings.Contains(session.Preview, "restarting the host") {
				t.Fatalf("session approval hides its lifetime: %+v", session)
			}
		})
	}
}

func TestHookApprovalAllowOnceIsNotRemembered(t *testing.T) {
	approvals := &hookPermissionApprovals{}
	input := hookApprovalInput(t, "Bash", `{"command":"pwd","description":"Show directory"}`, t.TempDir())
	asker := &hookApprovalAsker{answer: hookPermissionAllowOnce}
	input.SessionID = "session-a"
	permission := asker.permission(approvals, input.SessionID)
	for attempt := 1; attempt <= 2; attempt++ {
		allowed, err := permission(context.Background(), input, "")
		if err != nil || !allowed {
			t.Fatalf("attempt %d allowed=%v err=%v", attempt, allowed, err)
		}
		if len(asker.pages()) != attempt {
			t.Fatalf("attempt %d asked %d times: single approval was remembered", attempt, len(asker.pages()))
		}
	}
	if approvals.allowed("test-host", input.SessionID, hookApprovalKey(t, input)) {
		t.Fatal("plain Allow created a session approval")
	}
}

func TestHookApprovalAlwaysAllowSilencesOnlyTheSameScope(t *testing.T) {
	directory := t.TempDir()
	otherDirectory := t.TempDir()
	const script = `{"command":"pwd\necho ready","description":"Print status"}`
	const write = `{"file_path":"one.txt","content":"a"}`
	for _, test := range []struct {
		name, tool, args, changed, changedCWD string
	}{
		{"full command", "Bash", script, `{"command":"pwd\necho done","description":"Print status"}`, directory},
		{"shell timeout", "Bash", script, `{"command":"pwd\necho ready","description":"Print status","timeout":1000}`, directory},
		{"working directory", "Bash", script, script, otherDirectory},
		{"file target", "Write", write, `{"file_path":"two.txt","content":"a"}`, directory},
		{"file contents", "Write", write, `{"file_path":"one.txt","content":"b"}`, directory},
		{"opaque arguments", "CustomTool", `{"note":"one"}`, `{"note":"two"}`, directory},
	} {
		t.Run(test.name, func(t *testing.T) {
			asker := &hookApprovalAsker{answer: hookPermissionAllowSession}
			permission := asker.permission(&hookPermissionApprovals{}, "session-a")
			input := hookApprovalInput(t, test.tool, test.args, directory)
			if allowed, err := permission(t.Context(), input, ""); err != nil || !allowed || len(asker.pages()) != 1 {
				t.Fatalf("initial approval: allowed=%v pages=%d err=%v", allowed, len(asker.pages()), err)
			}
			asker.answer = hookPermissionDeny
			if allowed, err := permission(t.Context(), input, ""); err != nil || !allowed || len(asker.pages()) != 1 {
				t.Fatalf("identical call: allowed=%v pages=%d err=%v", allowed, len(asker.pages()), err)
			}
			changed := hookApprovalInput(t, test.tool, test.changed, test.changedCWD)
			if allowed, err := permission(t.Context(), changed, ""); err != nil || allowed || len(asker.pages()) != 2 {
				t.Fatalf("changed call: allowed=%v pages=%d err=%v", allowed, len(asker.pages()), err)
			}
		})
	}
}

func TestHookApprovalDenyRecordsNothing(t *testing.T) {
	approvals := &hookPermissionApprovals{}
	input := hookApprovalInput(t, "Bash", `{"command":"pwd","description":"Show directory"}`, t.TempDir())
	input.SessionID = "session-a"
	asker := &hookApprovalAsker{answer: hookPermissionDeny}
	permission := asker.permission(approvals, input.SessionID)
	if allowed, err := permission(context.Background(), input, ""); err != nil || allowed {
		t.Fatalf("denial allowed the call: %v %v", allowed, err)
	}
	if approvals.allowed("test-host", input.SessionID, hookApprovalKey(t, input)) {
		t.Fatal("denial created a session approval")
	}
	asker.answer = hookPermissionAllowOnce
	if allowed, err := permission(context.Background(), input, ""); err != nil || !allowed {
		t.Fatalf("denied call could no longer be approved: %v %v", allowed, err)
	}
	if len(asker.pages()) != 2 {
		t.Fatalf("denial changed the next request: %d questions", len(asker.pages()))
	}
}

func TestHookApprovalIsolatedPerSessionAndForgotten(t *testing.T) {
	approvals := &hookPermissionApprovals{}
	input := hookApprovalInput(t, "Bash", `{"command":"pwd","description":"Show directory"}`, t.TempDir())
	key := hookApprovalKey(t, input)
	first := input
	first.SessionID = "session-a"
	second := input
	second.SessionID = "session-b"
	granted := &hookApprovalAsker{answer: hookPermissionAllowSession}
	if allowed, err := granted.permission(approvals, first.SessionID)(context.Background(), first, ""); err != nil || !allowed {
		t.Fatalf("first session was denied: %v %v", allowed, err)
	}
	// Another conversation must still see the question.
	other := &hookApprovalAsker{answer: hookPermissionDeny}
	if allowed, err := other.permission(approvals, second.SessionID)(context.Background(), second, ""); err != nil || allowed {
		t.Fatalf("approval crossed sessions: %v %v", allowed, err)
	}
	if len(other.pages()) != 1 || approvals.allowed("test-host", second.SessionID, key) {
		t.Fatalf("second session reused another conversation's approval: pages=%d", len(other.pages()))
	}
	if !approvals.allowed("test-host", first.SessionID, key) || approvals.allowed("other-host", first.SessionID, key) {
		t.Fatal("approval scope is not host specific")
	}
	// Deleted and archived conversations lose their grants.
	approvals.retain("test-host", []string{second.SessionID})
	if approvals.allowed("test-host", first.SessionID, key) {
		t.Fatal("retain kept a vanished session")
	}
	approvals.allow("test-host", second.SessionID, key)
	approvals.allow("test-host", "session-c", key)
	approvals.retain("test-host", []string{second.SessionID})
	if !approvals.allowed("test-host", second.SessionID, key) || approvals.allowed("test-host", "session-c", key) {
		t.Fatal("retain dropped a live session or kept a vanished one")
	}
	approvals.retain("test-host", nil)
	if approvals.allowed("test-host", second.SessionID, key) {
		t.Fatal("retain kept a grant without live sessions")
	}
}

func TestHookApprovalFailsClosedWithoutSessionOrMemory(t *testing.T) {
	// Without approval memory the host keeps the previous behaviour: it asks.
	asker := &hookApprovalAsker{answer: hookPermissionAllowOnce}
	permission := hookRuntimePermission(hookRuntimeOptions{Tools: []agent.Tool{agent.QuestionTool{Ask: asker.ask}}})
	input := hookApprovalInput(t, "Bash", `{"command":"pwd"}`, "")
	for attempt := 1; attempt <= 2; attempt++ {
		if allowed, err := permission(context.Background(), input, ""); err != nil || !allowed || len(asker.pages()) != attempt {
			t.Fatalf("attempt %d allowed=%v pages=%d err=%v", attempt, allowed, len(asker.pages()), err)
		}
	}
	// A custom answer never becomes an approval.
	custom := &hookApprovalAsker{answer: "maybe"}
	if allowed, err := custom.permission(&hookPermissionApprovals{}, "session-a")(context.Background(), input, ""); err != nil || allowed {
		t.Fatalf("custom answer was accepted: %v %v", allowed, err)
	}
}

func TestHookApprovalCannotRememberUnvalidatedInput(t *testing.T) {
	dir := t.TempDir()
	for _, input := range []agent.HookInput{
		hookApprovalInput(t, "Bash", `{"command":"pwd"}`, dir),
		hookApprovalInput(t, "UnregisteredTool", `{"note":"ready"}`, dir),
	} {
		t.Run(input.ToolName, func(t *testing.T) {
			asker := &hookApprovalAsker{answer: hookPermissionAllowSession}
			approvals := &hookPermissionApprovals{}
			permission := asker.permission(approvals, "session-a")
			if allowed, err := permission(t.Context(), input, ""); err != nil || allowed || len(asker.pages()) != 1 {
				t.Fatalf("unvalidated approval: allowed=%v pages=%d err=%v", allowed, len(asker.pages()), err)
			}
			if len(asker.pages()[0].Options) != 2 || len(approvals.sessions) != 0 {
				t.Fatal("unvalidated input offered or recorded a session grant")
			}
		})
	}
}

func TestHookApprovalFingerprintsBeforeRedaction(t *testing.T) {
	asker := &hookApprovalAsker{answer: hookPermissionAllowSession}
	redact := strings.NewReplacer("sample-one", pluginRedactionMarker, "sample-two", pluginRedactionMarker).Replace
	permission := hookRuntimePermission(hookRuntimeOptions{
		Tools:     []agent.Tool{agent.QuestionTool{Ask: asker.ask}, hookFixtureTool{name: "CustomTool"}},
		Approvals: &hookPermissionApprovals{}, SessionID: "session-a", PermissionRedact: redact,
	})
	dir := t.TempDir()
	first := hookApprovalInput(t, "CustomTool", `{"note":"sample-one"}`, dir)
	second := hookApprovalInput(t, "CustomTool", `{"note":"sample-two"}`, dir)
	if allowed, err := permission(t.Context(), first, ""); err != nil || !allowed {
		t.Fatalf("initial approval: allowed=%v err=%v", allowed, err)
	}
	asker.answer = hookPermissionDeny
	if allowed, err := permission(t.Context(), second, ""); err != nil || allowed {
		t.Fatalf("distinct input: allowed=%v err=%v", allowed, err)
	}
	if len(asker.pages()) != 2 || asker.pages()[0].Question != asker.pages()[1].Question ||
		!strings.Contains(asker.pages()[0].Question, pluginRedactionMarker) {
		t.Fatal("the two questions should display the same redacted input")
	}
}

// TestHookApprovalSessionGrantSkipsTheNextQuestion proves the host wiring: a
// real run asks once, the session grant is reused for the identical operation, and a
// deleted session loses the grant.
func TestHookApprovalSessionGrantSkipsTheNextQuestion(t *testing.T) {
	denyOnPhone := os.Getenv("GCODE_HOOK_TEST_PHONE") != "" && os.Getenv("GCODE_HOOK_TEST_DENY") == "1"
	var requests atomic.Int32
	core, workspace := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = subagentRequest(t, r)
		switch requests.Add(1) {
		case 1:
			goalResponse(w, model.Chat, "", &model.Call{ID: "first", Name: "Write", Arguments: `{"file_path":"proof.txt","content":"first"}`}, true)
		case 2:
			if denyOnPhone {
				goalResponse(w, model.Chat, "Finished.", nil, true)
				return
			}
			goalResponse(w, model.Chat, "", &model.Call{ID: "second", Name: "Write", Arguments: `{"file_path":"proof.txt","content":"first"}`}, true)
		default:
			goalResponse(w, model.Chat, "Finished.", nil, true)
		}
	}))
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	state, _ := core.Snapshot(context.Background())
	settings := state.Settings
	settings.Hooks = []contracts.HookRule{{
		ID: "ask", Event: contracts.HookPreToolUse, Type: "command", Command: program, Enabled: true,
		Args: []string{"-test.run=^TestEngineHookProcessHelper$", "--", "engine-hook-helper", filepath.Join(workspace, "ask.json"),
			`{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"ask","permissionDecisionReason":"Write needs review"}}`},
	}}
	if err := core.Execute(context.Background(), contracts.Command{Kind: "settings.update", Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	sendGoal(t, core, "Write proof.txt twice")
	summary, err := core.Snapshot(context.Background())
	if err != nil || len(summary.Sessions) != 1 {
		t.Fatalf("goal session was not created: %+v, %v", summary.Sessions, err)
	}
	sessionID := summary.Sessions[0].ID
	releaseView := pinSessionView(t, core, sessionID)
	defer releaseView()
	question, seen := waitHookApprovalQuestion(t, core, sessionID)
	if !seen {
		t.Fatal("no permission question was published")
	}
	if question.Pages[0].Header != hookPermissionHeader {
		t.Fatalf("permission page lost its header: %+v", question.Pages[0])
	}
	disclosed := ""
	for _, option := range question.Pages[0].Options {
		disclosed += option.Description + "\n" + option.Preview + "\n"
	}
	if !strings.Contains(disclosed, filepath.Join(workspace, "proof.txt")) || !strings.Contains(disclosed, "Creates a new file") {
		t.Fatalf("permission page hid the target: %s", disclosed)
	}
	devices, err := remote.OpenDevices(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	handler, err := (remote.Server{Core: core, Devices: devices, Meta: remote.HostMeta{ID: strings.Repeat("a", 64), Name: "Hook test"}}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	defer func() {
		host.CloseClientConnections()
		host.Close()
	}()
	pair := func(name string) *remote.Client {
		t.Helper()
		client, err := remote.NewPairingClient(host.URL)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = client.Close() })
		code, _, err := devices.IssueCode()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.Pair(t.Context(), code, name); err != nil {
			t.Fatal(err)
		}
		return client
	}
	observer := pair("Observer")
	phone := os.Getenv("GCODE_HOOK_TEST_PHONE")
	wait := 5 * time.Second
	if phone != "" {
		wait = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(t.Context(), wait)
	defer cancel()
	events, err := observer.Subscribe(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if phone != "" {
		endpoint := "tcp:" + host.URL[strings.LastIndex(host.URL, ":")+1:]
		adb := func(args ...string) error {
			return exec.CommandContext(ctx, "adb", append([]string{"-s", phone}, args...)...).Run()
		}
		if err := adb("reverse", "--no-rebind", endpoint, endpoint); err != nil {
			t.Fatalf("map phone loopback: %v", err)
		}
		defer func() { _ = exec.Command("adb", "-s", phone, "reverse", "--remove", endpoint).Run() }()
		code, _, err := devices.IssueCode()
		if err != nil {
			t.Fatal(err)
		}
		link := "gcode://connect?" + (url.Values{"host": {host.URL}, "code": {code}, "name": {"Hook test"}}).Encode()
		if err := adb("shell", "am start -a android.intent.action.VIEW -d '"+link+"' dev.gcode.mobile"); err != nil {
			t.Fatalf("open phone pairing screen: %v", err)
		}
	} else if err := pair("Operator").Execute(t.Context(), contracts.Command{Kind: "request.answer", SessionID: sessionID, ID: question.ID,
		QuestionAnswers: []contracts.QuestionAnswer{{Options: []string{hookPermissionAllowSession}}}}); err != nil {
		t.Fatal(err)
	}
	finished := false
	for event := range events {
		if event.Kind == "run.finished" && event.SessionID == sessionID {
			finished = true
			break
		}
	}
	if !finished {
		t.Fatal("observer did not receive the session completion event")
	}
	state = waitIdle(t, core, sessionID)
	observed, err := observer.Snapshot(t.Context(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(observed.Runs) == 0 || observed.Runs[0].Status != "completed" {
		t.Fatalf("observer did not see completion: %+v", observed.Runs)
	}
	if denyOnPhone {
		if _, err := os.Stat(filepath.Join(workspace, "proof.txt")); !os.IsNotExist(err) || requests.Load() != 2 {
			t.Fatalf("denied write: file stat=%v, model calls=%d", err, requests.Load())
		}
		return
	}
	if state.Runs[0].Status != "completed" || requests.Load() != 3 {
		t.Fatalf("run did not finish after the session grant: requests=%d runs=%+v", requests.Load(), state.Runs)
	}
	if content, err := os.ReadFile(filepath.Join(workspace, "proof.txt")); err != nil || string(content) != "first" {
		t.Fatalf("second write did not run without asking: %q %v", content, err)
	}
	scope := core.hookPermissionApprovalScope()
	granted := hookApprovalKey(t, hookApprovalInput(t, "Write", `{"file_path":"proof.txt","content":"first"}`, workspace))
	if !core.hookApprovals.allowed(scope, sessionID, granted) {
		t.Fatal("session grant was not recorded for the real session")
	}
	if err := core.Execute(context.Background(), contracts.Command{Kind: "session.delete", ID: sessionID}); err != nil {
		t.Fatal(err)
	}
	if core.hookPermissionSessionUsable(sessionID) {
		t.Fatal("deleted session still reports a usable approval memory")
	}
	core.pruneHookPermissionApprovals(scope)
	if core.hookApprovals.allowed(scope, sessionID, granted) {
		t.Fatal("deleted session kept its approval")
	}
}

// waitHookApprovalQuestion polls the published transcript for the pending
// permission question, mirroring how the desktop answers it.
func waitHookApprovalQuestion(t *testing.T, core *Engine, sessionID string) (*contracts.Question, bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		state, err := core.Snapshot(context.Background(), sessionID)
		if err == nil {
			for _, messages := range state.Messages {
				for _, message := range messages {
					for _, block := range message.Blocks {
						if block.Question != nil && len(block.Question.Pages) == 1 && block.Question.Pages[0].Header == hookPermissionHeader {
							return block.Question, true
						}
					}
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	return nil, false
}
