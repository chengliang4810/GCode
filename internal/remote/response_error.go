package remote

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/remote/wire"
)

type responseError struct {
	status int
	detail string
	cause  error
}

func (e *responseError) Error() string {
	return fmt.Sprintf("remote host returned HTTP %d: %s", e.status, e.detail)
}
func (e *responseError) Unwrap() error { return e.cause }

func remoteFailure(path string, r *http.Response) error {
	defer r.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(r.Body, 2048))
	failure := &responseError{status: r.StatusCode, detail: strings.TrimSpace(string(body))}
	var reply struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &reply) != nil || reply.Error == "" {
		return failure
	}
	failure.cause = responseCause(path, r.StatusCode, reply.Error)
	if reply.Message != "" {
		failure.detail = reply.Message
	}
	return failure
}

func responseCause(path string, status int, code string) error {
	switch status {
	case http.StatusUnauthorized:
		if code == unauthorizedCode {
			return ErrUnauthorized
		}
		if path == "/v1/pair" && code == pairingInvalidCode {
			return ErrPairingCode
		}
	case http.StatusForbidden:
		if path == "/v1/screen" && code == ErrScreenDisabled.Error() {
			return ErrScreenDisabled
		}
		if code == forbiddenCode {
			return ErrScope
		}
	case http.StatusUpgradeRequired:
		if code == unsupportedCode {
			return ErrProtocol
		}
	case http.StatusTooManyRequests:
		if code == rateLimitCode {
			return ErrRateLimited
		}
	case http.StatusConflict:
		if path == "/v1/screen" && code == ErrScreenBusy.Error() {
			return ErrScreenBusy
		}
	case http.StatusGone:
		if path == "/v1/screen" && code == ErrScreenEnded.Error() {
			return ErrScreenEnded
		}
	case http.StatusNotImplemented:
		if path == "/v1/screen" && code == ErrScreenUnavailable.Error() {
			return ErrScreenUnavailable
		}
	case http.StatusInternalServerError:
		if path == "/v1/snapshot" && code == shellOverBudgetCode {
			return wire.ErrShellOverBudget
		}
	case http.StatusServiceUnavailable:
		if path == "/v1/commands" && code == unknownOutcomeCode {
			return ErrCommandOutcomeUnknown
		}
		if directoryRoute(path) && code == directoryBusyCode {
			return contracts.ErrDirectoryBrowseBusy
		}
	case http.StatusGatewayTimeout:
		if directoryRoute(path) && code == directoryTimeoutCode {
			return context.DeadlineExceeded
		}
	}
	return nil
}

func directoryRoute(path string) bool {
	return path == "/v1/directories" || path == "/v1/directory-locations" || path == "/v1/directory-create"
}
