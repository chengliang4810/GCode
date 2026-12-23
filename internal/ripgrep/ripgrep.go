package ripgrep

import (
	_ "embed"
	"fmt"
	"os"

	"gcode/internal/bundled"
)

const version = "15.2.0"

//go:embed LICENSE-MIT
var license []byte

func Path() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("ripgrep cache: %w", err)
	}
	return install(cache)
}

func install(cache string) (string, error) {
	return bundled.Install(cache, "rg", version, digest, archive, license)
}
