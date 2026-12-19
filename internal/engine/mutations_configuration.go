package engine

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func (e *Engine) UpdateSettings(ctx context.Context, command contracts.UpdateSettings) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		if err := command.Settings.PrepareUpdate(e.state.Settings); err != nil {
			return err
		}
		fileSubagentsMayChange :=
			len(e.state.UserResources.FileAgents) > 0 &&
				!sameSubagentProfiles(tx.before.Settings.Subagents, command.Settings.Subagents)
		var fileSubagentsBefore []contracts.SubagentProfile
		if fileSubagentsMayChange {
			fileSubagentsBefore = e.fileSubagentProjectionLocked()
		}
		e.state.Settings = *command.Settings
		tx.afterCommit = func() {
			if tx.before.Settings.General.RetentionChanged(e.state.Settings.General) {
				tx.afterUnlock = append(tx.afterUnlock, func() { e.scanAutoArchive(time.Now()) })
			}
			if tx.before.Settings.General.ThreadNamingModel != e.state.Settings.General.ThreadNamingModel {
				for sessionID := range e.naming {
					e.cancelNamingLocked(sessionID)
				}
			}
		}
		if fileSubagentsMayChange && !reflect.DeepEqual(fileSubagentsBefore, e.fileSubagentProjectionLocked()) {
			return tx.commit(contracts.Event{Kind: "user.resources.changed"})
		}
		tx.delta = patchSettingsDeltaLocked(tx.before.Settings, e.state.Settings)
		return tx.commit(contracts.Event{Kind: "settings.changed"})
	})
}

func (e *Engine) SaveProvider(ctx context.Context, command contracts.SaveProvider) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{providers: true}, func(tx *mutation) error {
		var wokenGoals []string
		providerIndex, err := e.providerVersionLocked(command.Provider.Provider.ID, command.Version, false)
		if err != nil {
			return err
		}
		config := model.CloneProvider(command.Provider.Provider)
		config.KeyRevision = 0
		index := providerIndex
		var removedModels []string
		if index >= 0 {
			current := e.providers[index]
			removedModels = removedProviderModelKeys(current, config)
			config.KeyRevision = command.Provider.SavedKeyRevision(current.KeyRevision, current.APIKey != "")
			if command.Provider.PreserveKey {
				if command.Provider.Remote && current.APIKey != "" &&
					(current.BaseURL != config.BaseURL || current.Protocol != config.Protocol) {
					return errors.New("replace or remove the saved API key before changing the provider address or protocol")
				}
				config.APIKey = current.APIKey
			}
		}
		if index < 0 {
			e.providers = append(e.providers, config)
		} else {
			e.providers[index] = config
		}
		e.resetDeletedSubagentModelsLocked(removedModels)
		e.refreshProvidersLocked()
		if !sameSubagentProfiles(tx.before.Settings.Subagents, e.state.Settings.Subagents) {
			if err := e.state.Settings.AdvanceRevision(); err != nil {
				return err
			}
		}
		tx.afterCommit = func() {
			e.providerChangedLocked(command.Provider.Provider.ID)
		}
		if err := tx.commit(contracts.Event{Kind: "state.changed"}); err != nil {
			return err
		}
		for _, id := range wokenGoals {
			e.publishLocked(contracts.Event{Kind: "goal.changed", SessionID: id})
		}
		return nil
	})
}

func (e *Engine) DeleteProvider(ctx context.Context, command contracts.DeleteProvider) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{providers: true}, func(tx *mutation) error {
		providerIndex, err := e.providerVersionLocked(command.ID, command.Version, true)
		if err != nil {
			return err
		}
		for _, session := range e.state.Sessions {
			if strings.HasPrefix(session.ModelID, command.ID+"/") && e.runs[session.ID] != nil {
				return errors.New("stop this provider's active sessions before removing it")
			}
		}
		var removedModels []string
		for _, configured := range e.providers[providerIndex].Models {
			removedModels = append(removedModels, command.ID+"/"+configured.ID)
		}
		e.providers = slices.Delete(e.providers, providerIndex, providerIndex+1)
		e.resetDeletedSubagentModelsLocked(removedModels)
		e.refreshProvidersLocked()
		if !sameSubagentProfiles(tx.before.Settings.Subagents, e.state.Settings.Subagents) {
			if err := e.state.Settings.AdvanceRevision(); err != nil {
				return err
			}
		}
		tx.afterCommit = func() {
			e.providerChangedLocked(command.ID)
		}
		return tx.commit(contracts.Event{Kind: "state.changed"})
	})
}

func (e *Engine) TestProvider(ctx context.Context, command contracts.TestProvider) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		return e.startModelCheckLocked(command.ID)
	})
}

func (e *Engine) FetchProviderModels(ctx context.Context, command contracts.FetchProviderModels) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		return e.startModelFetchLocked(command.ID)
	})
}

func (e *Engine) ReorderProvider(ctx context.Context, command contracts.ReorderProvider) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{providers: true}, func(tx *mutation) error {
		if err := e.reorderProvidersLocked(command); err != nil {
			return err
		}
		return tx.commit(contracts.Event{Kind: "state.changed"})
	})
}

func (e *Engine) ChangeStorage(ctx context.Context, command contracts.ChangeStorage) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		if err := e.withStateUnlocked(false, func() error { return e.storage.RequestDirectory(command.Path) }); err != nil {
			return err
		}
		e.refreshStorageLocked()
		e.publishLocked(contracts.Event{Kind: "storage.changed"})
		return nil
	})
}

func (e *Engine) RefreshModelCatalog(ctx context.Context, command contracts.RefreshModelCatalog) error {
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		e.refreshProvidersLocked()
		// The remote catalog is what the retry is about: report loading at
		// once and settle when the refresh finishes.
		e.startModelCatalogRefreshLocked()
		return tx.commit(contracts.Event{Kind: "state.changed"})
	})
}

func (e *Engine) RenameDevice(ctx context.Context, command contracts.RenameDevice) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		for i := range e.state.Devices {
			if e.state.Devices[i].ID == command.ID {
				e.state.Devices[i].Name = command.Name
			}
		}
		return tx.commit(contracts.Event{Kind: "device.changed"})
	})
}

func (e *Engine) ChangeBackground(ctx context.Context, command contracts.ChangeBackground) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.updateBackground(ctx, command)
}

func (e *Engine) RunAutomation(ctx context.Context, command contracts.RunAutomation) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.runAutomation(ctx, command.ID, false)
}

func (e *Engine) EditAutomation(ctx context.Context, command contracts.EditAutomation) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		return e.editAutomationLocked(command)
	})
}

func (e *Engine) RefreshResources(ctx context.Context, command contracts.RefreshResources) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID}, func(tx *mutation) error {
		return e.refreshResourcesLocked(command)
	})
}

func (e *Engine) EditResource(ctx context.Context, command contracts.EditResource) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{sessionID: command.SessionID}, func(tx *mutation) error {
		return e.editResourceLocked(command)
	})
}

func (e *Engine) providerVersionLocked(id string, version uint64, removing bool) (int, error) {
	index := slices.IndexFunc(e.providers, func(p model.Provider) bool { return p.ID == id })
	var current uint64
	if index >= 0 {
		p := e.providers[index]
		current = contracts.ProviderConfigurationVersion(p, p.APIKey != "")
	}
	if version != current || removing && current == 0 {
		return -1, contracts.ErrProviderConfigurationChanged
	}
	return index, nil
}
func (e *Engine) providerChangedLocked(id string) {
	e.cancelProviderNamingLocked(id)
	e.invalidateModelChecksLocked(id)
	e.invalidateModelFetchesLocked(id)
	e.refreshProvidersLocked()
}
func sameSubagentProfiles(left, right []contracts.SubagentProfile) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if !reflect.DeepEqual(left[index], right[index]) {
			return false
		}
	}
	return true
}

func patchSettingsDeltaLocked(before, after contracts.Settings) patchEntryDelta {
	encodedBefore, err := json.Marshal(before)
	if err != nil {
		return nil
	}
	beforeFields, afterFields := contracts.SettingsFieldValues(before), contracts.SettingsFieldValues(after)
	changed := make(map[string]any, len(afterFields))
	for _, path := range contracts.SettingsFieldPaths() {
		if beforeFields[path] != afterFields[path] {
			changed[path] = afterFields[path]
		}
	}
	var ops []contracts.PatchOp
	if len(changed) > 0 {
		value, err := json.Marshal(changed)
		if err != nil {
			return nil
		}
		ops = []contracts.PatchOp{{
			Domain: contracts.DomainSettings,
			Op:     contracts.PatchOpPatchSettings,
			Value:  value,
		}}
	}
	return patchEntryDelta{contracts.DomainSettings: patchDomainDelta{Before: encodedBefore, Ops: ops}}
}

func removedProviderModelKeys(previous, next model.Provider) []string {
	if previous.ID == "" || previous.ID != next.ID {
		return nil
	}
	current := make(map[string]struct{}, len(next.Models))
	for _, configured := range next.Models {
		current[configured.ID] = struct{}{}
	}
	removed := make([]string, 0)
	for _, configured := range previous.Models {
		if _, ok := current[configured.ID]; !ok {
			removed = append(removed, previous.ID+"/"+configured.ID)
		}
	}
	return removed
}

// resetDeletedSubagentModelsLocked turns a direct Settings model reference
// into an explicit inherit choice after the configured model really disappears.
// Disabled models and providers intentionally do not call this helper: their
// saved selection must return when the configuration becomes available again.
func (e *Engine) resetDeletedSubagentModelsLocked(modelKeys []string) {
	if len(modelKeys) == 0 {
		return
	}
	removed := make(map[string]struct{}, len(modelKeys))
	for _, key := range modelKeys {
		removed[key] = struct{}{}
	}
	for index := range e.state.Settings.Subagents {
		profile := &e.state.Settings.Subagents[index]
		if profile.Model == nil {
			continue
		}
		if _, ok := removed[profile.Model.ModelID]; !ok {
			continue
		}
		profile.Model = nil
		profile.ModelSet = true
		profile.ModelSource = contracts.SubagentModelSourceSettings
	}
}
