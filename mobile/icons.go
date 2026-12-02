package main

import (
	"embed"
	"sync"

	"github.com/egoist/mygo/ui"
)

// The phone draws with a handful of the desktop's bundled Solar line icons:
// the same artwork, the same license, and the same 24-unit grid, so a folder
// on the phone and a folder on the desktop are one drawing rather than two
// approximations. The shared files are byte-for-byte copies of
// internal/assets/data/icons/*.svg (see icons/README.md); the phone does not
// import internal/assets, because that package embeds the desktop's 8 MB of
// fonts, diagrams and brand artwork, and an APK pays for every byte of it.
//
//go:embed icons/*.svg
var iconFiles embed.FS

var iconCache sync.Map

// icon returns one of the phone's bundled icons by its file name without the
// extension. An unknown name returns nil, and the caller leaves it out rather
// than drawing a substitute: a made-up glyph reads as a different command.
func icon(name string) *ui.SVG {
	if cached, ok := iconCache.Load(name); ok {
		return cached.(*ui.SVG)
	}
	data, err := iconFiles.ReadFile("icons/" + name + ".svg")
	if err != nil {
		return nil
	}
	parsed, err := ui.ParseSVG(data)
	if err != nil {
		return nil
	}
	actual, _ := iconCache.LoadOrStore(name, parsed)
	return actual.(*ui.SVG)
}
