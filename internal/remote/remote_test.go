package remote

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"gcode/internal/contracts"
	gcodehost "gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestDisconnectDoesNotCancelHostTaskAndReconnectRestoresState(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	markStarted := sync.OnceFunc(func() { close(started) })
	unblock := sync.OnceFunc(func() { close(release) })
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		markStarted()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"host task completed\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer provider.Close()
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := gcodehost.Open(gcodehost.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	snapshot, err := core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	settings := snapshot.Settings
	settings.General.ThreadNamingModel = "first-message"
	if err := core.UpdateSettings(context.Background(), contracts.UpdateSettings{Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	config := model.Provider{ID: "test", Name: "Test", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "model"}}}
	if err := core.SaveProvider(context.Background(), contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: config}}); err != nil {
		t.Fatal(err)
	}
	devices, token := testPairedDevices(t, hostauth.Admin)
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	defer host.Close()
	anonymous, err := http.NewRequestWithContext(t.Context(), http.MethodGet, host.URL+"/v1/snapshot", nil)
	if err != nil {
		t.Fatal(err)
	}
	anonymous.Header.Set(ProtocolHeader, strconv.Itoa(ProtocolVersion))
	unauthorized, err := http.DefaultClient.Do(anonymous)
	if err != nil {
		t.Fatal(err)
	}
	_ = unauthorized.Body.Close()
	if unauthorized.StatusCode != 401 {
		t.Fatalf("unauthenticated request answered %d", unauthorized.StatusCode)
	}
	client, err := NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	defer unblock()
	events, err := client.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first := <-events
	if first.Snapshot == nil || first.Snapshot.Runtime == nil || !first.Snapshot.Runtime.Remote {
		t.Fatal("missing initial authoritative snapshot")
	}
	err = client.SendMessage(ctx, contracts.SendMessage{Text: "Work on the host", ModelID: "test/model", RequestID: "remote-request"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("host task did not start")
	}
	cancel()
	_ = client.Close()
	unblock()
	deadline := time.After(5 * time.Second)
	for {
		state, _ := core.Snapshot(context.Background())
		if len(state.Runs) > 0 && state.Runs[0].Status == "completed" {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("host run ended incorrectly: %+v", state.Runs)
		case <-time.After(10 * time.Millisecond):
		}
	}
	reconnected, err := NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer reconnected.Close()
	state, err := reconnected.Bootstrap(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Sessions) != 1 || state.Runs[0].Status != "completed" {
		t.Fatal("reconnect lost host result")
	}
	target := t.TempDir()
	if err := reconnected.ChangeStorage(context.Background(), contracts.ChangeStorage{Path: target}); err != nil {
		t.Fatal(err)
	}
	state, _ = reconnected.Snapshot(context.Background())
	if state.Runtime.PendingDirectory != target {
		t.Fatal("remote settings did not update the host's pending data directory")
	}
}
