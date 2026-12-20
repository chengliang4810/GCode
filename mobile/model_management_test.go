package main

import (
	"crypto/rand"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/model"
	"gcode/internal/remote"
)

func TestMobileModelManagementEditorUsesWriteOnlyCredentials(t *testing.T) {
	config := contracts.ProviderConfiguration{HasAPIKey: true, Provider: model.Provider{
		ID: "provider", Name: "Provider", Protocol: model.Chat, BaseURL: "https://provider.example/v1",
		Models: []model.Model{{ID: "existing"}},
	}}
	editor := newProviderEditor(config)
	if editor.apiKey != "" || editor.provider.APIKey != "" {
		t.Fatal("editor prefilled a saved key")
	}
	editor.provider.Name = "Renamed"
	op, _, err := editor.command()
	command, ok := op.(contracts.SaveProvider)
	if !ok {
		t.Fatalf("unexpected provider update: %T: %v", op, err)
	}
	if err != nil || command.Provider == nil || !command.Provider.PreserveKey || command.Provider.Provider.APIKey != "" {
		t.Fatalf("name edit did not request key preservation: %v", err)
	}
	wire, err := json.Marshal(command)
	if err != nil || strings.Contains(string(wire), `"apiKey"`) || command.Version != contracts.ProviderConfigurationVersion(config.Provider, true) {
		t.Fatal("key preservation serialized a credential or omitted the edit precondition")
	}
	editor.provider.BaseURL = "https://different.example/v1"
	if _, _, err := editor.command(); err == nil {
		t.Fatal("editor let a saved key follow the new endpoint")
	}
	editor.removeKey = true
	op, _, err = editor.command()
	command = op.(contracts.SaveProvider)
	if err != nil || command.Provider.PreserveKey || command.Provider.Provider.APIKey != "" {
		t.Fatalf("explicit key removal was not accepted: %v", err)
	}
	candidate := newModelEditor(config, model.Model{})
	candidate.candidate.ID = "Added/Variant"
	candidate.candidate.ReasoningLevels = []string{"high", "low"}
	candidate.contextLimit = "170000"
	candidate.outputLimit = "2048"
	candidate.inputPrice = "1.25"
	op, id, err := candidate.command()
	command = op.(contracts.SaveProvider)
	if err != nil || id != "Added/Variant" || !command.Provider.PreserveKey || len(command.Provider.Provider.Models) != 2 {
		t.Fatalf("model editor lost configured models or API key preservation: %v", err)
	}
	added := command.Provider.Provider.Models[1]
	if added.ContextWindow != 170000 || added.MaxOutput != 2048 || added.InputPrice != 1.25 || !slices.Equal(added.ReasoningLevels, []string{"high", "low"}) {
		t.Fatal("model editor lost configured fields or effort order")
	}
}

func TestMobileModelManagementSettingsAndEditor(t *testing.T) {
	client, err := remote.NewClient("http://127.0.0.1:1", rand.Text())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for _, appearance := range []struct {
		name   string
		dark   bool
		width  int
		height int
	}{{"narrow-light", false, 320, 640}, {"landscape-dark", true, 740, 360}} {
		t.Run(appearance.name, func(t *testing.T) {
			a := newApp()
			a.language, a.screen = i18n.Chinese, screenSettings
			config := contracts.ProviderConfiguration{HasAPIKey: true, Provider: model.Provider{
				ID: "fixture", Name: "测试供应商", Protocol: model.Chat, BaseURL: "https://example.com/v1",
			}}
			a.link.phase, a.link.client = phaseLive, client
			m := &modelManagement{client: client, loaded: true, providers: []contracts.ProviderConfiguration{config}, providerID: config.Provider.ID}
			a.phone.models = m
			a.phone.panel.Set(panelModels)
			a.phone.panelOpen.Set(true)
			tt := ui.NewTesterWith(a.view, float32(appearance.width), float32(appearance.height), ui.TesterOptions{Dark: appearance.dark})
			tt.Frame()
			if !tt.HasText(a.t("Only a host administrator can change model settings.")) || tt.HasText(a.t("Edit provider")) {
				t.Fatal("read-only provider management exposed edit controls")
			}
			m.canManage = true
			m.refresh()
			tt.Frame()
			edit, visible := tt.AccessByRole(ui.RoleButton, a.t("Edit provider"))
			if !visible || edit.Bounds.H < 44 {
				t.Fatalf("provider edit row is inaccessible: %+v", edit)
			}
			tt.ClickAt(ui.Point{X: edit.Bounds.X + edit.Bounds.W/2, Y: edit.Bounds.Y + edit.Bounds.H/2})
			tt.Frame()
			if m.editor == nil || !tt.HasText(a.t("Provider name")) {
				t.Fatal("clicking edit did not open a provider editor")
			}
			if _, visible := tt.AccessByRole(ui.RoleButton, a.t("Save")); !visible {
				t.Fatal("provider form did not keep the save action visible")
			}
			cancel, visible := tt.AccessByRole(ui.RoleButton, a.t("Cancel"))
			if !visible {
				t.Fatal("provider form did not expose a cancel action")
			}
			previous := m.editor
			previous.apiKey = rand.Text()
			tt.ClickAt(ui.Point{X: cancel.Bounds.X + cancel.Bounds.W/2, Y: cancel.Bounds.Y + cancel.Bounds.H/2})
			tt.Frame()
			if !a.phone.panelOpen.Get() || m.editor != nil || previous.apiKey != "" {
				t.Fatal("cancel did not preserve the provider screen and clear the key draft")
			}
		})
	}
}

func TestMobileModelManagementRequestAvailability(t *testing.T) {
	a := newApp()
	for _, tc := range []struct {
		name, address                              string
		disabled, modelDisabled, canFetch, canTest bool
	}{
		{"blank", "  ", false, false, false, false},
		{"invalid", "http://", false, false, false, false},
		{"disabled", "http://localhost:11434/v1", true, false, false, false},
		{"disabled model", "http://localhost:11434/v1", false, true, true, false},
		{"local", "http://localhost:11434/v1", false, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &modelManagement{canManage: true}
			config := contracts.ProviderConfiguration{Provider: model.Provider{ID: "p", Name: "Local", Protocol: model.Chat, BaseURL: tc.address, Disabled: tc.disabled}}
			candidate := model.Model{ID: "m", Disabled: tc.modelDisabled}
			tt := ui.NewTester(func() {
				k := a.phoneTokens()
				ui.Column().Children(func() {
					a.modelManagementProvider(k, m, config)
					detail := config
					detail.Provider.Models = []model.Model{candidate}
					a.modelManagementDetail(k, m, detail, candidate)
				})
			}, 360, 1200)
			defer tt.Close()
			for label, ready := range map[string]bool{"Add model": true, "Fetch models": tc.canFetch, "Edit model": true, "Test model": tc.canTest} {
				node, ok := tt.AccessByRole(ui.RoleButton, a.t(label))
				if !ok || node.Disabled == ready {
					t.Errorf("%s: visible=%v disabled=%v, want enabled=%v", label, ok, node.Disabled, ready)
				}
			}
		})
	}
}
