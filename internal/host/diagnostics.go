package host

import (
	"context"

	"gcode/internal/contracts"
	"gcode/internal/diagnostics"
)

func (e *Host) diagnosticSecretsLocked() []string {
	var values []string
	for _, p := range e.providers {
		values = append(values, p.APIKey)
	}
	for _, server := range e.servers.MCP.Servers {
		values = append(values, server.Secrets()...)
	}
	for _, server := range e.servers.Project.Servers {
		values = append(values, server.Secrets()...)
	}
	for _, h := range e.state.Settings.Hooks {
		for _, value := range h.Headers {
			values = append(values, value)
		}
	}
	return values
}

func (e *Host) ExportDiagnostics(ctx context.Context) ([]byte, error) {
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

func (e *Host) captureSource(ctx context.Context) (string, diagnostics.Redactor, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.checkLocked(ctx); err != nil {
		return "", diagnostics.Redactor{}, err
	}
	dir, err := e.storage.Resolve(e.storage.ActiveRootID())
	return dir, diagnostics.NewRedactor(e.diagnosticSecretsLocked()...), err
}

func (e *Host) ListModelRequests(ctx context.Context, query diagnostics.RequestQuery) (diagnostics.RequestList, error) {
	dir, redactor, err := e.captureSource(ctx)
	if err != nil {
		return diagnostics.RequestList{}, err
	}
	state := e.storage.LogDiskState()
	list, err := diagnostics.ListRequests(ctx, dir, redactor, query)
	list.Disk = state
	return list, err
}

func (e *Host) ReadModelRequest(ctx context.Context, id string, view diagnostics.RequestView) (string, error) {
	dir, redactor, err := e.captureSource(ctx)
	if err != nil {
		return "", err
	}
	return diagnostics.ReadRequest(ctx, dir, id, view, redactor)
}
