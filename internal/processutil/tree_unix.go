//go:build !windows

package processutil

import (
	"os/exec"
	"syscall"
)

// CancelProcessTree configures a command created with exec.CommandContext so
// cancellation terminates the child and its descendants. Call before Start.
func CancelProcessTree(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error { return syscall.Kill(-command.Process.Pid, syscall.SIGKILL) }
}
