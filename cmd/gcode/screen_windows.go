package main

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"unicode/utf16"
	"unsafe"

	"gcode/internal/remote"
	"github.com/kbinani/screenshot"
	"github.com/lxn/win"
	"golang.org/x/image/draw"
)

func newSharedScreen(allowed map[string]bool) remote.ScreenService {
	return &sharedScreen{allowed: allowed, apply: desktopAction}
}

func desktopAction(a remote.ScreenAction) ([]byte, error) {
	bounds := screenshot.GetDisplayBounds(0)
	if bounds.Empty() {
		return nil, errors.New("没有可用的主屏幕")
	}
	switch a.Action {
	case "frame":
		frame, err := screenshot.CaptureRect(bounds)
		if err != nil {
			return nil, err
		}
		if bounds.Dx() > 1440 {
			scaled := image.NewRGBA(image.Rect(0, 0, 1440, 1440*bounds.Dy()/bounds.Dx()))
			draw.ApproxBiLinear.Scale(scaled, scaled.Bounds(), frame, frame.Bounds(), draw.Src, nil)
			frame = scaled
		}
		var buf bytes.Buffer
		err = jpeg.Encode(&buf, frame, &jpeg.Options{Quality: 75})
		return buf.Bytes(), err
	case "click", "right":
		x, y := bounds.Min.X+int(a.X*float64(bounds.Dx()-1)), bounds.Min.Y+int(a.Y*float64(bounds.Dy()-1))
		if !win.SetCursorPos(int32(x), int32(y)) {
			return nil, errors.New("无法移动鼠标")
		}
		down, up := uint32(win.MOUSEEVENTF_LEFTDOWN), uint32(win.MOUSEEVENTF_LEFTUP)
		if a.Action == "right" {
			down, up = win.MOUSEEVENTF_RIGHTDOWN, win.MOUSEEVENTF_RIGHTUP
		}
		inputs := [2]win.MOUSE_INPUT{{Type: win.INPUT_MOUSE, Mi: win.MOUSEINPUT{DwFlags: down}}, {Type: win.INPUT_MOUSE, Mi: win.MOUSEINPUT{DwFlags: up}}}
		if win.SendInput(2, unsafe.Pointer(&inputs[0]), int32(unsafe.Sizeof(inputs[0]))) != 2 {
			return nil, errors.New("当前窗口无法接收鼠标输入")
		}
	case "text", "enter", "backspace":
		var keys []win.KEYBD_INPUT
		add := func(k win.KEYBDINPUT) {
			keys = append(keys, win.KEYBD_INPUT{Type: win.INPUT_KEYBOARD, Ki: k})
			k.DwFlags |= win.KEYEVENTF_KEYUP
			keys = append(keys, win.KEYBD_INPUT{Type: win.INPUT_KEYBOARD, Ki: k})
		}
		switch a.Action {
		case "text":
			for _, ch := range utf16.Encode([]rune(a.Text)) {
				add(win.KEYBDINPUT{WScan: ch, DwFlags: win.KEYEVENTF_UNICODE})
			}
		case "enter":
			add(win.KEYBDINPUT{WVk: win.VK_RETURN})
		case "backspace":
			add(win.KEYBDINPUT{WVk: win.VK_BACK})
		}
		if len(keys) > 0 && int(win.SendInput(uint32(len(keys)), unsafe.Pointer(&keys[0]), int32(unsafe.Sizeof(keys[0])))) != len(keys) {
			return nil, errors.New("当前窗口无法接收键盘输入")
		}
	}
	return nil, nil
}
