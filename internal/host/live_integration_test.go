package host

import (
	"context"
	"encoding/json"
	"gcode/internal/agent"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/storage"
	"gcode/internal/testenv"
)

func TestLiveUnifiedShellUsesHostRuntime(t *testing.T) {

	script, command, shell := "verify.sh", "source ./verify.sh", "Bash"
	body := `printf 'Bash|%s|%s' "$BASH_VERSION" "$(pwd -W 2>/dev/null || pwd)" > shell-proof.txt`
	if agent.DetectShell().Name != "bash" {
		script, command, shell = "", `[IO.File]::WriteAllText((Join-Path $PWD 'shell-proof.txt'), "PowerShell|$($PSVersionTable.PSVersion)|$PWD")`, "PowerShell"
	}
	prompt := "Call shell with command `" + command + "` exactly once. The command writes a file. Empty stdout means success. Do not read or verify the file. Immediately after the shell call reply with exactly GCODE_HOST_SHELL_OK as plain text."
	workspace := liveWorkspace(t)
	if script != "" {
		if err := os.WriteFile(filepath.Join(workspace, script), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	calls, reply, _, _ := liveToolRun(t, workspace, prompt, command)
	for _, call := range calls {
		if call != "shell" {
			t.Fatalf("unexpected tool: %s", call)
		}
	}
	if len(calls) == 0 || !strings.Contains(reply, "GCODE_HOST_SHELL_OK") {
		t.Fatalf("incomplete shell round trip: %v reply=%q", calls, reply)
	}
	proof, err := os.ReadFile(filepath.Join(workspace, "shell-proof.txt"))
	parts := strings.SplitN(strings.TrimPrefix(string(proof), "\ufeff"), "|", 3)
	if err != nil || len(parts) != 3 || parts[0] != shell || parts[1] == "" {
		t.Fatalf("host shell proof is invalid: %q, %v", proof, err)
	}
	expected, err := os.Stat(workspace)
	if err != nil {
		t.Fatal(err)
	}
	reported, err := os.Stat(filepath.FromSlash(strings.TrimSpace(parts[2])))
	if err != nil || !os.SameFile(expected, reported) {
		t.Fatalf("shell ran in %q, want %q: %v", parts[2], workspace, err)
	}
}

func TestLiveModelToolRoundTrip(t *testing.T) {
	const prompt = `Call the write tool with {"path":"gcode-live-proof.txt","content":"GCODE_REAL_MODEL_OK\n"} including the trailing LF. Next call read with {"path":"gcode-live-proof.txt"}. Then reply with exactly GCODE_LIVE_OK as plain text. Do not use other tools.`
	started := time.Now()
	workspace := liveWorkspace(t)
	calls, reply, run, totals := liveToolRun(t, workspace, prompt, "")
	if len(calls) < 2 || calls[0] != "write" || calls[1] != "read" || !strings.Contains(reply, "GCODE_LIVE_OK") {
		t.Fatalf("incomplete tool round trip: %v reply=%q", calls, reply)
	}
	proof, err := os.ReadFile(filepath.Join(workspace, "gcode-live-proof.txt"))
	if err != nil || string(proof) != "GCODE_REAL_MODEL_OK\n" {
		t.Fatalf("real file verification failed: %q, %v", proof, err)
	}
	report := struct {
		Model          string   `json:"model"`
		Status         string   `json:"status"`
		Tools          []string `json:"tools"`
		Proof          string   `json:"proof"`
		Reply          string   `json:"reply"`
		InputTokens    int64    `json:"inputTokens"`
		OutputTokens   int64    `json:"outputTokens"`
		ElapsedSeconds float64  `json:"elapsedSeconds"`
	}{os.Getenv("GCODE_LIVE_MODEL"), run.Status, calls, string(proof), reply, totals.Input, totals.Output, time.Since(started).Seconds()}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	t.Log(string(data))
	if path := os.Getenv("GCODE_LIVE_REPORT"); path != "" {
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func liveWorkspace(t *testing.T) string {
	t.Helper()
	workspace := filepath.Join(t.TempDir(), "工作 目录")
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	return workspace
}

func liveToolScope(t *testing.T, command string) contracts.HookRule {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Name string                                  `json:"tool_name"`
			Args struct{ Command, Path, Content string } `json:"tool_input"`
		}
		err := json.NewDecoder(r.Body).Decode(&input)
		if input.Name == "write" {
			t.Logf("model write size=%d trailing LF=%t", len(input.Args.Content), strings.HasSuffix(input.Args.Content, "\n"))
		}
		allowed := command != "" && input.Name == "shell" && input.Args.Command == command
		if command == "" {
			allowed = (input.Name == "write" || input.Name == "read") && input.Args.Path == "gcode-live-proof.txt"
		}
		w.Header().Set("Content-Type", "application/json")
		if err != nil || !allowed {
			t.Logf("unexpected model tool: %q", input.Name)
			_, _ = w.Write([]byte(`{"continue":false,"stopReason":"Tool outside live test scope"}`))
			return
		}
		_, _ = w.Write([]byte("{}"))
	}))
	t.Cleanup(server.Close)
	return contracts.HookRule{ID: "verify-tools", Enabled: true, Event: contracts.HookPreToolUse, Type: "http", URL: server.URL, OnFailure: "block"}
}

func liveToolRun(t *testing.T, workspace, prompt, command string) ([]string, string, contracts.Run, contracts.ModelRequestTotals) {
	t.Helper()
	baseURL, key, modelID := testenv.LiveModel(t)
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openTestHost(t, Options{Storage: store})
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	defer core.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	settings := currentSettings(t, core)
	settings.Hooks = []contracts.HookRule{liveToolScope(t, command)}
	if err := core.UpdateSettings(ctx, contracts.UpdateSettings{Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	config := model.Provider{ID: "live", Name: "Live endpoint", Protocol: model.Chat, BaseURL: baseURL, APIKey: key, Models: []model.Model{{ID: modelID, MaxOutput: 2048}}}
	if err = core.SaveProvider(ctx, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: config}}); err != nil {
		t.Fatal(err)
	}
	if err = core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: workspace, Name: "Live verification"}}); err != nil {
		t.Fatal(err)
	}
	initial, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	updates, err := core.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = core.SendMessage(ctx, contracts.SendMessage{RequestID: "live-model-check", ProjectID: initial.Projects[0].ID, ModelID: "live/" + modelID, Text: prompt}); err != nil {
		t.Fatal(err)
	}
	sessionID := ""
	for sessionID == "" {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case event, ok := <-updates:
			if !ok {
				t.Fatal("host stopped before completion")
			}
			if event.Kind == contracts.EventRunFinished {
				sessionID = event.SessionID
			}
		}
	}
	snapshot, err := core.Snapshot(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Runs) != 1 || snapshot.Runs[0].Status != "completed" {
		t.Fatalf("unexpected live run: %+v", snapshot.Runs)
	}
	run := snapshot.Runs[0]
	if run.SessionID != strings.ToLower(run.SessionID) {
		t.Fatalf("conversation ID is not lowercase: %s", run.SessionID)
	}
	var calls []string
	var reply strings.Builder
	for _, message := range snapshot.Messages[sessionID] {
		for _, b := range message.Blocks {
			if tool := b.Tool; tool != nil {
				if tool.Status != "completed" || tool.IsError {
					t.Fatalf("%s did not complete: %s", tool.Name, tool.Output)
				}
				calls = append(calls, tool.Name)
			}
			if message.Role == "assistant" && b.Kind == "text" {
				reply.WriteString(b.Text)
			}
		}
	}
	return calls, reply.String(), run, snapshot.Metrics[sessionID].Summary.Totals
}
