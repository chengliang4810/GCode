//go:build !windows

package pinchtab

import (
	"os/exec"
	"syscall"
)

func browserExecutable(_ *exec.Cmd, chrome string) (string, error) { return chrome, nil }

func startProcess(cmd *exec.Cmd) (func(), error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return func() { syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }, nil
}
