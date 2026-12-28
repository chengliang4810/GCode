// Package pinchinstall locates and installs the standalone PinchTab executable.
package pinchinstall

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

const Version = "v0.15.2"

const releaseURL = "https://github.com/pinchtab/pinchtab/releases/download/" + Version + "/"

type asset struct {
	name   string
	size   int64
	digest string
}

// Pinned from checksums.txt and the corresponding GitHub release asset metadata.
func release(goos, arch string) (asset, error) {
	var a asset
	a.name = "pinchtab-" + goos + "-" + arch
	switch goos + "/" + arch {
	case "darwin/amd64":
		a.size, a.digest = 29392160, "85579b0539167c0d9e9f1d79118c49846ad705a1c5081f70815422ba8ff002ea"
	case "darwin/arm64":
		a.size, a.digest = 27545218, "304201bae3528024e2dc32e59391fc7bebd38ad3f8206df91ef876299c7b989c"
	case "linux/amd64":
		a.size, a.digest = 28737801, "0bb4f97a1c92f94bcdbadffc39dc6985a4757c88a77876bbcb42142191e8202d"
	case "linux/arm64":
		a.size, a.digest = 26673314, "e3343f84d1fffd430821eaa5d509ad454418a09b516b07eff81f6bb5266052ff"
	case "windows/amd64":
		a.size, a.digest = 29242368, "387e6d49b70fe6e82247391275123abe45922bebcb6f6316f3837413661e8703"
	case "windows/arm64":
		a.size, a.digest = 26840576, "969271dc94956aebdc2d6c55f5916e3edbad73e9a9ab89037c22e09c32c20233"
	default:
		return asset{}, fmt.Errorf("pinchtab %s for %s/%s: %w", Version, goos, arch, os.ErrNotExist)
	}
	if goos == "windows" {
		a.name += ".exe"
	}
	return a, nil
}

func executableName() string {
	if runtime.GOOS == "windows" {
		return "pinchtab.exe"
	}
	return "pinchtab"
}

func cacheDir() string {
	return filepath.Join("tools", "pinchtab-"+Version+"-"+runtime.GOOS+"-"+runtime.GOARCH)
}
