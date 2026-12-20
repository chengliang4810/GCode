package ripgrep

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestInstallBundledSearch(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "搜索 缓存")
	t.Setenv("PATH", "")
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			p, err := install(cache)
			if err != nil {
				t.Error(err)
				return
			}
			exe, err := os.ReadFile(p)
			if err != nil || fmt.Sprintf("%x", sha256.Sum256(exe)) != digest {
				t.Errorf("invalid binary in cache: %v", err)
			}
		})
	}
	wg.Wait()
	p, err := install(cache)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(p), "LICENSE-MIT"))
	if err != nil || !bytes.Equal(data, license) {
		t.Fatal("license not installed", err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = install(cache); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(p)
	if err != nil || !os.SameFile(info, after) || info.ModTime() != after.ModTime() {
		t.Fatal("binary unnecessarily rewritten", err)
	}
	if err = os.WriteFile(p, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	recovered, err := install(cache)
	if err != nil || recovered != p {
		t.Fatal("damaged binary not repaired", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, p, "--version").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "ripgrep "+version) {
		t.Fatalf("unexpected executable: %s, %v", out, err)
	}
	if runtime.GOOS != "windows" {
		if err = os.Chmod(p, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = install(cache); err != nil {
			t.Fatal(err)
		}
		repaired, err := os.Stat(p)
		if err != nil || repaired.Mode().Perm() != 0700 {
			t.Fatalf("mode not repaired: %v %v", repaired, err)
		}
	}
	entries, err := os.ReadDir(filepath.Dir(p))
	if err != nil || len(entries) != 2 {
		t.Fatalf("unexpected files: %v %v", entries, err)
	}
}

func TestBundledSearchHonorsIgnoreRules(t *testing.T) {
	cwd := t.TempDir()
	if err := os.Mkdir(filepath.Join(cwd, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{".gitignore": "ignored/\n", "visible/中文.txt": "one\nneedle\n", "ignored/secret.txt": "needle", "other.md": "hello"} {
		target := filepath.Join(cwd, name)
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	exe, err := install(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--files", "--glob", "*.txt"}, "visible/中文.txt"},
		{[]string{"--line-number", "--", "needle"}, "visible/中文.txt:2:needle"},
	} {
		cmd := exec.CommandContext(t.Context(), exe, append([]string{"--no-config", "--path-separator", "/"}, tc.args...)...)
		cmd.Dir = cwd
		out, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != tc.want {
			t.Fatalf("%v returned %q: %v", tc.args, out, err)
		}
	}
}

func TestNeverPublishDamagedPayload(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err = publish(root, "rg", strings.NewReader("invalid"), 0700, digest); err == nil {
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
