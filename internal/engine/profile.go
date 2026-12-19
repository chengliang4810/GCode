package engine

import (
	"errors"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/profile"
)

func (e *Engine) persistProfileLocked(settings contracts.Settings, providers []model.Provider, required ...string) error {
	before := profile.Config{Settings: settings, Providers: providers}
	after := profile.Config{Settings: e.state.Settings, Providers: e.providers}
	if err := e.withStateUnlocked(false, func() error { return profile.Save(e.storage, before, after) }); err != nil {
		return err
	}
	if err := e.persistLocked(required...); err != nil {
		return errors.Join(err, e.withStateUnlocked(false, func() error { return profile.Save(e.storage, after, before) }))
	}
	return nil
}

func (e *Engine) projectProfileLocked(cwd string) (profile.Config, error) {
	base := profile.Config{Settings: e.state.Settings, Providers: e.providers}
	var current profile.Config
	err := e.withStateUnlocked(false, func() error {
		var err error
		current, err = base.Project(cwd)
		return err
	})
	return current, err
}
