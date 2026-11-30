//go:build windows

package desktop

import (
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

var (
	islandDWM    = windows.NewLazySystemDLL("dwmapi.dll")
	islandDWMSet = islandDWM.NewProc("DwmSetWindowAttribute")
	islandHasDWM = islandDWMSet.Find() == nil
)

const (
	dwmwaWindowCornerPreference = 33
	dwmwaBorderColor            = 34
	dwmWindowCornerDoNotRound   = 1
	dwmColorNone                = 0xFFFFFFFE
)

// A frameless panel that paints its own top-edge capsule must not keep the
// Windows 11 frame: DWM draws a light border over the content edges and
// rounds the window corners, which shows as a gap above the capsule even
// though the window itself sits at the screen's top edge. Older Windows
// returns an error for these attributes, which is ignored.
func configureIslandWindow(window *mygo.Window) {
	hwnd := window.NativeHandle()
	if hwnd == 0 || !islandHasDWM {
		return
	}
	set := func(attribute uintptr, value uint32) {
		islandDWMSet.Call(hwnd, attribute, uintptr(unsafe.Pointer(&value)), unsafe.Sizeof(value))
	}
	set(dwmwaWindowCornerPreference, dwmWindowCornerDoNotRound)
	set(dwmwaBorderColor, dwmColorNone)
}
