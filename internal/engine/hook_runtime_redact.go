package engine

import (
	"crypto/sha256"
	"encoding/json"
	"net/url"
	"os"
	"slices"
	"strings"

	"gcode/internal/agent"
	"gcode/internal/contracts"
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
	for _, config := range e.resources.MCP.Servers {
		secrets = append(secrets, config.Secrets()...)
	}
	for _, config := range e.resources.projectMCP.Servers {
		secrets = append(secrets, config.Secrets()...)
	}
	e.mu.Unlock()
	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		for _, name := range rule.AllowedEnvVars {
			if value := os.Getenv(name); value != "" {
				secrets = append(secrets, value)
			}
		}
		for key, value := range rule.Headers {
			if hookSensitiveKey(key) && !strings.Contains(value, "$") && value != "" {
				secrets = append(secrets, value)
			}
		}
	}
	variants := make([]string, 0, len(secrets)*3)
	for _, secret := range secrets {
		variants = append(variants, secret, url.QueryEscape(secret), url.PathEscape(secret))
		if encoded, err := json.Marshal(secret); err == nil && len(encoded) > 2 {
			variants = append(variants, string(encoded[1:len(encoded)-1]))
		}
	}
	slices.SortFunc(variants, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(a, b)
	})
	variants = slices.Compact(variants)
	encoded, _ := json.Marshal(variants)
	return newHookRedactor(variants), sha256.Sum256(encoded)
}

func hookSensitiveKey(key string) bool {
	key = strings.ToLower(key)
	for _, part := range []string{"token", "secret", "password", "credential", "api_key", "apikey", "authorization", "private_key"} {
		if strings.Contains(key, part) {
			return true
		}
	}
	return false
}

func redactHookResultWith(result agent.HookResult, redact func(string) string) agent.HookResult {
	result.Context = redact(result.Context)
	result.Reason = redact(result.Reason)
	result.SystemMessage = redact(result.SystemMessage)
	result.StopReason = redact(result.StopReason)
	result.InitialUserMessage = redact(result.InitialUserMessage)
	result.SessionTitle = redact(result.SessionTitle)
	if result.DisplayContent != nil {
		value := redact(*result.DisplayContent)
		result.DisplayContent = &value
	}
	return result
}
