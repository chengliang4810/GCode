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

func TestCredentialsFollowOnlyTheirConfiguredSearchAndHookTargets(t *testing.T) {
	var searches, hooks, calls atomic.Int32
	target := func() string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var count int32
			var secret string
			switch r.URL.Path {
			case "/search":
				count = searches.Add(1)
				secret = "Bearer search"
				fmt.Fprint(w, `{"results":[{"title":"OK","url":"https://example.org/"}]}`)
			case "/hook":
				count = hooks.Add(1)
				secret = "Bearer hook"
				fmt.Fprint(w, "{}")
			default:
				http.NotFound(w, r)
				t.Error("unexpected URL")
				return
			}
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
		if calls.Add(1)%2 == 1 {
			goalResponse(w, model.Chat, "", &model.Call{ID: "search", Name: "web_search", Arguments: `{"query":"details"}`}, true)
			return
		}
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
		s.General.WebSearch.Token = "search"
		s.Hooks[0].Headers = map[string]string{"Authorization": "Bearer hook"}
	}
	run := func(n int32) {
		t.Helper()
		s := currentSettings(t, core)
		want := n == 1 || n == 3
		if s.General.WebSearch.HasToken != want || s.Hooks[0].HasHeaders != want || s.General.WebSearch.Token != "" || len(s.Hooks[0].Headers) > 0 {
			t.Fatal("incorrect credential state")
		}
		if err := core.SendMessage(t.Context(), contracts.SendMessage{Text: "Search", ModelID: "local/assistant"}); err != nil {
			t.Fatal(err)
		}
		waitSubagentState(t, core, func(s contracts.Snapshot) bool { return len(s.Runs) == int(n) && runsFinished(s) })
		if searches.Load() != n || hooks.Load() != n || calls.Load() != n*2 {
			t.Fatalf("step %d: search=%d hook=%d model=%d", n, searches.Load(), hooks.Load(), calls.Load())
		}
	}
	s := currentSettings(t, core)
	s.General.ThreadNamingModel = "first-message"
	s.General.WebSearch = contracts.WebSearchSettings{Enabled: true, Endpoint: first}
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
	s.General.WebSearch.Endpoint = second
	s.Hooks[0].URL = second + "/hook"
	s = save(s)
	run(2)
	setKeys(&s)
	s = save(s)
	run(3)
	s.General.WebSearch.HasToken = false
	s.Hooks[0].HasHeaders = false
	save(s)
	run(4)
}
