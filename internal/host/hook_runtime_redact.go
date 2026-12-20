package host

import (
	"slices"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/hooks"
)

func (e *Host) hookTextRedactorState(sessionID string, rules []contracts.HookRule) (func(string) string, [32]byte) {
	secrets := e.mcpSessions.RedactionValues(sessionID)
	e.mu.Lock()
	var providers []model.Provider
	if accepted := e.runtimes[sessionID].LastModel(); accepted != nil {
		providers = accepted.Providers
	}
	if run := e.runs[sessionID]; run != nil {
		providers = run.Providers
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
