//go:build e2e && !windows

package e2e

// backgroundMainWindow reports whether this platform can move the app out of
// the foreground; the island's real panel is checked where it can.
func backgroundMainWindow(int) bool { return false }

func restoreMainWindow(int) {}
