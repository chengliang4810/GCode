//go:build e2e

package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestDesktopLocalTeamWorkspaceKeepsDraftsPerTeam(t *testing.T) {
	t.Run("dark-narrow", func(t *testing.T) { testTeamWorkspaceDrafts(t, "dark", "900") })
	t.Run("light-wide", func(t *testing.T) { testTeamWorkspaceDrafts(t, "light", "1320") })
}

func testTeamWorkspaceDrafts(t *testing.T, appearance, width string) {
	binary, artifacts := testPaths(t)
	held := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = readRequestBody(r)
		w.Header().Set("Content-Type", "text/event-stream")
		select {
		case <-r.Context().Done():
			return
		case <-held:
		}
		writeTeamReviewFrame(w, nil, "stop")
	}))
	defer server.Close()

	data := filepath.Join(artifacts, "data")
	store, err := storage.Open(storage.Options{Directory: data})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionFixture(t, engine.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	execute := func(command contracts.Command) {
		t.Helper()
		if err := core.Execute(t.Context(), command); err != nil {
			t.Fatal(err)
		}
	}
	execute(contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: model.Provider{
		ID: "team-switch-fixture", Name: "Team switch fixture", Protocol: model.Chat, BaseURL: server.URL,
		Models: []model.Model{{ID: "model"}},
	}}})
	execute(contracts.Command{Kind: "session.create", Name: "First team conversation"})
	execute(contracts.Command{Kind: "session.create", Name: "Second team conversation"})
	snapshot, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var firstSession, secondSession string
	for _, session := range snapshot.Sessions {
		switch session.Title {
		case "First team conversation":
			firstSession = session.ID
		case "Second team conversation":
			secondSession = session.ID
		}
	}
	if firstSession == "" || secondSession == "" {
		t.Fatalf("fixture sessions missing: first=%q second=%q", firstSession, secondSession)
	}

	createPausedTeam := func(sessionID, name, memberName string) contracts.TeamRun {
		t.Helper()
		execute(contracts.Command{Kind: "team.create", SessionID: sessionID, Team: &contracts.TeamCommand{
			SessionID: sessionID,
			Name:      name,
			Goal:      "Keep this fixture paused.",
			Template: &contracts.TeamTemplate{ID: "native-switch", Name: name, Members: []contracts.TeamMemberDefinition{{
				Name: memberName, Role: "Reviewer", Prompt: "Complete your assigned review.",
			}}},
		}})
		snapshot, err := core.Snapshot(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, run := range snapshot.TeamRuns {
			if run.Name != name {
				continue
			}
			execute(contracts.Command{Kind: "team.pause", SessionID: sessionID, Team: &contracts.TeamCommand{TeamID: run.ID, SessionID: sessionID}})
			snapshot, err = core.Snapshot(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			for _, paused := range snapshot.TeamRuns {
				if paused.ID == run.ID {
					return paused
				}
			}
		}
		t.Fatalf("team %q missing", name)
		return contracts.TeamRun{}
	}

	first := createPausedTeam(firstSession, "First team", "First reviewer")
	second := createPausedTeam(secondSession, "Second team", "Second reviewer")
	close(held)
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}

	app := startApp(t, binary, artifacts, "native", data, "--local", "--appearance", appearance, "--language", "zh-CN", "--width", width, "--height", "960")
	app.act("back-to-conversations", "press", "")
	openTeam := func(sessionID string, run contracts.TeamRun) {
		t.Helper()
		app.act("sidebar-session:"+sessionID, "press", "")
		app.await("open workspace for "+run.Name, func() error {
			tree, err := app.client.tree()
			if err != nil {
				return err
			}
			node, err := tree.findKey("team-card-details:" + run.ID)
			if err != nil {
				return err
			}
			return app.client.call("act", map[string]string{"id": node.ID, "action": "press"}, nil)
		})
		app.awaitKeyPrefix("team-workspace:" + run.ID)
		if err := app.client.call("idle", map[string]int{"timeout": 1000}, nil); err != nil {
			t.Fatal(err)
		}
	}

	checkForm := func(recipient, draft string) error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		target, err := tree.findKey("team-direct-to")
		if err != nil {
			return err
		}
		message, err := tree.findKey("team-direct-message")
		if err != nil {
			return err
		}
		if target.Label != recipient || message.Value != draft {
			return fmt.Errorf("recipient %q, draft %q; want %q, %q", target.Label, message.Value, recipient, draft)
		}
		return nil
	}
	openTeam(firstSession, first)
	app.act("team-direct-to", "focus", "")
	app.act("team-direct-to", "press", "")
	recipientMenuKey := fmt.Sprintf("{%s}", first.Members[0].ID)
	app.await("the first team recipient menu opens", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		trigger, err := tree.findKey("team-direct-to")
		if err != nil {
			return err
		}
		if !slices.Contains(trigger.States, "expanded") {
			return fmt.Errorf("recipient menu is not expanded")
		}
		item, err := tree.findKey(recipientMenuKey)
		if err != nil {
			return err
		}
		if item.Role != "menuItemCheckBox" || item.Label != first.Members[0].Name || !slices.Contains(item.Actions, "press") {
			return fmt.Errorf("unexpected recipient menu item: label=%q role=%q actions=%v", item.Label, item.Role, item.Actions)
		}
		if item.Bounds.Width <= 0 || item.Bounds.Height <= 0 {
			return fmt.Errorf("recipient menu item %q has empty bounds: %+v", first.Members[0].Name, item.Bounds)
		}
		return nil
	})
	app.capture("team-recipient-choices")
	pressKey := func(key string) {
		t.Helper()
		if err := app.client.call("input", map[string]any{"events": []map[string]string{{"type": "key", "key": key}}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	pressKey("Escape")
	app.await("Escape returns focus to the recipient button", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		trigger, err := tree.findKey("team-direct-to")
		if err != nil {
			return err
		}
		if slices.Contains(trigger.States, "expanded") || tree.Focus != trigger.ID {
			return fmt.Errorf("recipient menu states %v, focus %q, expected %q", trigger.States, tree.Focus, trigger.ID)
		}
		return nil
	})
	pressKey("Enter")
	app.waitKey(recipientMenuKey)
	app.act(recipientMenuKey, "press", "")
	app.await("the first team recipient is selected", func() error {
		return checkForm(first.Members[0].Name, "")
	})
	const firstDraft = "Unsent review note for the first team"
	app.act("team-direct-message", "setValue", firstDraft)
	app.await("the first team has the selected recipient and draft", func() error {
		return checkForm(first.Members[0].Name, firstDraft)
	})
	app.capture("team-a-draft")

	app.act("workspace-close:team:"+first.ID, "press", "")
	openTeam(secondSession, second)
	app.capture("team-b-form")
	app.await("the second team opens with a separate form", func() error { return checkForm("所有成员", "") })

	app.act("team-direct-message", "setValue", "Send to the second team")
	app.act("team-direct-send", "press", "")
	app.await("the second team receives the new message", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		for _, node := range tree.Nodes {
			if strings.Contains(node.Label, "Send to the second team") {
				return nil
			}
		}
		return fmt.Errorf("accepted team message is not visible")
	})
	app.capture("team-b-message-sent")
	app.act("workspace-close:team:"+second.ID, "press", "")
	openTeam(firstSession, first)
	app.await("returning to the first team restores its unsent note and recipient", func() error {
		return checkForm(first.Members[0].Name, firstDraft)
	})
	app.capture("team-a-draft-restored")
}
