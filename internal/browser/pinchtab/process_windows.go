package pinchtab

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const chromeEnv = "GCODE_PINCHTAB_CHROME"

// PinchTab probes the binary with --version before launching it. On Windows
// that invocation can start a normal Chrome window with the user's profile.
// Only forward an actual isolated headless launch to Chrome.
func init() {
	chrome := os.Getenv(chromeEnv)
	dir := filepath.Dir(os.Getenv("PINCHTAB_CONFIG"))
	if chrome == "" || !strings.HasPrefix(filepath.Base(dir), "gcode-pinchtab-") || os.Getenv("TEMP") != dir {
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		os.Exit(0)
	}
	profile := filepath.Join(dir, "profiles", "isolated")
	if !filepath.IsAbs(chrome) || !slices.Contains(os.Args, "--remote-debugging-port=0") ||
		!slices.Contains(os.Args, "--headless=new") || !slices.Contains(os.Args, "--user-data-dir="+profile) {
		os.Exit(2)
	}
	cmd := exec.Command(chrome, os.Args[1:]...)
	cmd.Env = bridgeEnvironment(dir)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	hideWindow(cmd)
	if err := cmd.Run(); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func browserExecutable(cmd *exec.Cmd, chrome string) (string, error) {
	cmd.Env = append(cmd.Env, chromeEnv+"="+chrome)
	return os.Executable()
}

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
}

func startProcess(cmd *exec.Cmd) (func(), error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	cleanup := func() { windows.CloseHandle(job) }
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		cleanup()
		return nil, err
	}
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		cleanup()
		return nil, err
	}
	// The bridge starts Chrome lazily on our first authenticated /health.
	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err == nil {
		err = windows.AssignProcessToJobObject(job, proc)
		windows.CloseHandle(proc)
	}
	if err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		cleanup()
		return nil, err
	}
	return func() {
		defer cleanup()
		// Closing the last job handle requests termination but does not
		// wait for Chrome's children to release their profile files.
		if windows.TerminateJobObject(job, 1) != nil {
			return
		}
		var info struct { // JOBOBJECT_BASIC_ACCOUNTING_INFORMATION
			times                                 [4]int64
			pageFaults, total, active, terminated uint32
		}
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			err := windows.QueryInformationJobObject(job, windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil)
			if err != nil || info.active == 0 {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
	}, nil
}
