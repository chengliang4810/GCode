package engine

import (
	"context"
	"encoding/json"
	sessionstore "gcode/internal/session/store"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestFirstMessageTitlesAnExistingConversationInTheAcceptedRunFrame(t *testing.T) {
	core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goalResponse(w, model.Chat, "Done", nil, true)
	}))
	state := waitForProjectFiles(t, core)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	events, err := core.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	view := *waitTitleEvent(t, ctx, events, "snapshot", "", nil).Snapshot
	if err := core.CreateSession(ctx, contracts.CreateSession{ProjectID: state.Projects[0].ID}); err != nil {
		t.Fatal(err)
	}
	waitTitleEvent(t, ctx, events, "session.created", "", &view)
	created := view.Sessions[0]
	if !created.TitlePlaceholder {
		t.Fatalf("a fresh conversation already has a title: %+v", created)
	}

	send := contracts.SendMessage{Send: &contracts.SendRequest{
		SessionID: created.ID, Text: "Rejected message must not become a title",
	}}
	indexPath := filepath.Join(core.storage.ConfigDirectory(), "engine.json")
	backup := indexPath + ".title-test"
	if err := os.Rename(indexPath, backup); err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if err := os.Rename(backup, indexPath); err != nil {
				t.Fatal(err)
			}
		}()
		if err := os.Mkdir(indexPath, 0700); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := os.Remove(indexPath); err != nil {
				t.Error(err)
			}
		}()
		if err := send.Apply(ctx, core); err == nil {
			t.Fatal("host accepted a turn it could not save")
		}
		retried, err := core.Snapshot(ctx, created.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got := retried.Sessions[0]; got.Title != created.Title || !got.TitlePlaceholder || len(retried.Messages[created.ID]) != 0 {
			t.Fatalf("a rejected first message changed the title or transcript: %+v", got)
		}
	}()

	want := strings.Repeat("测", 48)
	send.Send.Text = "  " + want + "试  "
	if err := send.Apply(ctx, core); err != nil {
		t.Fatal(err)
	}
	waitTitleEvent(t, ctx, events, "run.started", created.ID, &view)
	if got := view.Sessions[0]; got.Title != want || got.TitlePlaceholder {
		t.Fatalf("run.started did not deliver the initial title: %+v", got)
	}
	if len(view.Messages) != 0 {
		t.Fatal("the session-summary subscriber received a message body")
	}
	core.mu.Lock()
	data, err := os.ReadFile(indexPath)
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	var onDisk sessionstore.Index
	if err := json.Unmarshal(data, &onDisk); err != nil {
		t.Fatal(err)
	}
	if got := onDisk.Snapshot.Sessions[0]; got.Title != want || got.TitlePlaceholder {
		t.Fatalf("the accepted run did not save its actual title: %+v", got)
	}
}

func TestFirstSendKeepsActualTitlesAndTitlesAnInitialGoal(t *testing.T) {
	for _, tc := range []struct {
		name, createTitle, rename, text, want string
	}{
		{name: "explicit placeholder spelling", createTitle: "New conversation", text: "First message", want: "New conversation"},
		{name: "manual rename", rename: "New conversation", text: "First message", want: "New conversation"},
		{name: "goal objective", text: "/goal Check the workspace", want: "Check the workspace"},
		{name: "named goal conversation", createTitle: "Keeping this title", text: "/goal Check the workspace", want: "Keeping this title"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			core, _ := goalTestCore(t, model.Chat, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				goalResponse(w, model.Chat, "Done", nil, true)
			}))
			if err := core.CreateSession(t.Context(), contracts.CreateSession{Name: tc.createTitle}); err != nil {
				t.Fatal(err)
			}
			state, err := core.Snapshot(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			id := state.Sessions[0].ID
			if tc.rename != "" {
				if err := core.UpdateSession(t.Context(), contracts.UpdateSession{Session: &contracts.SessionUpdate{ID: id, Title: &tc.rename}}); err != nil {
					t.Fatal(err)
				}
			}
			if err := core.SendMessage(t.Context(), contracts.SendMessage{Send: &contracts.SendRequest{
				SessionID: id, Text: tc.text,
			}}); err != nil {
				t.Fatal(err)
			}
			state, err = core.Snapshot(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if got := state.Sessions[0]; got.Title != tc.want || got.TitlePlaceholder {
				t.Fatalf("title = %q, placeholder = %v; want actual title %q", got.Title, got.TitlePlaceholder, tc.want)
			}
		})
	}
}

func waitTitleEvent(t *testing.T, ctx context.Context, events <-chan contracts.Event, kind contracts.EventKind, sessionID string, view *contracts.Snapshot) contracts.Event {
	t.Helper()
	for {
		select {
		case event, ok := <-events:
			if !ok {
				t.Fatalf("subscription closed while waiting for %s", kind)
			}
			if view != nil {
				next, _, err := contracts.FoldEvent(*view, event)
				if err != nil {
					t.Fatalf("fold %s: %v", event.Kind, err)
				}
				*view = next
			}
			if event.Kind == kind && (sessionID == "" || event.SessionID == sessionID) {
				return event
			}
		case <-ctx.Done():
			t.Fatalf("waiting for %s: %v", kind, ctx.Err())
		}
	}
}
