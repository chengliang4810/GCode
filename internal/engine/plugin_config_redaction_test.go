package engine

import (
	"strings"
	"sync"
	"testing"
)

// The oracle marks every byte covered by every overlapping occurrence. It is
// intentionally simple and independent of trie/failure-link implementation.
func overlappingRedactionOracle(text string, secrets []string) string {
	covered := make([]bool, len(text))
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		for from := 0; from < len(text); {
			i := strings.Index(text[from:], secret)
			if i < 0 {
				break
			}
			start := from + i
			for index := start; index < start+len(secret); index++ {
				covered[index] = true
			}
			from = start + 1
		}
	}
	var result strings.Builder
	for i := 0; i < len(text); {
		if !covered[i] {
			result.WriteByte(text[i])
			i++
			continue
		}
		result.WriteString(pluginRedactionMarker)
		for i < len(text) && covered[i] {
			i++
		}
	}
	return result.String()
}

func TestPluginConfigRedactorMatchesAllOverlapOracle(t *testing.T) {
	patterns := []string{"a", "aa", "ab", "bc", "abc", "bab"}
	for mask := 1; mask < 1<<len(patterns); mask++ {
		var secrets []string
		for i, pattern := range patterns {
			if mask&(1<<i) != 0 {
				secrets = append(secrets, pattern)
			}
		}
		redact := newPluginConfigRedactor(secrets)
		for encoded := 0; encoded < 729; encoded++ {
			var text [6]byte
			value := encoded
			for i := range text {
				text[i] = "abc"[value%3]
				value /= 3
			}
			input := string(text[:])
			if got, want := redact(input), overlappingRedactionOracle(input, secrets); got != want {
				t.Fatalf("overlap mismatch: secrets=%q input=%q got=%q want=%q", secrets, input, got, want)
			}
		}
	}
}

func TestPluginConfigCompiledRedactorIsReusableAndOwnsPatterns(t *testing.T) {
	secrets := []string{"bcdef", "ab"}
	redact := newPluginConfigRedactor(secrets)
	secrets[0], secrets[1] = "changed", "changed again"
	var workers sync.WaitGroup
	for range 16 {
		workers.Go(func() {
			for range 20 {
				if got := redact("[REDACTED] abcdef safe"); got != "[REDACTED] [REDACTED] safe" {
					t.Errorf("shared compiled matcher changed: %q", got)
				}
			}
		})
	}
	workers.Wait()
}
