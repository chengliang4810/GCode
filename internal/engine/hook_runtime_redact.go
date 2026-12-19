package engine

import (
	"gcode/internal/contracts"
	"gcode/internal/session/hooks"
	"slices"
)

func (e *Engine) hookTextRedactorState(sessionID string, rules []contracts.HookRule) (func(string) string, [32]byte) {
	secrets := e.mcpSessions.RedactionValues(sessionID)
	e.mu.Lock()
	if token := e.state.Settings.General.WebSearch.Token; token != "" {
		secrets = append(secrets, token)
	}
	providers := e.taskModels[sessionID].providers
	if run := e.runs[sessionID]; run != nil {
		providers = run.providers
		if token := run.general.WebSearch.Token; token != "" {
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
