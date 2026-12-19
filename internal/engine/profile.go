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

func (e *Engine) profileLocked() profile.Config {
	return profile.Config{Settings: e.state.Settings, Providers: e.providers}
}

func (e *Engine) sessionProfileLocked(session contracts.Session) (profile.Config, error) {
	if session.ProjectID != "" {
		for _, p := range e.state.Projects {
			if p.ID == session.ProjectID {
				return e.projectProfileLocked(p.Path)
			}
		}
	}
	return e.projectProfileLocked(session.CWD)
}

func (e *Engine) projectProfileLocked(cwd string) (profile.Config, error) {
	base := e.profileLocked()
	var current profile.Config
	err := e.withStateUnlocked(false, func() error {
		var err error
		current, err = base.Project(cwd)
		return err
	})
	return current, err
}

func (e *Engine) projectChoicesLocked(path string) *contracts.ModelChoices {
	var choices *contracts.ModelChoices
	e.withStateUnlocked(false, func() error {
		choices = e.profileLocked().Choices(path)
		return nil
	})
	return choices
}

func (e *Engine) providerSettingsChangedLocked() {
	e.refreshProvidersLocked()
	for i, p := range e.state.Projects {
		if p.ModelChoices != nil {
			e.state.Projects[i].ModelChoices = e.projectChoicesLocked(p.Path)
		}
	}
}
