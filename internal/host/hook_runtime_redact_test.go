package host

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/session/hooks"
)

func TestHookRedactsHeadersFromAllDiagnosticForms(t *testing.T) {
	for _, key := range []string{"X-Key", "X-Api-Key", "Proxy-Authorization", "Cookie", "X-Private_Key-Backup"} {
		t.Run(key, func(t *testing.T) {
			token := "hook-secret +/\"\\&中文"
			core := &Host{state: contracts.Snapshot{Settings: contracts.Settings{
				Hooks: []contracts.HookRule{{ID: "hook", Type: "http", Headers: map[string]string{key: token}}},
			}}}
			encoded, _ := json.Marshal(token)
			text := strings.Join([]string{token, url.QueryEscape(token), url.PathEscape(token), string(encoded[1 : len(encoded)-1])}, " | ")
			redact, _ := core.hookTextRedactorState("", nil)
			result := hooks.RedactResult(agent.HookResult{
				Context: text, Reason: text, SystemMessage: text, StopReason: text,
				InitialUserMessage: text, SessionTitle: text, DisplayContent: &text,
			}, redact)
			data, _ := json.Marshal(result)
			for _, value := range []string{token, url.QueryEscape(token), url.PathEscape(token)} {
				if strings.Contains(string(data), value) {
					t.Fatalf("hook credential remained in hook result")
				}
			}
			if strings.Contains(redact(text), string(encoded[1:len(encoded)-1])) {
				t.Fatal("JSON-escaped credential remained in diagnostics")
			}
			if redact("ordinary output") != "ordinary output" {
				t.Fatal("redaction changed unrelated output")
			}
		})
	}
}
