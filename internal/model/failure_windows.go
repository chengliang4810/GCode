package model

import (
	"errors"

	"golang.org/x/sys/windows"
)

// Winsock errors do not match Go's POSIX errno values on Windows.
func winsockUnavailable(err error, dialing bool) bool {
	return errors.Is(err, windows.WSAENETDOWN) || errors.Is(err, windows.WSAENETUNREACH) ||
		errors.Is(err, windows.WSAEHOSTUNREACH) || errors.Is(err, windows.ERROR_NETWORK_UNREACHABLE) ||
		errors.Is(err, windows.ERROR_HOST_UNREACHABLE) || (dialing && errors.Is(err, windows.WSAETIMEDOUT))
}
