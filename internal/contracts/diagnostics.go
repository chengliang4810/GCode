package contracts

import "context"

type DiagnosticsService interface {
	ExportDiagnostics(context.Context) ([]byte, error)
}
