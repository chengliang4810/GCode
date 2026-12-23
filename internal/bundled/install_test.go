package bundled

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestNeverPublishDamagedPayload(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err = publish(root, "rg", strings.NewReader("invalid"), 0700, "invalid digest"); err == nil {
		t.Fatal("accepted incorrect checksum")
	}
	entries, err := os.ReadDir(root.Name())
	if err != nil || len(entries) != 0 {
		t.Fatalf("invalid stage left behind: %v %v", entries, err)
	}
}

func TestConcurrentPublishKeepsWinner(t *testing.T) {
	const data = "complete and verified file"
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(data)))
	const name = "asset"
	if os.Getenv("GCODE_RIPGREP_CHILD") == "stage" {
		root, err := os.OpenRoot(".")
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		if err := publish(root, name, os.Stdin, 0600, sum); err != nil {
			t.Fatal(err)
		}
		return
	}
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(ctx, binary, "-test.run=^TestConcurrentPublishKeepsWinner$")
	child.Dir = dir
	child.Env = append(os.Environ(), "GCODE_RIPGREP_CHILD=stage")
	input, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	child.Stdout, child.Stderr = &log, &log
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if child.ProcessState == nil {
			cancel()
			_ = child.Wait()
		}
	}()
	for {
		files, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == 1 && strings.HasPrefix(files[0].Name(), ".stage-") {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("publisher did not stage asset")
		case <-time.After(5 * time.Millisecond):
		}
	}
	if err := publish(root, name, strings.NewReader(data), 0600, sum); err != nil {
		t.Fatal(err)
	}
	first, err := root.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := input.Write([]byte(data)); err != nil {
		t.Fatal(err)
	}
	if err := input.Close(); err != nil {
		t.Fatal(err)
	}
	if err := child.Wait(); err != nil {
		t.Fatalf("concurrent publish: %v %s", err, &log)
	}
	latest, err := root.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(first, latest) {
		t.Fatal("late publisher replaced an already verified file")
	}
}
