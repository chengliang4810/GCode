package main

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestEnforceSingleInstance(t *testing.T) {
	for _, tc := range []struct {
		name           string
		allow, enforce string
		want           bool
	}{
		// Plain `go test` binaries carry no package metadata.
		{"unpackaged default", "", "", false},
		{"allow wins over enforce", "1", "1", false},
		{"environ forces dev build", "", "1", true},
		{"environ ignored with allow", "1", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GCODE_ALLOW_MULTIPLE_INSTANCE", tc.allow)
			t.Setenv("GCODE_ENFORCE_SINGLE_INSTANCE", tc.enforce)
			if mygo.App.IsPackaged() {
				t.Skip("packaged test binary: the unpackaged default does not apply")
			}
			if got := enforceSingleInstance(); got != tc.want {
				t.Fatalf("enforceSingleInstance() = %v, want %v", got, tc.want)
			}
		})
	}
}
