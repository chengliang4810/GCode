package desktop

import (
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestProviderLogoSelectFetchAndFailurePreserveConfiguration(t *testing.T) {
	app, core := settingsTestApp(t)
	app.route, app.section = "settings", "Model settings"
	var broken atomic.Bool
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if broken.Load() || r.URL.Path != "/favicon.png" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "" {
			t.Error("API key sent to website")
		}
		_ = png.Encode(w, image.NewRGBA(image.Rect(0, 0, 32, 32)))
	}))
	defer site.Close()
	app.dispatch(contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: model.Provider{
		ID: "logos", Name: "Logo fixture", Protocol: model.Chat, BaseURL: site.URL + "/v1", APIKey: "private-api-key",
		Models: []model.Model{{ID: "model"}},
	}}})
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { app.customProviderSettings() })
	}, 1000, 800)
	if err := tt.Click("Choose provider logo"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("OpenAI"); err != nil {
		t.Fatal(err)
	}
	snapshot, _ := core.Snapshot(context.Background())
	if snapshot.CustomProviders[0].Provider.Logo != "openai-mark" || snapshot.Providers[0].Logo != "openai-mark" {
		t.Fatal("built-in logo was not saved and projected into the model picker")
	}
	if err := tt.Click("Choose provider logo"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Fetch from website"); err != nil {
		t.Fatal(err)
	}
	snapshot, _ = core.Snapshot(context.Background())
	logo := snapshot.CustomProviders[0].Provider.Logo
	if !strings.HasPrefix(logo, "data:image/png;base64,") || !snapshot.CustomProviders[0].HasAPIKey || snapshot.CustomProviders[0].Provider.APIKey != "" {
		t.Fatal("website logo was not saved or credential ownership changed")
	}
	broken.Store(true)
	if err := tt.Click("Choose provider logo"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Fetch from website"); err != nil {
		t.Fatal(err)
	}
	if app.modelsUI.logoError == "" || !app.modelsUI.logoOpen || !tt.HasText(app.modelsUI.logoError) {
		t.Fatal("website failure did not remain actionable in the dialog")
	}
	snapshot, _ = core.Snapshot(context.Background())
	if snapshot.CustomProviders[0].Provider.Logo != logo {
		t.Fatal("failed website lookup replaced the existing logo")
	}
	key, err := core.RevealProviderKey(context.Background(), "logos")
	if err != nil || key != "private-api-key" {
		t.Fatal("logo editing changed the API key")
	}
	if err := tt.Click("Use default icon"); err != nil {
		t.Fatal(err)
	}
	snapshot, _ = core.Snapshot(context.Background())
	if snapshot.CustomProviders[0].Provider.Logo != "" {
		t.Fatal("default icon did not clear the saved logo")
	}
}

func TestProviderLogoNeedsValidSite(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.dispatch(contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: model.Provider{
		ID: "draft", Name: "Site", Protocol: model.Chat,
	}}})
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(app.palette.UI())
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(app.customProviderSettings)
	}, 1000, 800)
	for _, value := range []string{"", "https://:443/v1"} {
		if err := tt.Click("Provider Base URL"); err != nil {
			t.Fatal(err)
		}
		tt.Type(value)
		if err := tt.Click("Choose provider logo"); err != nil {
			t.Fatal(err)
		}
		if b, ok := tt.AccessByRole(ui.RoleButton, "Fetch from website"); !ok || !b.Disabled {
			t.Fatal("missing or invalid address allowed website logo download")
		}
		app.fetchProviderLogo()
		if app.modelsUI.logoLoading || app.modelsUI.logoError != "" {
			t.Fatal("invalid address initiated a website request")
		}
		tt.Key(0, ui.KeyEscape)
	}
}
