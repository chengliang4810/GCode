// Package extension exports the unpacked Chrome extension shipped with GCode.
// Chrome itself handles installation, activeTab consent and permission expiry.
package extension

import (
	"bytes"
	"embed"
	"errors"
	"os"
	"path/filepath"

	"gcode/internal/browser"
	"gcode/internal/storage"
)

// ID is pinned by the public key in manifest.json.
const ID = "pchmhppgmhlenollkknfkkdbelmlcljf"

//go:embed manifest.json *.html *.css *.js
var assets embed.FS

// Export refreshes only the bundled files. A stable path lets Chrome reload
// the extension in place, independently of the location of GCode.exe.
func Export(directory string) (string, error) {
	const name = "chrome-extension"
	base, err := os.OpenRoot(directory)
	if err != nil {
		return "", err
	}
	defer base.Close()
	if err := base.Mkdir(name, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	root, err := storage.OpenRealDirectory(base, name)
	if err != nil {
		return "", err
	}
	defer root.Close()
	entries, err := assets.ReadDir(".")
	if err != nil {
		return "", err
	}
	if err := publish(root, "page.js", []byte(browser.ChromePageScript())); err != nil {
		return "", err
	}
	for _, entry := range entries {
		data, err := assets.ReadFile(entry.Name())
		if err != nil {
			return "", err
		}
		if err := publish(root, entry.Name(), data); err != nil {
			return "", err
		}
	}
	return filepath.Join(directory, name), nil
}

func publish(root *os.Root, name string, data []byte) error {
	if info, err := root.Lstat(name); err == nil && info.Mode().IsRegular() && info.Size() == int64(len(data)) {
		if current, err := root.ReadFile(name); err == nil && bytes.Equal(current, data) {
			return nil
		}
	}
	return storage.WriteBytesRoot(root, name, data)
}
