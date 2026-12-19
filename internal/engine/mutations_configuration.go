package engine

import (
	"context"
	"errors"
	registry "gcode/internal/providers"
	"reflect"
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
			return tx.commit(contracts.Event{Kind: contracts.EventUserResourcesChanged})
		}
		return tx.commit(contracts.Event{Kind: contracts.EventSettingsChanged})
	})
}

func (e *Engine) SaveProvider(ctx context.Context, command contracts.SaveProvider) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{providers: true}, func(tx *mutation) error {
		next, err := registry.Save(e.providers, *command.Provider, command.Version)
		if err != nil {
			return err
		}
		return tx.saveProviders(command.Provider.Provider.ID, next)
	})
}

func (e *Engine) DeleteProvider(ctx context.Context, command contracts.DeleteProvider) error {
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{providers: true}, func(tx *mutation) error {
		next, err := registry.Delete(e.providers, command.ID, command.Version)
		if err != nil {
			return err
		}
		for _, session := range e.state.Sessions {
			if strings.HasPrefix(session.ModelID, command.ID+"/") && e.runs[session.ID] != nil {
				return errors.New("stop this provider's active sessions before removing it")
			}
		}
		return tx.saveProviders(command.ID, next)
	})
}

func (tx *mutation) saveProviders(id string, next []model.Provider) error {
	e := tx.engine
	if err := registry.ResetRemovedModels(&e.state.Settings, id, e.providers, next); err != nil {
		return err
	}
	e.providers = next
	tx.afterCommit = func() {
		e.cancelProviderNamingLocked(id)
		e.probes.Invalidate(id)
		e.refreshProvidersLocked()
	}
	return tx.commit(contracts.Event{Kind: contracts.EventStateChanged})
}

func (e *Engine) ReorderProvider(ctx context.Context, command contracts.ReorderProvider) error {
	command = command.Clone()
	if err := command.Validate(); err != nil {
		return err
	}
	return e.mutate(ctx, mutationScope{providers: true}, func(tx *mutation) error {
		next, err := registry.Reorder(e.providers, command)
		if err != nil {
			return err
		}
		e.providers = next
		tx.afterCommit = e.refreshProvidersLocked
		return tx.commit(contracts.Event{Kind: contracts.EventStateChanged})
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
		e.publishLocked(contracts.Event{Kind: contracts.EventStorageChanged})
		return nil
	})
}

func (e *Engine) RefreshModelCatalog(ctx context.Context, command contracts.RefreshModelCatalog) error {
	return e.mutate(ctx, mutationScope{}, func(tx *mutation) error {
		e.refreshProvidersLocked()
		// The remote catalog is what the retry is about: report loading at
		// once and settle when the refresh finishes.
		e.startModelCatalogRefreshLocked()
		return tx.commit(contracts.Event{Kind: contracts.EventStateChanged})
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
		return tx.commit(contracts.Event{Kind: contracts.EventDeviceChanged})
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
