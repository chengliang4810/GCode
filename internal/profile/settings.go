package profile

import (
	"errors"
	"maps"
	"math"

	"gcode/internal/contracts"
)

// PrepareSettingsUpdate applies a validated private draft under the host write lock.
// Background assets and their crop can only be changed by the background operations.
func PrepareSettingsUpdate(draft *contracts.Settings, current contracts.Settings) error {
	if draft.Revision != current.Revision {
		return contracts.ErrSettingsChanged
	}
	if err := AdvanceSettingsRevision(draft); err != nil {
		return err
	}
	draft.Normalize()
	restoreHookHeaders(draft.Hooks, current.Hooks)
	draft.Appearance.Background = current.Appearance.Background
	draft.Appearance.BackgroundName = current.Appearance.BackgroundName
	draft.Appearance.BackgroundAssetRef = current.Appearance.BackgroundAssetRef
	draft.Appearance.BackgroundAdjustment = current.Appearance.BackgroundAdjustment
	return nil
}

func AdvanceSettingsRevision(settings *contracts.Settings) error {
	if settings.Revision == math.MaxUint64 {
		return errors.New("settings revision exhausted")
	}
	settings.Revision++
	return nil
}

func restoreHookHeaders(draft, current []contracts.HookRule) {
	saved := make(map[string]hookSecret)
	for _, rule := range current {
		if rule.Type == "http" && len(rule.Headers) > 0 {
			saved[rule.ID] = hookSecret{URL: rule.URL, Headers: rule.Headers}
		}
	}
	for i := range draft {
		rule := &draft[i]
		if rule.HasHeaders && len(rule.Headers) == 0 && rule.Type == "http" {
			if secret, ok := saved[rule.ID]; ok && secret.URL == rule.URL {
				rule.Headers = maps.Clone(secret.Headers)
			}
		}
		rule.HasHeaders = false
	}
}
