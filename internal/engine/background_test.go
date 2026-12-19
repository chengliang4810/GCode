package engine

import (
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
)

func TestBackgroundLifecycle(t *testing.T) {
	core, _, _ := linkedFileTestCore(t)
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "background.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	execute := func(command contracts.Operation) {
		t.Helper()
		if err := command.Apply(ctx, core); err != nil {
			t.Fatal(err)
		}
	}
	appearance := func() contracts.AppearanceSettings {
		t.Helper()
		snapshot, err := core.Snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return snapshot.Settings.Appearance
	}
	execute(contracts.ChangeBackground{Action: contracts.InstallBackground, Path: path})
	stale := currentSettings(t, core)
	ref := appearance().BackgroundAssetRef
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := core.ReadResource(ctx, ref); err != nil {
		t.Fatal(err)
	}
	execute(contracts.ChangeBackground{Action: contracts.AdjustBackground, Path: ref, Adjustment: &contracts.BackgroundAdjustment{Zoom: 2}})
	if got := appearance().BackgroundAdjustment.Zoom; got != 2 {
		t.Fatalf("zoom = %v, want 2", got)
	}
	if err := core.UpdateSettings(ctx, contracts.UpdateSettings{Settings: &stale}); !errors.Is(err, contracts.ErrSettingsChanged) {
		t.Fatalf("stale settings after crop: %v", err)
	}
	edited := currentSettings(t, core)
	edited.Appearance.Background, edited.Appearance.BackgroundAssetRef, edited.Appearance.BackgroundName = "", "", ""
	edited.Appearance.BackgroundAdjustment = contracts.BackgroundAdjustment{}
	edited.Appearance.BackgroundEffect = "blur"
	execute(contracts.UpdateSettings{Settings: &edited})
	if got := appearance(); got.BackgroundAssetRef != ref || got.Background != ref || got.BackgroundName != "background.png" ||
		got.BackgroundAdjustment.Zoom != 2 || got.BackgroundEffect != "blur" {
		t.Fatal("an unrelated settings draft replaced the managed background or crop")
	}
	execute(contracts.ChangeBackground{Action: contracts.RemoveBackground})
	if appearance().BackgroundAssetRef != "" {
		t.Fatal("background reference was not cleared")
	}
	if _, err := core.ReadResource(ctx, ref); !os.IsNotExist(err) {
		t.Fatalf("removed resource read error = %v, want not exist", err)
	}
}
