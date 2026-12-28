//go:build integration

package frameworkpin

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestReplayPinnedPatches(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	lock, err := VerifySource(root)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "mod", "download", "-json", lock.Module+"@"+lock.UpstreamVersion)
	cmd.Dir = root
	data, err := cmd.Output()
	if err != nil {
		t.Fatalf("download upstream: %v\n%s", err, data)
	}
	var upstream struct{ Dir, Sum string }
	if err := json.Unmarshal(data, &upstream); err != nil {
		t.Fatal(err)
	}
	if upstream.Dir == "" || upstream.Sum != lock.UpstreamSum {
		t.Fatalf("unexpected upstream module: %+v", upstream)
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(upstream.Dir)); err != nil {
		t.Fatal(err)
	}
	for _, patch := range lock.Patches {
		path := filepath.Join(root, patch.Path)
		for _, flags := range [][]string{{"--check"}, nil} {
			args := append([]string{"-c", "core.autocrlf=false", "apply"}, flags...)
			cmd := exec.Command("git", append(args, path)...)
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%s: %v\n%s", patch.Path, err, out)
			}
		}
	}
	digest, count, err := TreeHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	if digest != lock.TreeSHA256 || count != lock.FileCount {
		t.Fatalf("replayed MyGo: %s (%d files), want %s (%d files)", digest, count, lock.TreeSHA256, lock.FileCount)
	}
}
