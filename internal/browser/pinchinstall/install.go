package pinchinstall

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gcode/internal/githubaccess"
)

// Ensure reuses a detected executable or installs one on user request.
// Host startup must use Locate, which never downloads or writes files.
func Ensure(ctx context.Context, directory string) (string, error) {
	path, err := Locate(directory)
	if err == nil || !errors.Is(err, os.ErrNotExist) || os.Getenv("GCODE_PINCHTAB") != "" {
		return path, err
	}
	return Install(ctx, directory)
}

// Install installs the pinned release under Store.ConfigDirectory().
func Install(ctx context.Context, directory string) (string, error) {
	a, err := release(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	return a.install(ctx, directory, githubaccess.Transport())
}

func (a asset) install(ctx context.Context, directory string, transport http.RoundTripper) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !absolutePath(directory) {
		return "", errors.New("pinchtab requires an absolute application directory")
	}
	root, err := openCache(directory, true)
	if err != nil {
		return "", err
	}
	defer root.Close()
	lock, err := lockCache(ctx, root)
	if err != nil {
		return "", err
	}
	defer lock.Close()

	name := executableName()
	path := filepath.Join(directory, cacheDir(), name)
	info, err := root.Lstat(name)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err == nil && !info.Mode().IsRegular() {
		return "", errors.New("invalid pinchtab cache entry")
	}
	if err == nil && a.verify(root, name) == nil {
		if err := installLicense(ctx, root); err != nil {
			return "", err
		}
		return path, nil
	}
	temp := ".download-" + rand.Text()
	file, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	defer root.Remove(temp)
	err = a.download(ctx, transport, file)
	if err == nil {
		err = file.Chmod(0700)
	}
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return "", err
	}
	if err := a.verify(root, temp); err != nil {
		return "", err
	}
	if err := installLicense(ctx, root); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := root.Rename(temp, name); err != nil {
		return "", err
	}
	return path, nil
}

func lockCache(ctx context.Context, root *os.Root) (*os.File, error) {
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		lock, err := tryLock(root)
		if lock != nil || err != nil {
			return lock, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-tick.C:
		}
	}
}

func (a asset) download(ctx context.Context, transport http.RoundTripper, file *os.File) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releaseURL+a.name, nil)
	if err != nil {
		return err
	}
	// Request the exact release bytes from the origin via the project transport.
	req.Header.Set("Accept-Encoding", "identity")
	client := http.Client{Transport: transport, CheckRedirect: checkRedirect}
	resp, err := client.Do(req)
	if err != nil {
		// A GitHub CDN URL may include signed query parameters.
		if e, ok := errors.AsType[*url.Error](err); ok {
			err = e.Err
		}
		return fmt.Errorf("download %s: %w", a.name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: HTTP %d", a.name, resp.StatusCode)
	}
	if resp.ContentLength >= 0 && resp.ContentLength != a.size {
		return fmt.Errorf("invalid content length for %s", a.name)
	}
	return a.checksum(file, resp.Body)
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	u := req.URL
	// GitHub's production release asset path contains PinchTab's repository ID.
	id, ok := strings.CutPrefix(u.EscapedPath(), "/github-production-release-asset/1158432527/")
	if len(via) != 1 || req.Response == nil || req.Response.Header.Get("Location") != u.String() ||
		u.Scheme != "https" || u.Host != "release-assets.githubusercontent.com" ||
		u.User != nil || u.Fragment != "" || !ok || id == "" || strings.ContainsAny(id, "/%.") {
		return errors.New("unexpected pinchtab download redirect")
	}
	return nil
}
