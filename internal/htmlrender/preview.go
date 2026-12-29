package htmlrender

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"gcode/internal/processutil"
)

// Preview opens only our wrapper in a separate, short-lived browser profile.
// No debugging port, shared tab, or local web server is needed.
func Preview(ctx context.Context, chrome, source string, dark bool, width int) (layout Size, screenshot []byte, resultErr error) {
	if width < 240 || width > 1600 {
		return Size{}, nil, errors.New("width must be 240 to 1600 CSS pixels")
	}
	page, err := Document(source, dark)
	if err != nil {
		return Size{}, nil, err
	}
	// Chrome can enforce a minimum window width even for a narrower screenshot.
	page = strings.Replace(page, "<iframe ", fmt.Sprintf(`<iframe style="width:%dpx;height:1000px" `, width), 1)
	dir, err := os.MkdirTemp("", "gcode-html-preview-")
	if err != nil {
		return Size{}, nil, err
	}
	defer func() {
		// A platform helper may briefly keep a profile file open on Windows.
		for delay := 20 * time.Millisecond; ; delay *= 2 {
			err := os.RemoveAll(dir)
			if err == nil {
				return
			}
			if delay >= time.Second {
				resultErr = errors.Join(resultErr, fmt.Errorf("remove HTML preview: %w", err))
				return
			}
			time.Sleep(delay)
		}
	}()
	entry := filepath.Join(dir, "preview.html")
	shot := filepath.Join(dir, "preview.png")
	if err := os.WriteFile(entry, []byte(page), 0600); err != nil {
		return Size{}, nil, err
	}
	location := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(entry), "/")}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, chrome,
		"--headless=new", "--user-data-dir="+filepath.Join(dir, "profile"),
		"--no-first-run", "--no-default-browser-check", "--disable-background-networking",
		"--disable-extensions", "--disable-sync", "--disable-gpu", "--disable-component-update",
		"--host-resolver-rules=MAP * ~NOTFOUND", "--force-device-scale-factor=1",
		fmt.Sprintf("--window-size=%d,1000", width), "--virtual-time-budget=1200",
		"--dump-dom", "--screenshot="+shot, location.String())
	cmd.Dir = dir
	processutil.CancelProcessTree(cmd)
	// Chrome helpers can inherit stdout. Bound the pipe drain after a successful
	// exit and require a valid layout report and screenshot before returning.
	var dom bytes.Buffer
	cmd.Stdout = &dom
	cmd.WaitDelay = 500 * time.Millisecond
	err = cmd.Run()
	if ctx.Err() != nil {
		return Size{}, nil, ctx.Err()
	}
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return Size{}, nil, fmt.Errorf("headless preview: %w", err)
	}
	_, after, _ := bytes.Cut(dom.Bytes(), []byte("<title>"))
	title, _, _ := bytes.Cut(after, []byte("</title>"))
	size, ok := ParseSize(string(title))
	if !ok || size.Width != width {
		return Size{}, nil, errors.New("browser could not measure HTML layout")
	}
	image, err := os.ReadFile(shot)
	if err != nil {
		return Size{}, nil, err
	}
	return size, image, nil
}
