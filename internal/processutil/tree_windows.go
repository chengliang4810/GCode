package processutil

import (
	"os/exec"
	"strconv"
	"syscall"
)

// CancelProcessTree configures a command created with exec.CommandContext so
// cancellation terminates the child and its descendants. Call before Start.
func CancelProcessTree(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	HideConsole(command)
	command.Cancel = func() error {
		kill := exec.Command("taskkill", "/PID", strconv.Itoa(command.Process.Pid), "/T", "/F")
		HideConsole(kill)
		return kill.Run()
	}
}
