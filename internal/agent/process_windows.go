package agent

import (
	"os/exec"
	"strconv"
	"syscall"

	"gcode/internal/processutil"
)

func prepareProcess(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	processutil.HideConsole(command)
	command.Cancel = func() error {
		kill := exec.Command("taskkill", "/PID", strconv.Itoa(command.Process.Pid), "/T", "/F")
		processutil.HideConsole(kill)
		return kill.Run()
	}
}
