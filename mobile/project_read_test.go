package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/remote"
)

func TestMarkProjectReadSendsOnlyUnreadConversationsInThatProject(t *testing.T) {
	commands := make(chan contracts.UpdateSession, 10)
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var submission struct {
			CommandID string
			Command   struct {
				Kind string
				contracts.UpdateSession
			}
		}
		if r.Method != http.MethodPost || r.URL.Path != "/v1/commands" || json.NewDecoder(r.Body).Decode(&submission) != nil {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		if submission.Command.Kind != "session.update" {
			t.Errorf("unexpected request: %s", submission.Command.Kind)
		}
		commands <- submission.Command.UpdateSession
		writeCommandAccepted(w, submission.CommandID)
	}))
	defer host.Close()
	client, err := remote.NewClient(host.URL, strings.Repeat("x", 24))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	a := newApp()
	a.projectQuery.Set("visible")
	a.link.client = client
	a.link.mirror.state = contracts.Snapshot{
		Projects: []contracts.Project{{ID: "target"}, {ID: "other"}},
		Sessions: []contracts.Session{
			{ID: "visible", Title: "Visible", ProjectID: "target", Unread: true},
			{ID: "hidden", Title: "Hidden by search", ProjectID: "target", Unread: true},
			{ID: "read", ProjectID: "target"},
			{ID: "archived", ProjectID: "target", Unread: true, Archived: true},
			{ID: "other", ProjectID: "other", Unread: true},
			{ID: "unassigned", Unread: true},
		},
	}
	if err := a.link.markProjectRead(t.Context(), "target"); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for len(commands) > 0 {
		command := <-commands
		if command.Session == nil || command.Session.Unread == nil || *command.Session.Unread {
			t.Fatalf("expected an update clearing unread, got %+v", command)
		}
		ids = append(ids, command.Session.ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"hidden", "visible"}) {
		t.Fatalf("marked conversations %v", ids)
	}
	if session, _ := a.link.session("visible"); !session.Unread {
		t.Fatal("client must wait for the host event to update its mirror")
	}
}
