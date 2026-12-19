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
		result.WriteString(hookRedactionMarker)
		for i < len(text) && covered[i] {
			i++
		}
	}
	return result.String()
}

func TestHookRedactorMatchesAllOverlapOracle(t *testing.T) {
	patterns := []string{"a", "aa", "ab", "bc", "abc", "bab"}
	for mask := 1; mask < 1<<len(patterns); mask++ {
		var secrets []string
		for i, pattern := range patterns {
			if mask&(1<<i) != 0 {
				secrets = append(secrets, pattern)
			}
		}
		redact := newHookRedactor(secrets)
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

func TestHookCompiledRedactorIsReusableAndOwnsPatterns(t *testing.T) {
	secrets := []string{"bcdef", "ab"}
	redact := newHookRedactor(secrets)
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

func TestHookRedactionPreservesMarkersAndMatchesLongestAtSamePosition(t *testing.T) {
	got := newHookRedactor([]string{"secret-long", "secret", "REDACTED"})("[REDACTED] secret-long secret")
	if got != "[REDACTED] [REDACTED] [REDACTED]" {
		t.Fatalf("redaction changed marker or leaked secret suffix: %q", got)
	}
}

func TestHookRedactionCoversAllOverlappingSecrets(t *testing.T) {
	for _, test := range []struct {
		name, text string
		secrets    []string
		want       string
	}{
		{name: "later longer secret", text: "abcdef", secrets: []string{"bcdef", "ab"}, want: "[REDACTED]"},
		{name: "overlap chain", text: "abcdefgh", secrets: []string{"ab", "bcdef", "fgh"}, want: "[REDACTED]"},
		{name: "later match covers several earlier spans", text: "a-b-c", secrets: []string{"a", "c", "a-b-c"}, want: "[REDACTED]"},
		{name: "UTF8 overlap", text: "甲乙丙丁", secrets: []string{"甲乙", "乙丙丁"}, want: "[REDACTED]"},
		{name: "protected marker", text: "[REDACTED] abcdef [REDACTED]", secrets: []string{"bcdef", "ab", "REDACTED"}, want: "[REDACTED] [REDACTED] [REDACTED]"},
		{name: "disjoint matches preserve gaps", text: "abc -- xyz", secrets: []string{"abc", "xyz"}, want: "[REDACTED] -- [REDACTED]"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := newHookRedactor(test.secrets)(test.text); got != test.want {
				t.Fatalf("overlapping credential bytes escaped redaction: got=%q want=%q", got, test.want)
			}
		})
	}
}
