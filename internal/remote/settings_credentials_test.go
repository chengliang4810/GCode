package remote

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
)

func TestSettingsViewsOmitSearchTokenAndHookHeaders(t *testing.T) {
	home := t.TempDir()
	core := revisionEngine(t, home)
	client := revisionHost(t, core).client
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	const token = "search-value-6940"
	const header = "hook-value-4856"
	check := func(label string, s contracts.Settings) {
		t.Helper()
		data, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), token) || strings.Contains(string(data), header) {
			t.Errorf("%s contains credentials", label)
		}
	}
	local, err := core.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	remote, err := client.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	receive := func(label string, ch <-chan contracts.Event, s contracts.Snapshot, revision uint64) contracts.Snapshot {
		t.Helper()
		timer := time.NewTimer(8 * time.Second)
		defer timer.Stop()
		for s.Settings.Revision < revision {
			select {
			case event, ok := <-ch:
				if !ok {
					t.Fatalf("%s closed", label)
				}
				var err error
				s, _, err = contracts.FoldEvent(s, event)
				if err != nil {
					t.Fatal(err)
				}
				check(label, s.Settings)
			case <-timer.C:
				t.Fatalf("%s: missing revision %d", label, revision)
			}
		}
		return s
	}
	s1 := receive("local snapshot", local, contracts.Snapshot{}, 1)
	s2 := receive("remote snapshot", remote, contracts.Snapshot{}, 1)
	s := s1.Settings
	s.General.WebSearch = contracts.WebSearchSettings{Enabled: true, Endpoint: "https://search.example", Token: token}
	s.Hooks = []contracts.HookRule{{ID: "notify", Type: "http", Event: contracts.HookStop, URL: "https://example.test/notify", Headers: map[string]string{"Authorization": "Bearer " + header}}}
	if err := client.UpdateSettings(ctx, contracts.UpdateSettings{Settings: &s}); err != nil {
		t.Fatal(err)
	}
	receive("local revision", local, s1, 2)
	receive("remote revision", remote, s2, 2)
	localState, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	check("local read", localState.Settings)
	remoteState, err := client.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	check("remote read", remoteState.Settings)
	var conflict *SettingsConflict
	if err := client.UpdateSettings(ctx, contracts.UpdateSettings{Settings: &s2.Settings}); !errors.As(err, &conflict) {
		t.Fatalf("conflict = %v", err)
	}
	check("conflict", conflict.Current)
	cancel()
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := revisionEngine(t, home).Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	check("reopened", reopened.Settings)
}
