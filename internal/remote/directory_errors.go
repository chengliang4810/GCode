package remote

import (
	"context"
	"errors"
	"net/http"

	"gcode/internal/contracts"
)

func writeDirectoryError(w http.ResponseWriter, err error) {
	status, code := http.StatusBadRequest, "directory-invalid"
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		status, code = http.StatusGatewayTimeout, directoryTimeoutCode
	case errors.Is(err, contracts.ErrDirectoryBrowseBusy):
		status, code = http.StatusServiceUnavailable, directoryBusyCode
	}
	writeProtocolError(w, status, ProtocolError{Error: code, Message: err.Error()})
}
