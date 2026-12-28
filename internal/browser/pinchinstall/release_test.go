package pinchinstall

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

func pinnedManifest(t *testing.T) string {
	t.Helper()
	var manifest strings.Builder
	for _, goos := range []string{"darwin", "linux", "windows"} {
		for _, arch := range []string{"amd64", "arm64"} {
			a, err := release(goos, arch)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&manifest, "%s  %s\n", a.digest, a.name)
		}
	}
	return manifest.String()
}

func TestPinnedRelease(t *testing.T) {
	// GitHub API digest for the checksums.txt asset, independent of the six pins.
	const want = "97945394bd768fc606e5be46b2ae838745ae99beb6c9f507376e64410949a30a"
	got := fmt.Sprintf("%x", sha256.Sum256([]byte(pinnedManifest(t))))
	if Version != "v0.15.2" || got != want {
		t.Fatalf("unexpected release %s, checksums.txt SHA-256 %s", Version, got)
	}
	for _, platform := range []string{"linux/386", "windows/arm", "freebsd/amd64", "darwin/riscv64"} {
		goos, arch, _ := strings.Cut(platform, "/")
		if _, err := release(goos, arch); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("unsupported %s: %v", platform, err)
		}
	}
}
