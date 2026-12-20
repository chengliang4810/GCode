package hooks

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

func Redactor(secrets []string, rules []contracts.HookRule) (func(string) string, [32]byte) {
	for _, rule := range rules {
		for key, value := range rule.Headers {
			if !hookSensitiveKey(key) || value == "" {
				continue
			}
			secrets = append(secrets, value)
			if kind, secret, ok := strings.Cut(value, " "); ok && (strings.EqualFold(kind, "Bearer") || strings.EqualFold(kind, "Basic")) {
				secrets = append(secrets, strings.TrimSpace(secret))
			}
		}
		if !rule.Enabled {
			continue
		}
		for _, name := range rule.AllowedEnvVars {
			if value := os.Getenv(name); value != "" {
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
	key = strings.ReplaceAll(strings.ToLower(key), "-", "_")
	if key == "key" || strings.HasSuffix(key, "_key") {
		return true
	}
	for _, part := range []string{"token", "secret", "password", "credential", "api_key", "apikey", "authorization", "private_key", "cookie"} {
		if strings.Contains(key, part) {
			return true
		}
	}
	return false
}

func RedactResult(result agent.HookResult, redact func(string) string) agent.HookResult {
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
