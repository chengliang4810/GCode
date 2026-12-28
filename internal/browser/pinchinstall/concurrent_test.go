package pinchinstall

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/processutil"
)

func TestConcurrentInstallProcesses(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	if dir := os.Getenv("GCODE_PINCHTAB_TEST_CHILD"); dir != "" {
		tr := localRelease(t, func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintln(os.Stdout, "downloading")
			io.Copy(io.Discard, os.Stdin)
			io.WriteString(w, payload)
		})
		if _, err := testAsset().install(ctx, dir, tr); err != nil {
			t.Fatal(err)
		}
		return
	}

	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(ctx, exe, "-test.run=^TestConcurrentInstallProcesses$")
	processutil.HideConsole(child)
	child.Dir = dir
	child.Env = []string{"GCODE_PINCHTAB_TEST_CHILD=" + dir, "TMP=" + dir, "TEMP=" + dir, "TMPDIR=" + dir}
	input, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	child.Stderr = os.Stderr
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if child.ProcessState == nil {
			cancel()
			child.Wait()
		}
	}()
	log := bufio.NewReader(output)
	if line, err := log.ReadString('\n'); err != nil || line != "downloading\n" {
		t.Fatalf("installer did not reach download: %q, %v", line, err)
	}
	tr := localRelease(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("second process downloaded the asset")
		w.WriteHeader(http.StatusConflict)
	})
	wait, stop := context.WithTimeout(ctx, 125*time.Millisecond)
	defer stop()
	if _, err := testAsset().install(wait, dir, tr); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiting for another install: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, cacheDir(), executableName())); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("published before verification: %v", err)
	}
	if err := input.Close(); err != nil {
		t.Fatal(err)
	}
	path, err := testAsset().install(ctx, dir, tr)
	if err != nil {
		t.Fatal(err)
	}
	remaining, err := io.ReadAll(log)
	if err = errors.Join(err, child.Wait()); err != nil {
		t.Fatalf("child: %v, %s", err, remaining)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != payload {
		t.Fatalf("installed file: %q, %v", data, err)
	}
	assertCache(t, dir, licenseName, executableName())
}
