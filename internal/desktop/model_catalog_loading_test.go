package desktop

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/modelcatalog"
	"github.com/egoist/mygo/ui"
)

func TestModelPickerSurvivesMetadataTimeout(t *testing.T) {
	for _, tc := range []struct {
		name, mode, language string
		configured           bool
		width, height        float32
	}{
		{"configured", "dark", "zh-CN", true, 900, 600},
		{"empty-zh", "dark", "zh-CN", false, 1320, 880},
		{"empty", "light", "en", false, 1320, 880},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var recovered atomic.Bool
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if recovered.Load() {
					_, _ = w.Write([]byte(`{"local":{"api":"https://example.com/v1","models":{"pro":{"id":"pro","limit":{"context":64000,"output":4000}}}}}`))
					return
				}
				w.WriteHeader(http.StatusOK)
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			}))
			t.Cleanup(upstream.Close)
			client := upstream.Client()
			client.Timeout = 500 * time.Millisecond
			cache, err := modelcatalog.Open(modelcatalog.Options{Directory: t.TempDir(), URL: upstream.URL, Client: client})
			if err != nil {
				t.Fatal(err)
			}
			a, core := settingsAppForCore(t, desktopCoreWithCatalog(t, cache))
			settings := a.state.Settings
			settings.General.Language = tc.language
			settings.Appearance.Mode = tc.mode
			settings.Appearance.ThemeID = "gcode-" + tc.mode
			settings.Appearance.ReduceMotion = true
			desktopExecute(t, core, contracts.UpdateSettings{Settings: &settings})
			if tc.configured {
				provider := model.Provider{ID: "local", Name: "Local", Protocol: model.Chat, BaseURL: upstream.URL,
					Models: []model.Model{{ID: "assistant"}, {ID: "pro"}}}
				desktopExecute(t, core, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}})
			}
			desktopExecute(t, core, contracts.RefreshModelCatalog{})
			a.apply(awaitDesktopSnapshot(t, core, "", func(s contracts.Snapshot) bool {
				return s.ModelCatalog.State == contracts.CatalogError
			}))
			if !errors.Is(cache.Status().Err, context.DeadlineExceeded) {
				t.Fatal(cache.Status().Err)
			}
			tt := ui.NewTesterWith(a.View, tc.width, tc.height, ui.TesterOptions{Dark: tc.mode == "dark"})
			t.Cleanup(tt.Close)
			tt.SetLocale(tc.language)
			label := a.t("Select model")
			if !tc.configured {
				label = a.t("Configure models")
			}
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			tt.Advance(time.Second)
			writeModelSurfaceEvidence(t, "metadata-timeout-"+tc.name, tt, map[string]any{"theme": tc.mode, "language": tc.language, "state": a.state.ModelCatalog.State})
			if tt.HasText(a.t("Retry")) || tt.HasText(a.state.ModelCatalog.Error) {
				t.Fatal("background metadata failure took over the model picker")
			}
			if !tc.configured {
				if a.route != "settings" || a.section != "Model settings" || !tt.HasText(a.t("Add provider")) {
					t.Fatal("metadata failure blocked provider setup")
				}
				label := a.t("Refresh model metadata")
				metadata, ok := tt.AccessNamed(label)
				if !ok || metadata.Value != "" {
					t.Fatalf("refresh button present=%v, unexpected status %q", ok, metadata.Value)
				}
				if err := tt.Hover(label); err != nil {
					t.Fatal(err)
				}
				tt.Advance(time.Second)
				if !tt.HasExactText(label) || tt.HasText(a.state.ModelCatalog.Error) || tt.HasText(a.t("Retry")) {
					t.Fatal("metadata failure changed the refresh tooltip or exposed an error")
				}
				writeModelSurfaceEvidence(t, "metadata-refresh-silent-"+tc.name, tt, map[string]any{"state": a.state.ModelCatalog.State})
				recovered.Store(true)
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				a.apply(awaitDesktopSnapshot(t, core, "", func(s contracts.Snapshot) bool {
					return s.ModelCatalog.State == contracts.CatalogEmpty
				}))
				tt.Frame()
				if metadata, ok := tt.AccessNamed(label); !ok || metadata.Value != "" {
					t.Fatalf("refresh button present=%v, expected empty status, got %q", ok, metadata.Value)
				}
				if !cache.Status().Synced || len(a.state.Models) != 0 {
					t.Fatal("retry failed to sync metadata or changed local model availability")
				}
				return
			}
			if err := tt.Click(a.t("Select model") + " pro"); err != nil {
				t.Fatal(err)
			}
			if a.modelID != "local/pro" || a.modelMenuOpen() {
				t.Fatalf("selection after timeout: %q", a.modelID)
			}
		})
	}
}

func TestModelCatalogLoadingKeepsConfiguredModelList(t *testing.T) {
	a := testApp(t)
	if len(a.state.Models) == 0 {
		t.Fatal("the fixture must offer configured models")
	}
	a.state.Settings.Appearance.ReduceMotion = true
	a.saveSettings()
	a.state.ModelCatalog = contracts.ModelCatalogState{State: contracts.CatalogLoading}
	tt := ui.NewTester(a.View, 900, 600)
	t.Cleanup(tt.Close)
	if err := openTestModelList(tt, "Select model"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("assistant") {
		t.Fatalf("the model list disappeared while the catalog refreshed: %v", tt.Texts())
	}
	if !tt.HasText("Search models") {
		t.Fatal("the list chrome disappeared while the catalog refreshed")
	}
}

func TestModelCatalogLoadingDoesNotDelaySetup(t *testing.T) {
	a := testApp(t)
	a.state.Settings.Appearance.ReduceMotion = true
	a.state.Models = nil
	a.state.ModelCatalog = contracts.ModelCatalogState{State: contracts.CatalogLoading}
	a.restoreModelSelection()
	tt := ui.NewTester(a.View, 900, 600)
	t.Cleanup(tt.Close)
	if err := tt.Click("Configure models"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if a.modelID != "" || a.modelMenuOpen() || a.section != "Model settings" || !tt.HasText("Add provider") {
		t.Fatal("metadata refresh blocked model setup or left a stale selection")
	}
}

// The model limits come from the remote catalog, so the settings dialog says so
// while a refresh is in flight and drops the hint once the catalog settles.
func TestModelMetadataHintsWhileCatalogLoads(t *testing.T) {
	app, _ := settingsTestApp(t)
	provider := model.Provider{ID: "hint", Name: "Hint", Protocol: model.Responses}
	app.dispatch(contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}})
	app.openSavedModel(provider.ID, "")
	app.state.ModelCatalog = contracts.ModelCatalogState{State: contracts.CatalogLoading}
	var c *ui.Context
	tt := ui.NewTester(func() {
		c = ui.Current()
		c.SetTheme(app.palette.UI())
		app.modelMetadataDialog()
	}, 900, 800)
	t.Cleanup(tt.Close)
	if !tt.HasText("Loading model details…") {
		t.Fatalf("the metadata dialog did not report the loading catalog: %v", tt.Texts())
	}
	snapshot := app.state
	snapshot.Revision++
	snapshot.ModelCatalog = contracts.ModelCatalogState{State: contracts.CatalogReady}
	c.Post(func() { app.apply(snapshot) })
	tt.Frame()
	if tt.HasText("Loading model details…") {
		t.Fatal("the metadata hint survived the settled catalog")
	}
}
