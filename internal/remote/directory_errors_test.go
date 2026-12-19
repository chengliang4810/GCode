package remote

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func TestRemoteDirectoryHostErrorRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cause  error
		status int
	}{
		{"deadline", context.DeadlineExceeded, http.StatusGatewayTimeout},
		{"busy", contracts.ErrDirectoryBrowseBusy, http.StatusServiceUnavailable},
		{"invalid", errors.New("device not found"), http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, path := range []string{"/v1/directories", "/v1/directory-locations", "/v1/directory-create"} {
				w := httptest.NewRecorder()
				writeDirectoryError(w, fmt.Errorf("host directory query: %w", tc.cause))
				err := remoteFailure(path, w.Result())
				if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("HTTP %d:", tc.status)) || !strings.Contains(err.Error(), "host directory query") {
					t.Fatalf("host error lost status or context: %v", err)
				}
				if errors.Is(err, context.DeadlineExceeded) != (tc.status == http.StatusGatewayTimeout) ||
					errors.Is(err, contracts.ErrDirectoryBrowseBusy) != (tc.status == http.StatusServiceUnavailable) {
					t.Fatalf("incorrect host error classification: %v", err)
				}
			}
		})
	}
}

func TestRemoteDirectoryErrorMappingDoesNotAffectOtherRoutes(t *testing.T) {
	for _, status := range []int{http.StatusGatewayTimeout, http.StatusServiceUnavailable} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				http.Error(w, "unrelated endpoint failure", status)
			}))
			defer server.Close()
			client, err := NewClient(server.URL, strings.Repeat("fixture-", 4))
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			_, err = client.Snapshot(context.Background())
			if err == nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, contracts.ErrDirectoryBrowseBusy) {
				t.Fatalf("unrelated HTTP error was classified as a directory failure: %v", err)
			}
		})
	}
}

func TestOnlyMatchingErrorCodesRoutesAndStatusesRecoverBusinessErrors(t *testing.T) {
	for _, test := range []struct {
		path   string
		status int
		code   string
		cause  error
	}{
		{"/v1/directories", 503, "upstream", contracts.ErrDirectoryBrowseBusy},
		{"/v1/directories", 504, "gateway", context.DeadlineExceeded},
		{"/v1/snapshot", 503, directoryBusyCode, contracts.ErrDirectoryBrowseBusy},
		{"/v1/plan", 409, "conflict", contracts.ErrPlanChanged},
		{"/v1/plan/confirm", 400, planChangedCode, contracts.ErrPlanChanged},
		{"/v1/snapshot", 401, "proxy", ErrUnauthorized},
		{"/v1/pair", 403, "origin", ErrScope},
	} {
		recorder := httptest.NewRecorder()
		writeProtocolError(recorder, test.status, ProtocolError{Error: test.code, Message: test.cause.Error()})
		if err := remoteFailure(test.path, recorder.Result()); err == nil || errors.Is(err, test.cause) {
			t.Errorf("misclassified %s %d %s: %v", test.path, test.status, test.code, err)
		}
	}
}
