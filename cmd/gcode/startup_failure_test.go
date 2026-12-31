package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteStartupFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "startup-failure.log")
	err := writeStartupFailure(path, os.ErrInvalid)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), os.ErrInvalid.Error()) {
		t.Fatalf("startup failure log = %q", data)
	}
}

func TestStartupFailurePathUsesDefaultDirectory(t *testing.T) {
	path := startupFailurePath(" ")
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, ".gcode", "logs", "startup-failure.log")
	if path != want {
		t.Fatalf("startup failure path = %q", path)
	}
}
