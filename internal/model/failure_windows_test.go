package model

import (
	"net"
	"net/url"
	"os"
	"testing"

	"golang.org/x/sys/windows"
)

func TestRetryWindowsNetworkFailures(t *testing.T) {
	for _, test := range []struct {
		name, op string
		code     error
		wait     bool
	}{
		{"network down", "dial", windows.WSAENETDOWN, true},
		{"no route", "dial", windows.WSAENETUNREACH, true},
		{"host unreachable", "dial", windows.WSAEHOSTUNREACH, true},
		{"network unreachable", "dial", windows.ERROR_NETWORK_UNREACHABLE, true},
		{"no route to host", "dial", windows.ERROR_HOST_UNREACHABLE, true},
		{"connect timeout", "dial", windows.WSAETIMEDOUT, true},
		{"read timeout", "read", windows.WSAETIMEDOUT, false},
		{"refused", "dial", windows.WSAECONNREFUSED, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := &url.Error{Op: "Post", Err: &net.OpError{Op: test.op, Net: "tcp", Err: os.NewSyscallError(test.op, test.code)}}
			failure := ClassifyFailure(providerConnectionError("connect", err, ""))
			if !failure.Retryable || (failure.Reason == RetryWaitingForNetwork) != test.wait {
				t.Fatalf("unexpected failure classification: %+v", failure)
			}
		})
	}
}
