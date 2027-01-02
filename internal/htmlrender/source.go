package htmlrender

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Source accepts a self-contained page or a regular HTML file in this workspace.
// No URLs or paths mentioned inside the document are read by the host.
func Source(cwd, inline, path string) (string, error) {
	if (inline == "") == (path == "") {
		return "", errors.New("provide exactly one of html or path")
	}
	if inline != "" {
		return inline, Validate(inline)
	}
	if filepath.IsAbs(path) {
		rel, err := filepath.Rel(cwd, path)
		if err != nil {
			return "", errors.New("HTML path must be inside the working directory")
		}
		path = rel
	}
	if !filepath.IsLocal(path) || !strings.EqualFold(filepath.Ext(path), ".html") {
		return "", errors.New("expected an .html file inside the working directory")
	}
	root, err := os.OpenRoot(cwd)
	if err != nil {
		return "", err
	}
	defer root.Close()
	info, err := root.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > MaxBytes {
		return "", errors.New("expected a regular HTML file up to 512 KiB")
	}
	file, err := root.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxBytes+1))
	if err != nil {
		return "", err
	}
	source := strings.TrimSpace(strings.TrimPrefix(string(data), "\uFEFF"))
	tag, _, found := strings.Cut(source, ">")
	parts := strings.Fields(tag)
	html := len(parts) > 0 && strings.EqualFold(parts[0], "<html")
	doctype := len(parts) >= 2 && strings.EqualFold(parts[0], "<!doctype") && strings.EqualFold(parts[1], "html")
	if !found || !html && !doctype {
		return "", errors.New("file must start with <!doctype html> or <html>")
	}
	return source, Validate(source)
}
