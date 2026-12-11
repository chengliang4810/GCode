package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/remote"
	"github.com/egoist/mygo/ui"
)

type modelManagement struct {
	client     *remote.Client
	cancel     context.CancelFunc
	ctx        context.Context
	providers  []contracts.ProviderConfiguration
	canManage  bool
	loaded     bool
	busy       bool
	err        error
	providerID string
	modelID    string
	editor     *modelSettingsEditor
	revision   *ui.Signal[uint64]
}

func (l *link) modelSettingsConnection() (*remote.Client, context.Context) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.phase != phaseLive {
		return nil, nil
	}
	return l.client, l.conn
}

func (a *app) openModelManagement() {
	a.closeModelManagement()
	client, conn := a.link.modelSettingsConnection()
	m := &modelManagement{client: client}
	a.phone.models = m
	a.showPanel(panelModels)
	if client != nil {
		m.ctx, m.cancel = context.WithCancel(conn)
		a.runModelSettings(m, contracts.Command{}, nil)
	}
}

func (a *app) closeModelManagement() {
	if m := a.phone.models; m != nil {
		if m.cancel != nil {
			m.cancel()
		}
		m.closeEditor()
		a.phone.models = nil
	}
}

func (m *modelManagement) changes() *ui.Signal[uint64] {
	if m.revision == nil {
		m.revision = ui.NewSignal(uint64(0))
	}
	return m.revision
}

func (m *modelManagement) refresh() {
	if m.revision != nil {
		m.revision.Update(func(n uint64) uint64 { return n + 1 })
	}
}

func (m *modelManagement) edit(editor *modelSettingsEditor) {
	m.closeEditor()
	m.editor = editor
	m.refresh()
}

func (m *modelManagement) closeEditor() {
	if m.editor != nil {
		editor := m.editor
		m.editor = nil
		editor.apiKey = ""
		editor.open.Set(false)
		m.refresh()
	}
}

func (m *modelManagement) provider() (contracts.ProviderConfiguration, bool) {
	return findConfiguredProvider(m.providers, m.providerID)
}

func findConfiguredProvider(providers []contracts.ProviderConfiguration, id string) (contracts.ProviderConfiguration, bool) {
	index := slices.IndexFunc(providers, func(p contracts.ProviderConfiguration) bool { return p.Provider.ID == id })
	if index < 0 {
		return contracts.ProviderConfiguration{}, false
	}
	return providers[index], true
}

func findConfiguredModel(provider model.Provider, id string) (model.Model, bool) {
	index := slices.IndexFunc(provider.Models, func(m model.Model) bool { return m.ID == id })
	if index < 0 {
		return model.Model{}, false
	}
	return provider.Models[index], true
}

func providerSave(config model.Provider, version string, preserve bool) contracts.Command {
	return contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{
		Provider: config, PreserveKey: preserve, BaseVersion: &version,
	}}
}

func updateProvider(config contracts.ProviderConfiguration) (model.Provider, string) {
	provider := model.CloneProvider(config.Provider)
	provider.APIKey = ""
	return provider, contracts.ProviderConfigurationVersion(provider, config.HasAPIKey)
}

func (a *app) runModelSettings(m *modelManagement, command contracts.Command, done func()) {
	if m.busy || m.client == nil || command.Kind != "" && !m.canManage {
		return
	}
	m.busy, m.err = true, nil
	m.refresh()
	go func() {
		var err error
		if command.Kind != "" {
			err = m.client.Execute(m.ctx, command)
		}
		if command.Provider != nil {
			// Never retain a server error that may contain the submitted credential.
			if err != nil && command.Provider.Provider.APIKey != "" {
				err = fail("Could not save provider settings.")
			}
			command.Provider.Provider.APIKey = ""
		}
		snapshot, refreshErr := m.client.ProviderConfigurations(m.ctx)
		if m.ctx.Err() != nil {
			return
		}
		a.update(func() {
			if a.phone.models != m {
				return
			}
			m.busy, m.err = false, errors.Join(err, refreshErr)
			defer m.refresh()
			if refreshErr == nil {
				m.providers, m.canManage, m.loaded = snapshot.Providers, snapshot.CanManage, true
				if !m.canManage {
					m.closeEditor()
				}
			}
			if err == nil && done != nil {
				done()
			}
			if refreshErr == nil && modelSettingsPending(snapshot.Providers) {
				a.scheduleModelSettingsRefresh(m)
			}
		})
	}()
}

func (a *app) scheduleModelSettingsRefresh(m *modelManagement) {
	go func() {
		timer := time.NewTimer(700 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-m.ctx.Done():
		case <-timer.C:
			a.update(func() {
				if a.phone.models == m {
					// Refresh quietly while the host is finishing a test or fetch.
					previousError := m.err
					a.runModelSettings(m, contracts.Command{}, nil)
					m.err = previousError
				}
			})
		}
	}()
}

func modelSettingsPending(providers []contracts.ProviderConfiguration) bool {
	for _, provider := range providers {
		if provider.ModelFetch != nil && provider.ModelFetch.State == "fetching" || slices.ContainsFunc(provider.ModelChecks, func(check contracts.ModelCheck) bool {
			return check.State == "testing"
		}) {
			return true
		}
	}
	return false
}

func modelSettingsError(a *app, err error) string {
	if err != nil && strings.Contains(err.Error(), contracts.ErrProviderConfigurationChanged.Error()) {
		return a.t("Provider settings changed on the host. Reopen the editor and try again.")
	}
	return a.describe(err)
}
