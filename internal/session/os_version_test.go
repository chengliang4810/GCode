package session

import (
	"runtime"
	"strings"
	"testing"
)

func TestHostOSVersion(t *testing.T) {
	got := osVersion()
	if got == "" || strings.ContainsAny(got, "\r\n") || got != osVersion() {
		t.Fatalf("invalid host version %q", got)
	}
	switch runtime.GOOS {
	case "darwin", "windows", "linux":
		if got == "unknown" {
			t.Fatalf("missing version on %s", runtime.GOOS)
		}
	default:
		if got != "unknown" {
			t.Fatalf("unexpected version %q on %s", got, runtime.GOOS)
		}
	}
	t.Logf("OS version: %s", got)
}
