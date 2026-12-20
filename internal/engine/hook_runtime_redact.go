package engine

import (
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/hooks"
	"slices"
)

func (e *Engine) hookTextRedactorState(sessionID string, rules []contracts.HookRule) (func(string) string, [32]byte) {
	secrets := e.mcpSessions.RedactionValues(sessionID)
	e.mu.Lock()
	if token := e.state.Settings.General.WebSearch.Token; token != "" {
		secrets = append(secrets, token)
	}
	var providers []model.Provider
	if accepted := e.runtimes[sessionID].LastModel(); accepted != nil {
		providers = accepted.Providers
	}
	if run := e.runs[sessionID]; run != nil {
		providers = run.Providers
		if token := run.General.WebSearch.Token; token != "" {
			secrets = append(secrets, token)
		}
	}
	for _, provider := range slices.Concat(e.providers, providers) {
		if provider.APIKey != "" {
			secrets = append(secrets, provider.APIKey)
		}
	}
	for _, config := range e.servers.MCP.Servers {
		secrets = append(secrets, config.Secrets()...)
	}
	for _, config := range e.servers.Project.Servers {
		secrets = append(secrets, config.Secrets()...)
	}
	rules = slices.Concat(e.state.Settings.Hooks, rules)
	e.mu.Unlock()
	return hooks.Redactor(secrets, rules)
}
