package contracts

import "testing"

func TestMatchReasoningLevel(t *testing.T) {
	tests := []struct {
		name      string
		levels    []string
		requested string
		want      string
		ok        bool
	}{
		{name: "exact", levels: []string{"low", "medium"}, requested: "medium", want: "medium", ok: true},
		{name: "up before down", levels: []string{"low", "max"}, requested: "medium", want: "max", ok: true},
		{name: "down when no up", levels: []string{"minimal", "low"}, requested: "medium", want: "low", ok: true},
		{name: "default minimum positive", levels: []string{"max", "none", "low"}, want: "low", ok: true},
		{name: "none exact only", levels: []string{"low", "none"}, requested: "none", want: "none", ok: true},
		{name: "none does not upgrade", levels: []string{"low"}, requested: "none", ok: false},
		{name: "no positive default", levels: []string{"none"}, ok: false},
		{name: "unknown request", levels: []string{"low", "high"}, requested: "ultra", ok: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, ok := MatchReasoningLevel(test.levels, test.requested)
			if got != test.want || ok != test.ok {
				t.Fatalf("MatchReasoningLevel(%v, %q) = %q, %v; want %q, %v", test.levels, test.requested, got, ok, test.want, test.ok)
			}
		})
	}
}
