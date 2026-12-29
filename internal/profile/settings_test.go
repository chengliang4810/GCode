package profile

import (
	"errors"
	"math"
	"reflect"
	"testing"

	"gcode/internal/contracts"
)

func TestPrepareSettingsUpdateOwnsRestoredHeaders(t *testing.T) {
	current := contracts.DefaultSettings()
	current.Hooks = []contracts.HookRule{{
		ID: "notify", Type: "http", Event: contracts.HookStop, URL: "https://notify.invalid",
		Headers: map[string]string{"X-Test": "stored"},
	}}
	draft := current.ClientView()
	if err := PrepareSettingsUpdate(&draft, current); err != nil {
		t.Fatal(err)
	}
	if draft.Hooks[0].HasHeaders || draft.Hooks[0].Headers["X-Test"] != "stored" {
		t.Fatal("did not restore headers to the private draft")
	}
	draft.Hooks[0].Headers["X-Test"] = "changed"
	if current.Hooks[0].Headers["X-Test"] != "stored" {
		t.Fatal("editing the private draft changed the previous settings")
	}
}

func TestPrepareSettingsUpdateHonorsHookIdentityAndExplicitEdits(t *testing.T) {
	current := contracts.DefaultSettings()
	current.Hooks = []contracts.HookRule{{
		ID: "notify", Type: "http", Event: contracts.HookStop, URL: "https://notify.invalid",
		Headers: map[string]string{"X-Test": "stored"},
	}}
	for _, tc := range []struct {
		name   string
		change func(*contracts.HookRule)
		want   string
	}{
		{"url", func(h *contracts.HookRule) { h.URL += "/other" }, ""},
		{"id", func(h *contracts.HookRule) { h.ID = "other" }, ""},
		{"type", func(h *contracts.HookRule) { h.Type = "command"; h.Command = "unused" }, ""},
		{"clear", func(h *contracts.HookRule) { h.HasHeaders = false }, ""},
		{"replace", func(h *contracts.HookRule) { h.Headers = map[string]string{"X-Test": "new"} }, "new"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draft := current.ClientView()
			tc.change(&draft.Hooks[0])
			if err := PrepareSettingsUpdate(&draft, current); err != nil {
				t.Fatal(err)
			}
			if draft.Hooks[0].HasHeaders || draft.Hooks[0].Headers["X-Test"] != tc.want {
				t.Fatal("unexpected credential inheritance")
			}
		})
	}
}

func TestPrepareSettingsUpdateChecksRevisionBeforeChangingDraft(t *testing.T) {
	current := contracts.DefaultSettings()
	current.Appearance.Background = "image"
	current.Appearance.BackgroundName = "saved"
	current.Appearance.BackgroundAssetRef = "asset"
	current.Appearance.BackgroundAdjustment = contracts.BackgroundAdjustment{FocalX: .2, FocalY: .8, Zoom: 2}
	draft := contracts.DefaultSettings()
	draft.Revision = 0
	original := draft
	if err := PrepareSettingsUpdate(&draft, current); !errors.Is(err, contracts.ErrSettingsChanged) || !reflect.DeepEqual(draft, original) {
		t.Fatal("stale update was accepted or modified")
	}
	draft.Revision = current.Revision
	draft.General.Language = "en"
	if err := PrepareSettingsUpdate(&draft, current); err != nil {
		t.Fatal(err)
	}
	if draft.Revision != current.Revision+1 || draft.General.Language != "en" || !reflect.DeepEqual(draft.Appearance, current.Appearance) {
		t.Fatal("settings update lost the protected background or the user edit")
	}
	draft.Revision = math.MaxUint64
	current.Revision = draft.Revision
	original = draft
	if err := PrepareSettingsUpdate(&draft, current); err == nil || !reflect.DeepEqual(draft, original) {
		t.Fatal("exhausted revision wrapped or modified the draft")
	}
}
