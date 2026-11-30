//go:build e2e && windows

package e2e

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	swMinimize = 6
	swRestore  = 9
)

var islandUser32 = windows.NewLazySystemDLL("user32.dll")

// backgroundMainWindow moves GCode's main window out of the foreground, as
// switching to another app does, so the island (hidden while the app is in
// front) shows as a real panel. It reports whether it found the window.
func backgroundMainWindow(pid int) bool {
	hwnd, ok := findMainWindow(uint32(pid))
	if !ok {
		return false
	}
	islandUser32.NewProc("ShowWindow").Call(hwnd, swMinimize)
	return true
}

func restoreMainWindow(pid int) {
	hwnd, ok := findMainWindow(uint32(pid))
	if !ok {
		return
	}
	islandUser32.NewProc("ShowWindow").Call(hwnd, swRestore)
	islandUser32.NewProc("SetForegroundWindow").Call(hwnd)
}

func findMainWindow(pid uint32) (uintptr, bool) {
	var found uintptr
	callback := syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		var windowPID uint32
		islandUser32.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&windowPID)))
		if windowPID != pid {
			return 1
		}
		var title [256]uint16
		islandUser32.NewProc("GetWindowTextW").Call(hwnd, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
		if windows.UTF16ToString(title[:]) != "GCode" {
			return 1
		}
		found = hwnd
		return 0
	})
	islandUser32.NewProc("EnumWindows").Call(callback, 0)
	return found, found != 0
}
