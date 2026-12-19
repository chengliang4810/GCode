//go:build (!windows && !linux && !darwin) || (!amd64 && !arm64) || ios || android

package ripgrep

var archive []byte

var digest string
