package processutil

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestProcessTreeHelper(t *testing.T) {
	if len(os.Args) < 4 || os.Args[len(os.Args)-2] != "processutil-tree" {
		return
	}
	depth, err := strconv.Atoi(os.Args[len(os.Args)-1])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(strconv.Itoa(depth), []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
		t.Fatal(err)
	}
	var parent windows.Handle
	if depth == 1 {
		parent, err = windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(os.Getppid()))
		if err != nil {
			t.Fatal(err)
		}
		defer windows.CloseHandle(parent)
	}
	if depth > 0 {
		child := exec.Command(os.Args[0], "-test.run=^TestProcessTreeHelper$", "processutil-tree", strconv.Itoa(depth-1))
		HideConsole(child)
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		if depth == 1 {
			// Exit with the parent while leaving the grandchild running.
			_, _ = windows.WaitForSingleObject(parent, 20000)
			os.Exit(0)
		}
		defer child.Wait()
	}
	time.Sleep(20 * time.Second)
}

func treeHandle(t *testing.T, dir string, depth int) windows.Handle {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, err := os.ReadFile(filepath.Join(dir, strconv.Itoa(depth)))
		if err == nil && len(data) > 0 {
			id, err := strconv.ParseUint(string(data), 10, 32)
			if err != nil {
				t.Fatal(err)
			}
			handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(id))
			if err != nil {
				t.Fatal(err)
			}
			return handle
		}
		if time.Now().After(deadline) {
			t.Fatalf("process at depth %d did not start: %v", depth, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Count the two object types acquired by cancellation. A new Go runtime
// thread can also add timers and event handles to the process-wide total.
func treeHandleCounts(t *testing.T, process, snapshot windows.Handle) (int, int) {
	t.Helper()
	// PROCESS_HANDLE_SNAPSHOT_INFORMATION with PROCESS_HANDLE_TABLE_ENTRY_INFO.
	var table struct {
		count uintptr
		_     uintptr
		items [1024]struct {
			handle windows.Handle
			_      [2]uintptr
			_      uint32
			kind   uint32
			_      [2]uint32
		}
	}
	err := windows.NtQueryInformationProcess(windows.CurrentProcess(), windows.ProcessHandleInformation, unsafe.Pointer(&table), uint32(unsafe.Sizeof(table)), nil)
	if err != nil {
		t.Fatal(err)
	}
	var processKind, snapshotKind uint32
	counts := make(map[uint32]int)
	for _, item := range table.items[:table.count] {
		counts[item.kind]++
		switch item.handle {
		case process:
			processKind = item.kind
		case snapshot:
			snapshotKind = item.kind
		}
	}
	if processKind == 0 || snapshotKind == 0 || processKind == snapshotKind {
		t.Fatal("could not identify process and snapshot handle types")
	}
	t.Logf("handles total=%d process=%d snapshot=%d", table.count, counts[processKind], counts[snapshotKind])
	return counts[processKind], counts[snapshotKind]
}

func TestCancelProcessTree(t *testing.T) {
	other := exec.Command(os.Args[0], "-test.run=^TestProcessTreeHelper$", "processutil-tree", "0")
	other.Dir = t.TempDir()
	HideConsole(other)
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = other.Process.Kill()
		_ = other.Wait()
	}()
	unrelated := treeHandle(t, other.Dir, 0)
	defer windows.CloseHandle(unrelated)
	if err := waitForExit(unrelated, time.Now()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("live process reported as exited: %v", err)
	}
	for _, mismatch := range []struct {
		parent uint32
		born   int64
	}{
		{uint32(os.Getppid()), 0},
		{uint32(os.Getpid()), time.Now().Add(time.Minute).UnixNano()},
	} {
		child, _, err := openChild(uint32(other.Process.Pid), mismatch.parent, mismatch.born)
		if child != 0 {
			windows.CloseHandle(child)
			t.Fatal("accepted a child with the wrong parent or a reused parent PID")
		}
		if err != nil {
			t.Fatal(err)
		}
	}

	run := func(direct bool) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestProcessTreeHelper$", "processutil-tree", "2")
		cmd.Dir = t.TempDir()
		CancelProcessTree(cmd)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if cmd.ProcessState == nil {
				cancel()
				_ = cmd.Wait()
			}
		}()
		var tree [3]windows.Handle
		for i := range tree {
			tree[i] = treeHandle(t, cmd.Dir, i)
			defer windows.CloseHandle(tree[i])
		}
		start := time.Now()
		if direct {
			if err := cmd.Cancel(); err != nil {
				t.Fatal(err)
			}
		} else {
			cancel()
		}
		if err := cmd.Wait(); err == nil || cmd.ProcessState.Success() {
			t.Fatal("cancelled command reported success")
		}
		if elapsed := time.Since(start); elapsed > 3*time.Second {
			t.Fatalf("cancellation took %s", elapsed)
		}
		for i, handle := range tree {
			if err := waitForExit(handle, time.Now()); err != nil {
				t.Fatalf("process at depth %d still live after cancel: %v", i, err)
			}
		}
	}
	run(true)
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(snapshot)
	processes, snapshots := treeHandleCounts(t, unrelated, snapshot)
	for range 3 {
		run(false)
	}
	if p, s := treeHandleCounts(t, unrelated, snapshot); p != processes || s != snapshots {
		t.Errorf("process handles %d -> %d, snapshot handles %d -> %d", processes, p, snapshots, s)
	}
	if err := waitForExit(unrelated, time.Now()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("unrelated process affected: %v", err)
	}
}
