package assets

import (
	"bytes"
	_ "embed"
	"image/color"
	"image/png"
	"sync"

	"github.com/egoist/mygo/ui"
)

// The application mark with the dark tile removed, for system tinting.
//
//go:embed branding/menu-bar.svg
var menuBarSVG []byte
var appMark = sync.OnceValues(func() (*ui.SVG, error) {
	return ui.ParseSVG(menuBarSVG)
})

// AppMark supplies the tintable GCode mark used by the tray and the empty editor.
func AppMark() (*ui.SVG, error) { return appMark() }

var menuBarIcon = sync.OnceValues(func() ([]byte, error) {
	mark, err := AppMark()
	if err != nil {
		return nil, err
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, mark.Image(32, 32, color.Black)); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
})

func MenuBarIcon() ([]byte, error) { return menuBarIcon() }
