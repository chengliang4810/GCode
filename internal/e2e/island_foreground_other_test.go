//go:build e2e && !windows

package e2e

// foregroundMainWindow reports whether this platform can bring the app to the
// foreground; the app is expected to open in front there.
func foregroundMainWindow(int) bool { return false }

// backgroundMainWindow reports whether this platform can move the app out of
// the foreground; the island's real panel is checked where it can.
func backgroundMainWindow(int) bool { return false }

func restoreMainWindow(int) {}

// parkCursor leaves the pointer where it is where the platform cannot move it.
func parkCursor() func() { return func() {} }
