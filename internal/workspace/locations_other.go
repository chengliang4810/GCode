//go:build !windows

package workspace

// windowsVolumeRoots has no meaning off Windows; the caller uses the POSIX root.
func windowsVolumeRoots() []string { return nil }
