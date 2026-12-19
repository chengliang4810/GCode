package engine

import (
	"context"

	"gcode/internal/contracts"
	"gcode/internal/diagnostics"
)

func (e *Engine) diagnosticSecretsLocked() []string {
	values := []string{e.state.Settings.General.WebSearch.Token}
	for _, p := range e.providers {
		values = append(values, p.APIKey)
	}
	for _, h := range e.state.Settings.Hooks {
		for _, value := range h.Headers {
			values = append(values, value)
		}
	}
	return values
}

func (e *Engine) ExportDiagnostics(ctx context.Context) ([]byte, error) {
	e.mu.Lock()
	if err := e.checkLocked(ctx); err != nil {
		e.mu.Unlock()
		return nil, err
	}
	dir, err := e.storage.Resolve(e.storage.ActiveRootID())
	secrets := e.diagnosticSecretsLocked()
	report := diagnostics.Summary{Detailed: e.state.Settings.General.RecordModelWire, Providers: len(e.providers), Sessions: len(e.state.Sessions), Running: len(e.runs)}
	for _, run := range e.state.Runs {
		if run.Status == contracts.RunStatusFailed {
			report.Failed++
		}
	}
	e.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return diagnostics.Export(ctx, dir, report, diagnostics.NewRedactor(secrets...))
}
