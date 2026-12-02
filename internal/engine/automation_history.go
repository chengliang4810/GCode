package engine

import "gcode/internal/contracts"

// Automation history is bounded: it is part of the snapshot and of the persisted
// index, so an unbounded log would keep growing the files a long-lived host
// rewrites. Running records are never dropped — they are the durable evidence
// that a prompt was accepted, and settlement still needs them.
const (
	// maxAutomationRunsPerDefinition caps the history kept for one automation.
	maxAutomationRunsPerDefinition = 200
	// maxAutomationRunsTotal caps the history kept for the whole host.
	maxAutomationRunsTotal = 1000
)

// trimAutomationRuns drops the oldest finished runs until both caps hold,
// preserving the append order of what remains.
func trimAutomationRuns(runs []contracts.AutomationRun) []contracts.AutomationRun {
	// The per-definition cap is the tighter one, so a slice within it fits both.
	if len(runs) <= maxAutomationRunsPerDefinition {
		return runs
	}
	kept := make(map[string]int, len(runs))
	for _, r := range runs {
		kept[r.AutomationID]++
	}
	drop := make([]bool, len(runs))
	remaining := len(runs)
	for i := range runs {
		if runs[i].Status == "running" {
			continue
		}
		if kept[runs[i].AutomationID] <= maxAutomationRunsPerDefinition && remaining <= maxAutomationRunsTotal {
			continue
		}
		drop[i] = true
		kept[runs[i].AutomationID]--
		remaining--
	}
	trimmed := make([]contracts.AutomationRun, 0, remaining)
	for i, r := range runs {
		if !drop[i] {
			trimmed = append(trimmed, r)
		}
	}
	return trimmed
}
