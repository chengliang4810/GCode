package remote

import (
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"gcode/internal/contracts"
	gcodehost "gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestProviderLogoRemoteFetchPersistenceAndAuthentication(t *testing.T) {
	website := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("remote credentials were forwarded to the website")
		}
		if r.URL.Path != "/favicon.png" {
			http.NotFound(w, r)
			return
		}
		_ = png.Encode(w, image.NewRGBA(image.Rect(0, 0, 24, 24)))
	}))
	defer website.Close()
	home := t.TempDir()
	devices, token := testPairedDevices(t, hostauth.Admin)
	var saved string
	for attempt := range 2 {
		func() {
			store, err := storage.Open(storage.Options{Home: home})
			if err != nil {
				t.Fatal(err)
			}
			core, err := gcodehost.Open(gcodehost.Options{Storage: store})
			if err != nil {
				t.Fatal(err)
			}
			defer core.Close()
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
			defer client.Close()
			if attempt == 0 {
				anonymous, err := http.NewRequestWithContext(t.Context(), http.MethodPost, host.URL+"/v1/provider-logo", strings.NewReader(`{"baseUrl":"`+website.URL+`/v1"}`))
				if err != nil {
					t.Fatal(err)
				}
				anonymous.Header.Set("Content-Type", "application/json")
				anonymous.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
				response, err := http.DefaultClient.Do(anonymous)
				if err != nil {
					t.Fatal(err)
				}
				response.Body.Close()
				if response.StatusCode != http.StatusUnauthorized {
					t.Fatalf("website logo endpoint answered %d without a device token", response.StatusCode)
				}
				saved, err = client.FetchProviderLogo(t.Context(), website.URL+"/v1")
				if err != nil || !strings.HasPrefix(saved, "data:image/png;base64,") {
					t.Fatalf("typed remote website fetch failed: %v", err)
				}
				err = client.SaveProvider(t.Context(), contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: model.Provider{
					ID: "logo", Name: "Logo", Protocol: model.Chat, BaseURL: website.URL + "/v1", APIKey: "private-logo-key",
					Logo: saved, Models: []model.Model{{ID: "model"}},
				}}})
				if err != nil {
					t.Fatal(err)
				}
			}
			snapshot, err := client.Snapshot(context.Background())
			if err != nil || snapshot.Providers[0].Logo != saved || snapshot.CustomProviders[0].Provider.Logo != saved ||
				snapshot.CustomProviders[0].Provider.APIKey != "" || !snapshot.CustomProviders[0].HasAPIKey {
				t.Fatalf("logo or credentials changed after restart %d: %v", attempt, err)
			}
		}()
	}
}
