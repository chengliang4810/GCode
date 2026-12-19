package desktop

import (
	"encoding/json"
	"errors"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/remote/wire"
)

func TestSettingsQueuedEditsOnlyFollowOwnSuccess(t *testing.T) {
	for _, external := range []bool{false, true} {
		name := "same window"
		if external {
			name = "intervening write"
		}
		t.Run(name, func(t *testing.T) {
			app, core := settingsTestApp(t)
			app.jobs = make(chan appJob, 128)
			defer func() { app.jobs = nil }()
			// Exercise the dispatch queue without starting a native event loop.
			queue := func() {
				app.settingsPending++
				app.dispatch(contracts.UpdateSettings{Settings: &app.state.Settings})
			}
			app.state.Settings.SidebarWidth = 301
			queue()
			app.state.Settings.FilesWidth = 392
			queue()
			if len(app.jobs) != 2 {
				t.Fatalf("expected two queued saves, got %d", len(app.jobs))
			}
			first, second := <-app.jobs, <-app.jobs
			if err := app.executeOperation(first.Operation); err != nil {
				t.Fatal(err)
			}
			if external {
				state, err := core.Snapshot(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				state.Settings.SidebarWidth = 355
				if err := core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &state.Settings}); err != nil {
					t.Fatal(err)
				}
			}
			err := app.executeOperation(second.Operation)
			if external && !errors.Is(err, contracts.ErrSettingsChanged) || !external && err != nil {
				t.Fatalf("second save: %v", err)
			}
			state, err := core.Snapshot(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if external && state.Settings.SidebarWidth != 355 || !external && (state.Settings.SidebarWidth != 301 || state.Settings.FilesWidth != 392) {
				t.Fatalf("unexpected widths %v, %v", state.Settings.SidebarWidth, state.Settings.FilesWidth)
			}
		})
	}
}

func TestSettingsConflictDropsOnlyThePendingDraft(t *testing.T) {
	app, _ := settingsTestApp(t)
	original := app.state.Settings.SidebarWidth
	app.state.Settings.SidebarWidth = original + 10
	draft := copySettings(app.state.Settings)
	app.desiredSettings, app.settingsPending = &draft, 1
	patch := wire.PatchSet{
		Base: app.state.Revision, Revision: app.state.Revision + 1,
		Ops: []wire.PatchOp{{
			Domain: contracts.DomainSettings, Op: wire.PatchOpPatchSettings,
			Value: json.RawMessage(`{"appearance.fontSize":18,"revision":3}`),
		}},
	}
	if !app.applyEventState(contracts.Event{Kind: "settings.changed", Update: &patch}) {
		t.Fatal("settings patch rejected")
	}
	app.commandFinished(contracts.UpdateSettings{Settings: &draft}, contracts.ErrSettingsChanged)
	if got := app.state.Settings; got.SidebarWidth != original || got.Appearance.FontSize != 18 || got.Revision != 3 {
		t.Fatalf("after conflict: sidebar=%v font=%v revision=%d", got.SidebarWidth, got.Appearance.FontSize, got.Revision)
	}
}
