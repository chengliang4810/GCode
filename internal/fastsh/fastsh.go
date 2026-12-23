package fastsh

import (
	_ "embed"
	"os"

	"gcode/internal/bundled"
)

//go:embed LICENSE-MIT
var license []byte

func Path() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return bundled.Install(cache, "fastsh", "1.6.0", digest, archive, license)
}
