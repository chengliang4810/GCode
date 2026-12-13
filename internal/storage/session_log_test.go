package storage

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiagnosticLogRestartsAtSizeLimit(t *testing.T) {
	store := runtimeTestStore(t)
	write := func(line string) {
		t.Helper()
		if err := AppendDiagnosticLog(store, "performance", "gcode", []byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	write("sample\n")
	path := filepath.Join(store.Directory(), "logs", "performance", "gcode.log")
	if err := os.Truncate(path, RuntimeLogMaxFileBytes-1); err != nil {
		t.Fatal(err)
	}
	write("\n")
	if info, err := os.Stat(path); err != nil || info.Size() != RuntimeLogMaxFileBytes {
		t.Fatalf("last byte not appended: %v, %v", info, err)
	}
	write("new\n")
	write("next\n")
	if data, err := os.ReadFile(path); err != nil || string(data) != "new\nnext\n" {
		t.Fatalf("unexpected log after rotation: %d bytes, %v", len(data), err)
	}
}
