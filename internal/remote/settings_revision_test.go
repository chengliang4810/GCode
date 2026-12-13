package remote

import (
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/storage"
)

func revisionHost(t *testing.T, core *engine.Engine) *commandHost {
	t.Helper()
	devices, token := testPairedDevices(t, ScopeAdmin)
	return startCommandHost(t, Server{Core: core, Devices: devices}, nil, nil, token)
}

func revisionEngine(t *testing.T, home string) *engine.Engine {
	t.Helper()
	store, err := storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	core, err := engine.Open(engine.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := core.Close(); err != nil {
			t.Error(err)
		}
	})
	return core
}

func TestSettingsUpdatesUseAnAtomicDomainRevision(t *testing.T) {
	home := t.TempDir()
	core := revisionEngine(t, home)
	// Separate listeners also have separate command ledgers. Only the core
	// can serialize the two writes against the same local desktop.
	hosts := []*commandHost{revisionHost(t, core), revisionHost(t, core)}
	var edits [2]contracts.CommandSubmission
	for i, host := range hosts {
		snapshot, err := host.client.Snapshot(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		snapshot.Settings.SidebarWidth = float64(300 + i)
		edits[i] = contracts.CommandSubmission{
			CommandID: "edit", ExpectedRevision: 1,
			Command: contracts.Command{Kind: "settings.update", Settings: &snapshot.Settings},
		}
	}
	// Unrelated state changes must not invalidate either settings draft.
	if err := core.Execute(t.Context(), contracts.Command{Kind: "group.create", Text: "other"}); err != nil {
		t.Fatal(err)
	}
	var status [2]int
	var replies [2]map[string]any
	var wg sync.WaitGroup
	for i, host := range hosts {
		wg.Go(func() {
			var err error
			status[i], replies[i], err = host.post(edits[i])
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	winner := 0
	if status[1] == http.StatusAccepted {
		winner = 1
	}
	loser := 1 - winner
	if status[winner] != http.StatusAccepted || status[loser] != http.StatusConflict || replies[loser]["error"] != "stale-revision" {
		t.Fatalf("concurrent saves = %v, errors = %v / %v", status, replies[0]["error"], replies[1]["error"])
	}
	width := edits[winner].Command.Settings.SidebarWidth
	for i, host := range hosts {
		code, reply := host.submit(t, edits[i])
		if code != http.StatusOK || reply["replayed"] != true || reply["ok"] != (i == winner) {
			t.Fatalf("replay %d = %d, ok=%v, error=%v", i, code, reply["ok"], reply["error"])
		}
		if i == loser {
			checkConflictPatch(t, replies[i], width)
			checkConflictPatch(t, reply, width)
		}
	}
	changed := edits[winner]
	changed.ExpectedRevision++
	if status, body := hosts[winner].submit(t, changed); status != http.StatusConflict || body["error"] != "command-id-conflict" {
		t.Fatalf("reused id with a different precondition: %d, %v", status, body["error"])
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := revisionHost(t, revisionEngine(t, home))
	if code, reply := reopened.submit(t, edits[loser]); code != http.StatusConflict || reply["error"] != "stale-revision" {
		t.Fatalf("stale edit after restart: %d, %v", code, reply["error"])
	}
}

func checkConflictPatch(t *testing.T, reply map[string]any, width float64) {
	t.Helper()
	data, err := json.Marshal(reply["patch"])
	if err != nil {
		t.Fatal(err)
	}
	var patch contracts.DomainPatch
	var current contracts.Settings
	if json.Unmarshal(data, &patch) != nil || patch.Domain != contracts.DomainSettings ||
		json.Unmarshal(patch.Value, &current) != nil || current.SidebarWidth != width {
		t.Fatal("conflict did not return the winning settings")
	}
}

func TestSettingsClientRetainsDraftRevision(t *testing.T) {
	host := revisionHost(t, revisionEngine(t, t.TempDir()))
	edit, err := host.client.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	old := edit.Settings
	edit.Settings.SidebarWidth = 333
	command := contracts.Command{Kind: "settings.update", Settings: &edit.Settings}
	if code, _ := host.submit(t, contracts.CommandSubmission{CommandID: "no-base", Command: command}); code != http.StatusBadRequest {
		t.Fatalf("save without an explicit precondition returned %d", code)
	}
	if err := host.client.Execute(t.Context(), command); err != nil {
		t.Fatal(err)
	}
	if _, err := host.client.Snapshot(t.Context()); err != nil {
		t.Fatal(err)
	}
	old.FilesWidth = 321
	stale := contracts.Command{Kind: "settings.update", Settings: &old}
	var conflict *SettingsConflict
	for range 2 {
		err = host.client.ExecuteWithID(t.Context(), "old", stale)
		if !errors.Is(err, contracts.ErrSettingsChanged) || !errors.As(err, &conflict) ||
			conflict.Current.SidebarWidth != 333 || conflict.Current.Revision != old.Revision+1 {
			t.Fatalf("stale draft did not return a usable conflict: %v", err)
		}
	}
	reviewed := conflict.Current
	reviewed.FilesWidth = 321
	if err := host.client.Execute(t.Context(), contracts.Command{Kind: "settings.update", Settings: &reviewed}); err != nil {
		t.Fatal(err)
	}
	state, err := host.client.Snapshot(t.Context())
	if err != nil || state.Settings.SidebarWidth != 333 || state.Settings.FilesWidth != 321 {
		t.Fatalf("reviewed edit did not preserve both changes: %v", err)
	}
}
