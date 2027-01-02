package processutil

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// CancelProcessTree configures a command created with exec.CommandContext so
// cancellation terminates the child and its descendants. Call before Start.
func CancelProcessTree(command *exec.Cmd) {
	HideConsole(command)
	command.SysProcAttr.HideWindow = true
	command.Cancel = func() error {
		var result error
		err := command.Process.WithHandle(func(handle uintptr) {
			result = terminateTree(windows.Handle(handle), time.Now().Add(2*time.Second))
		})
		return errors.Join(err, result)
	}
}

// WaitDelay starts only after Cancel returns. Pin the whole tree before killing
// the root: a child can exit with its parent but leave a grandchild running.
func terminateTree(root windows.Handle, deadline time.Time) error {
	pid, err := windows.GetProcessId(root)
	if err != nil {
		return errors.Join(err, windows.TerminateProcess(root, 1))
	}
	created, err := processCreated(root)
	if err != nil {
		return errors.Join(err, windows.TerminateProcess(root, 1))
	}
	known := map[uint32]int64{pid: created}
	targets := []windows.Handle{root}
	var result error
	for {
		children, err := openDescendants(known, deadline)
		if err != nil {
			result = errors.Join(result, err)
		}
		for _, child := range children {
			defer windows.CloseHandle(child)
		}
		targets = append(targets, children...)
		if len(targets) == 0 {
			return result
		}
		for _, handle := range targets {
			if err := windows.TerminateProcess(handle, 1); err != nil && !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
				result = errors.Join(result, err)
			}
		}
		for _, handle := range targets {
			if err := waitForExit(handle, deadline); err != nil {
				return errors.Join(result, err)
			}
		}
		if time.Now().After(deadline) {
			return errors.Join(result, context.DeadlineExceeded)
		}
		// A process could have spawned another child during enumeration.
		targets = targets[:0]
	}
}

func waitForExit(handle windows.Handle, deadline time.Time) error {
	status, err := windows.WaitForSingleObject(handle, uint32(max(0, time.Until(deadline).Milliseconds())))
	if err != nil {
		return err
	}
	if status != windows.WAIT_OBJECT_0 {
		return context.DeadlineExceeded
	}
	return nil
}

func processCreated(handle windows.Handle) (int64, error) {
	var created, exited, kernel, user windows.Filetime
	err := windows.GetProcessTimes(handle, &created, &exited, &kernel, &user)
	return created.Nanoseconds(), err
}

func openDescendants(known map[uint32]int64, deadline time.Time) ([]windows.Handle, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)
	byParent := make(map[uint32][]uint32)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		byParent[entry.ParentProcessID] = append(byParent[entry.ParentProcessID], entry.ProcessID)
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	queue := make([]uint32, 0, len(known))
	for pid := range known {
		queue = append(queue, pid)
	}
	var children []windows.Handle
	var result error
	for len(queue) != 0 {
		parent := queue[0]
		queue = queue[1:]
		for _, pid := range byParent[parent] {
			if _, seen := known[pid]; seen {
				continue
			}
			if time.Now().After(deadline) {
				return children, errors.Join(result, context.DeadlineExceeded)
			}
			child, created, err := openChild(pid, parent, known[parent])
			if err != nil {
				// A vanished leaf needs no cleanup. If it had children, the
				// remaining subtree can no longer be identified safely.
				if errors.Is(err, os.ErrProcessDone) {
					if len(byParent[pid]) == 0 {
						continue
					}
					err = fmt.Errorf("process %d exited before its descendants could be verified", pid)
				}
				result = errors.Join(result, err)
				continue
			}
			if child != 0 {
				known[pid] = created
				children = append(children, child)
				queue = append(queue, pid)
			}
		}
	}
	return children, result
}

// Recheck the parent on the opened handle in case the child PID was reused
// after the snapshot. An older child belongs to a previous owner of the parent PID.
func openChild(pid, parent uint32, parentCreated int64) (windows.Handle, int64, error) {
	const access = windows.PROCESS_TERMINATE | windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.SYNCHRONIZE
	child, err := windows.OpenProcess(access, false, pid)
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return 0, 0, os.ErrProcessDone
	}
	if err != nil {
		return 0, 0, err
	}
	var info windows.PROCESS_BASIC_INFORMATION
	err = windows.NtQueryInformationProcess(child, windows.ProcessBasicInformation, unsafe.Pointer(&info), uint32(unsafe.Sizeof(info)), nil)
	created, timeErr := processCreated(child)
	if err != nil || timeErr != nil || info.InheritedFromUniqueProcessId != uintptr(parent) || created < parentCreated {
		windows.CloseHandle(child)
		return 0, 0, errors.Join(err, timeErr)
	}
	return child, created, nil
}
