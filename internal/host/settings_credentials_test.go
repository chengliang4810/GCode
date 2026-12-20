package host

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestHeadersFollowOnlyTheirConfiguredHookTargets(t *testing.T) {
	var hooks, calls atomic.Int32
	target := func() string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/hook" {
				http.NotFound(w, r)
				t.Error("unexpected URL")
				return
			}
			count := hooks.Add(1)
			secret := "Bearer hook"
			fmt.Fprint(w, "{}")
			if count == 2 || count == 4 {
				secret = ""
			}
			if r.Header.Get("Authorization") != secret {
				t.Errorf("unexpected credential on %s request %d", r.URL.Path, count)
			}
		}))
		t.Cleanup(srv.Close)
		return srv.URL
	}
	first, second := target(), target()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		goalResponse(w, model.Chat, "Checked", nil, true)
	}))
	defer provider.Close()
	home := t.TempDir()
	core := openStoredCore(t, home)
	defer func() { _ = core.Close() }()
	if err := core.SaveProvider(t.Context(), contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: model.Provider{ID: "local", Name: "Local", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "assistant"}}}}}); err != nil {
		t.Fatal(err)
	}
	save := func(s contracts.Settings) contracts.Settings {
		t.Helper()
		if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &s}); err != nil {
			t.Fatal(err)
		}
		return currentSettings(t, core)
	}
	setKeys := func(s *contracts.Settings) {
		s.Hooks[0].Headers = map[string]string{"Authorization": "Bearer hook"}
	}
	run := func(n int32) {
		t.Helper()
		s := currentSettings(t, core)
		want := n == 1 || n == 3
		if s.Hooks[0].HasHeaders != want || len(s.Hooks[0].Headers) > 0 {
			t.Fatal("incorrect credential state")
		}
		if err := core.SendMessage(t.Context(), contracts.SendMessage{Text: "Check", ModelID: "local/assistant"}); err != nil {
			t.Fatal(err)
		}
		waitSubagentState(t, core, func(s contracts.Snapshot) bool { return len(s.Runs) == int(n) && runsFinished(s) })
		if hooks.Load() != n || calls.Load() != n {
			t.Fatalf("step %d: hook=%d model=%d", n, hooks.Load(), calls.Load())
		}
	}
	s := currentSettings(t, core)
	s.General.ThreadNamingModel = "first-message"
	s.Hooks = []contracts.HookRule{{ID: "request", Type: "http", URL: first + "/hook", Event: contracts.HookUserPromptSubmit, Enabled: true}}
	setKeys(&s)
	s = save(s)
	s.General.CompactMode = !s.General.CompactMode
	save(s)
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openStoredCore(t, home)
	run(1)
	s = currentSettings(t, core)
	s.Hooks[0].URL = second + "/hook"
	s = save(s)
	run(2)
	setKeys(&s)
	s = save(s)
	run(3)
	s.Hooks[0].HasHeaders = false
	save(s)
	run(4)
}
