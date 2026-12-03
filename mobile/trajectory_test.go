package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/remote"
)

func TestMobileCallTrajectoryReadOnlySheet(t *testing.T) {
	for _, tc := range []struct {
		name string
		dark bool
	}{{name: "light"}, {name: "dark", dark: true}} {
		t.Run(tc.name, func(t *testing.T) {
			const private = "private-error-fixture"
			a, requests := trajectoryFixture(t, func(request int, w http.ResponseWriter) {
				if request == 2 {
					http.Error(w, private, http.StatusBadGateway)
					return
				}
				duration := int64(61999)
				calls := []contracts.ModelCallSummary{{
					ID: "call", Attempt: 2, ModelID: "test-model", Provider: "Test provider", Source: "main",
					Status: contracts.ModelCallFailed, HTTPStatus: 429, DurationMS: &duration,
					Usage: &model.Usage{Known: true, Input: 24, Output: 3},
				}}
				if request == 3 {
					calls = calls[:0]
				}
				_ = json.NewEncoder(w).Encode(contracts.ModelTrajectorySummary{SessionID: "transcript", Calls: calls})
			})
			var panel trajectoryPanel
			a.language = "en"
			position := a.conversationNavigation(a.openSession)
			position.draft = "keep my draft"
			if a.callTrajectoryAvailable(a.openSession) {
				t.Fatal("trajectory must be hidden by default")
			}
			a.openCallTrajectory(&panel, a.openSession)
			if panel.open || requests.Load() != 0 {
				t.Fatal("disabled trajectory started a read")
			}
			a.link.mirror.state.Settings.General.CallTrajectoryEnabled = true
			if !a.callTrajectoryAvailable(a.openSession) || a.callTrajectoryAvailable("other") {
				t.Fatal("trajectory action must be scoped to the active conversation")
			}
			a.openCallTrajectory(&panel, a.openSession)
			tt := ui.NewTesterWith(func(c *ui.Context) { a.callTrajectorySheet(c, a.phoneTokens(c), &panel) },
				320, 480, ui.TesterOptions{Dark: tc.dark})
			tt.Frame()
			tt.Advance(500 * time.Millisecond)
			text := strings.Join(tt.Texts(), "\n")
			for _, want := range []string{"Call trajectory", "test-model", "Test provider", "Failed", "HTTP 429",
				"Main conversation", "Time taken 1m 01s", "Attempt 2", "Input Token 24", "Output Token 3"} {
				if !strings.Contains(text, want) {
					t.Errorf("320 DIP sheet missing %q: %s", want, text)
				}
			}
			if strings.Contains(text, "cached 0") {
				t.Error("unreported cache usage displayed as measured zero")
			}
			refresh := func() {
				t.Helper()
				if err := tt.Click("Refresh"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			refresh()
			text = strings.Join(tt.Texts(), "\n")
			if strings.Contains(text, private) || !strings.Contains(text, "Refresh failed") || !strings.Contains(text, "test-model") {
				t.Fatal("failed refresh did not retain the summary and hide the host's error text")
			}
			refresh()
			if !tt.HasText("No recorded model calls") || requests.Load() != 3 {
				t.Fatalf("empty state or request count = %v, %v", tt.Texts(), requests.Load())
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if panel.open || panel.owner != nil || a.openSession != "transcript" || position.draft != "keep my draft" {
				t.Fatal("dismissal retained diagnostics or changed the underlying conversation")
			}
		})
	}
}

func TestMobileCallTrajectoryDropsObsoleteRead(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*app)
	}{
		{name: "setting disabled", change: func(a *app) { a.link.mirror.state.Settings.General.CallTrajectoryEnabled = false }},
		{name: "conversation switched", change: func(a *app) { a.openSession = "other" }},
		{name: "host switched", change: func(a *app) { a.link = newLink() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := trajectoryFixture(t, nil)
			a.link.mirror.state.Settings.General.CallTrajectoryEnabled = true
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			request := &trajectoryRead{cancel: cancel}
			panel := trajectoryPanel{open: true, owner: a.link, client: a.link.client, sessionID: a.openSession, request: request}
			tc.change(a)
			a.finishCallTrajectory(&panel, request, contracts.ModelTrajectorySummary{SessionID: "transcript"}, nil)
			if ctx.Err() == nil || panel.open || panel.data.SessionID != "" {
				t.Fatal("obsolete trajectory was applied instead of being cancelled and cleared")
			}
		})
	}
}

func trajectoryFixture(t *testing.T, reply func(int, http.ResponseWriter)) (*app, *atomic.Int32) {
	t.Helper()
	var requested atomic.Int32
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/model-trajectory/summary" || r.URL.RawQuery != "sessionId=transcript" {
			t.Errorf("unexpected trajectory request %s %s", r.Method, r.URL.RequestURI())
			w.WriteHeader(http.StatusNotFound)
			return
		}
		request := requested.Add(1)
		if reply != nil {
			reply(int(request), w)
		}
	}))
	t.Cleanup(host.Close)
	client, err := remote.NewClient(host.URL, strings.Repeat("x", 24))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	a := newApp()
	a.screen, a.openSession = screenTranscript, "transcript"
	a.link.phase, a.link.client, a.link.conn = phaseLive, client, t.Context()
	a.link.mirror.state.Sessions = []contracts.Session{{ID: a.openSession}}
	return a, &requested
}
