package remote

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gcode/internal/contracts"
	gcodehost "gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestAutomationBelongsToHostAfterClientDisconnect(t *testing.T) {
	started, release := make(chan struct{}, 1), make(chan struct{}, 1)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Scheduled host proof\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer provider.Close()
	defer close(release)
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := gcodehost.Open(gcodehost.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	state, _ := core.Snapshot(t.Context())
	settings := state.Settings
	settings.General.ThreadNamingModel = "first-message"
	if err = core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	if err = core.SaveProvider(t.Context(), contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: model.Provider{ID: "schedule", Name: "Fixture", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "model"}}}}}); err != nil {
		t.Fatal(err)
	}
	devices, token := testPairedDevices(t, hostauth.Admin)
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	defer host.Close()
	client, err := NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	job := contracts.Automation{Name: "Remote automation", Prompt: "Reply with host proof", Cron: "* * * * *", Once: true, Enabled: true, Timezone: "UTC"}
	job.ID = contracts.NewID("automation")
	if err = client.EditAutomation(t.Context(), contracts.EditAutomation{Action: contracts.SaveAutomation, Create: true, Automation: &job}); err != nil {
		t.Fatal(err)
	}
	state, err = client.Snapshot(t.Context())
	if err != nil || len(state.Automations) != 1 {
		t.Fatalf("remote projection: %v %+v", err, state.Automations)
	}
	select {
	case <-started:
	case <-time.After(75 * time.Second):
		t.Fatal("host did not start automation")
	}
	_ = client.Close()
	// Releasing the response proves closing the client did not cancel accepted work.
	release <- struct{}{}
	deadline := time.Now().Add(10 * time.Second)
	for {
		state, err = core.Snapshot(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(state.Sessions) == 1 && state.Sessions[0].LastOutcome == contracts.RunStatusCompleted && !state.Automations[0].Enabled {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("host did not settle: %+v", state.Automations)
		}
		time.Sleep(10 * time.Millisecond)
	}
	reconnected, err := NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer reconnected.Close()
	recovered, err := reconnected.Snapshot(t.Context())
	if err != nil || len(recovered.Sessions) != 1 || recovered.Sessions[0].LastOutcome != contracts.RunStatusCompleted || len(recovered.Automations) != 1 || recovered.Automations[0].LastSessionID != recovered.Sessions[0].ID {
		t.Fatalf("reconnect lost the scheduled conversation: %v %+v", err, recovered.Automations)
	}
}
