//go:build !windows

package storage

// The recorder creates the directory with mode 0700.
func protectWireCaptureDirectory(string) error { return nil }
