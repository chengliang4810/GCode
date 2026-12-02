package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/remote"
)

func TestTeamRemoteClientDisconnectDoesNotCancelHostWork(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if calls.Add(1) == 1 {
			close(started)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		subagentText(w, model.Chat, "Remote team lead continued on its host")
	}))
	defer provider.Close()
	core := openStorageTestCore(t, t.TempDir())
	defer core.Close()
	ctx := t.Context()
	if err := core.Execute(ctx, contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: model.Provider{
		ID: "team-remote", Name: "Remote team fixture", Protocol: model.Chat, BaseURL: provider.URL,
		Models: []model.Model{{ID: "test"}},
	}}}); err != nil {
		t.Fatal(err)
	}
	core.mu.Lock()
	lead := newTestSession(t, core, "", "Remote team lead")
	lead.ModelID = "team-remote/test"
	core.state.Sessions[core.sessionIndex(lead.ID)] = lead
	err := core.persistLocked(lead.ID)
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	devices, err := remote.OpenDevices(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	code, _, err := devices.IssueCode()
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := devices.Pair(code, "team lifecycle fixture")
	if err != nil {
		t.Fatal(err)
	}
	handler, err := (remote.Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	defer host.Close()
	client, err := remote.NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	streamCtx, cancelStream := context.WithCancel(ctx)
	defer cancelStream()
	events, err := client.Subscribe(streamCtx, lead.ID)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-events:
		if event.Snapshot == nil {
			t.Fatal("remote subscriber did not receive an initial snapshot")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("remote subscriber could not connect")
	}
	if err := client.Execute(ctx, contracts.Command{Kind: "team.create", SessionID: lead.ID, Team: &contracts.TeamCommand{
		SessionID: lead.ID, Name: "Remote team", Goal: "Check how the remote team works",
	}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("host did not start the team's lead")
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	cancelStream()
	close(release)
	waitIdle(t, core, lead.ID)
	reconnected, err := remote.NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer reconnected.Close()
	state, err := reconnected.Snapshot(ctx, lead.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.TeamRuns) != 1 || state.TeamRuns[0].Name != "Remote team" ||
		!teamsTestContainsText(state.Messages[lead.ID], "Remote team lead continued on its host") {
		t.Fatalf("reconnect did not return the team and result: %+v", state.TeamRuns)
	}
}

func teamsTestContainsText(messages []contracts.Message, text string) bool {
	for _, message := range messages {
		if contracts.MessageText(message) == text {
			return true
		}
	}
	return false
}
