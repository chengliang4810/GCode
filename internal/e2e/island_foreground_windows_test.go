//go:build e2e && windows

package e2e

import (
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	swMinimize = 6
	swRestore  = 9
)

var (
	islandUser32 = windows.NewLazySystemDLL("user32.dll")

	islandEnumWindows         = islandUser32.NewProc("EnumWindows")
	islandGetWindowText       = islandUser32.NewProc("GetWindowTextW")
	islandGetWindowThread     = islandUser32.NewProc("GetWindowThreadProcessId")
	islandShowWindow          = islandUser32.NewProc("ShowWindow")
	islandSetForegroundWindow = islandUser32.NewProc("SetForegroundWindow")
	islandGetForegroundWindow = islandUser32.NewProc("GetForegroundWindow")
	islandAttachThreadInput   = islandUser32.NewProc("AttachThreadInput")

	islandGetCursorPos     = islandUser32.NewProc("GetCursorPos")
	islandSetCursorPos     = islandUser32.NewProc("SetCursorPos")
	islandGetSystemMetrics = islandUser32.NewProc("GetSystemMetrics")
)

type islandPoint struct{ X, Y int32 }

const (
	smCXScreen = 0
	smCYScreen = 1
)

// parkCursor moves the real pointer to the primary screen's bottom-right
// corner, away from the island, so its hover expansion does not depend on
// where the user happened to leave the mouse. The returned function puts the
// pointer back.
func parkCursor() func() {
	var previous islandPoint
	islandGetCursorPos.Call(uintptr(unsafe.Pointer(&previous)))
	width, _, _ := islandGetSystemMetrics.Call(smCXScreen)
	height, _, _ := islandGetSystemMetrics.Call(smCYScreen)
	islandSetCursorPos.Call(width-1, height-1)
	return func() {
		islandSetCursorPos.Call(uintptr(previous.X), uintptr(previous.Y))
	}
}

// foregroundMainWindow brings GCode's main window to the foreground, as a
// click on it does, and reports whether it found the window. A test process
// is often not the foreground process, so Windows may refuse the first
// request; attaching to the foreground thread's input lets the retry through.
func foregroundMainWindow(pid int) bool {
	hwnd, ok := findMainWindow(uint32(pid))
	if !ok {
		return false
	}
	islandShowWindow.Call(hwnd, swRestore)
	if set, _, _ := islandSetForegroundWindow.Call(hwnd); set != 0 {
		return true
	}
	// AttachThreadInput applies to the calling thread, so keep this goroutine
	// on one OS thread across the calls.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	foreground, _, _ := islandGetForegroundWindow.Call()
	thread, _, _ := islandGetWindowThread.Call(foreground, 0)
	current := uintptr(windows.GetCurrentThreadId())
	islandAttachThreadInput.Call(current, thread, 1)
	set, _, _ := islandSetForegroundWindow.Call(hwnd)
	islandAttachThreadInput.Call(current, thread, 0)
	return set != 0
}

// backgroundMainWindow moves GCode's main window out of the foreground, as
// switching to another app does, so the island (hidden while the app is in
// front) shows as a real panel. It reports whether it found the window.
func backgroundMainWindow(pid int) bool {
	hwnd, ok := findMainWindow(uint32(pid))
	if !ok {
		return false
	}
	islandShowWindow.Call(hwnd, swMinimize)
	return true
}

func restoreMainWindow(pid int) {
	foregroundMainWindow(pid)
}

func findMainWindow(pid uint32) (uintptr, bool) {
	var found uintptr
	callback := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		var windowPID uint32
		islandGetWindowThread.Call(hwnd, uintptr(unsafe.Pointer(&windowPID)))
		if windowPID != pid {
			return 1
		}
		var title [256]uint16
		islandGetWindowText.Call(hwnd, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
		if windows.UTF16ToString(title[:]) != "GCode" {
			return 1
		}
		found = hwnd
		return 0
	})
	islandEnumWindows.Call(callback, 0)
	return found, found != 0
}
