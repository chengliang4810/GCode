package contracts

import (
	"context"

	"gcode/internal/diagnostics"
)

type DiagnosticsService interface {
	ExportDiagnostics(context.Context) ([]byte, error)
	ListModelRequests(context.Context, diagnostics.RequestQuery) (diagnostics.RequestList, error)
	ReadModelRequest(context.Context, string, diagnostics.RequestView) (string, error)
}
