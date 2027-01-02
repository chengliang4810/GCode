package pinchtab

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"gcode/internal/browser"
)

const loopback = "127.0.0.1"

// FindChrome resolves an explicit executable or searches standard install
// locations. It never launches a browser or inspects a browser profile.
func FindChrome(path string) (string, error) {
	candidates := []string{path}
	if path == "" {
		switch runtime.GOOS {
		case "windows":
			for _, root := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
				if dir := os.Getenv(root); dir != "" {
					candidates = append(candidates, filepath.Join(dir, "Google", "Chrome", "Application", "chrome.exe"),
						filepath.Join(dir, "Chromium", "Application", "chrome.exe"))
				}
			}
		case "darwin":
			candidates = []string{
				"/Applications/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing",
				"/Applications/Chromium.app/Contents/MacOS/Chromium",
				"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			}
		default:
			candidates = []string{"google-chrome-stable", "google-chrome", "chromium", "chromium-browser"}
		}
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if p, err := exec.LookPath(candidate); err == nil && (runtime.GOOS != "windows" || strings.EqualFold(filepath.Ext(p), ".exe")) {
			return filepath.Abs(p)
		}
	}
	return "", fmt.Errorf("could not find a Chrome or Chromium executable: %w", browser.ErrUnavailable)
}

func bridgeEnvironment(dir string) []string {
	var env []string
	for _, key := range []string{"SystemRoot", "WINDIR", "ProgramFiles", "ProgramFiles(x86)", "LANG", "LC_ALL", "TZ"} {
		if val := os.Getenv(key); val != "" {
			env = append(env, key+"="+val)
		}
	}
	for _, key := range []string{"HOME", "USERPROFILE", "TMP", "TEMP", "TMPDIR", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR"} {
		env = append(env, key+"="+dir)
	}
	if runtime.GOOS != "windows" {
		env = append(env, "PATH=/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin")
	} else {
		env = append(env, "APPDATA="+filepath.Join(dir, "AppData", "Roaming"), "LOCALAPPDATA="+filepath.Join(dir, "AppData", "Local"))
	}
	return append(env, "PINCHTAB_CONFIG="+filepath.Join(dir, "config.json"))
}

func writeJSON(path string, data any) error {
	buf, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return os.WriteFile(path, buf, 0600)
}

func writeConfig(dir, binary, token string) error {
	if runtime.GOOS == "windows" {
		// Chrome needs the standard Windows directories to exist to verify
		// that its user-data-dir is different from the default.
		for _, folder := range []string{"AppData/Roaming", "AppData/Local"} {
			if err := os.MkdirAll(filepath.Join(dir, folder), 0700); err != nil {
				return err
			}
		}
	}
	profile := filepath.Join(dir, "profiles", "isolated", "Default")
	if err := os.MkdirAll(profile, 0700); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(profile, "Preferences"), map[string]any{
		"download_restrictions":      3,
		"download":                   map[string]any{"default_directory": filepath.Join(dir, "downloads"), "prompt_for_download": true},
		"credentials_enable_service": false,
		"profile": map[string]any{"password_manager_enabled": false, "default_content_setting_values": map[string]int{
			"automatic_downloads": 2, "geolocation": 2, "notifications": 2, "media_stream_mic": 2, "media_stream_camera": 2, "clipboard": 2, "popups": 2,
		}},
	}); err != nil {
		return err
	}
	// v0.15.2 only honors disableDefaultStealthArgs on this provider.
	// Always supply stock Chrome, no fingerprint options or provider discovery.
	return writeJSON(filepath.Join(dir, "config.json"), map[string]any{
		"server":   map[string]any{"bind": loopback, "token": token, "stateDir": dir, "logLevel": "error", "retainNetworkBodies": false},
		"profiles": map[string]string{"baseDir": filepath.Join(dir, "profiles"), "defaultProfile": "isolated"},
		// Port zero gives Chrome its own ephemeral loopback listener and
		// preserves the browser's native automation indicator.
		"multiInstance": map[string]int{"instancePortStart": 0, "instancePortEnd": 0},
		"browser": map[string]any{"defaultTarget": "isolated", "extensionPaths": []string{}, "targets": map[string]any{
			"isolated": map[string]any{
				"provider": "cloak", "binary": binary, "cloak": map[string]bool{"disableDefaultStealthArgs": true},
				"extraFlags": "--force-device-scale-factor=1 --disable-component-update --disable-background-mode",
			},
		}},
		"instanceDefaults": map[string]any{"mode": "headless", "noRestore": true, "humanize": false, "dialogAutoAccept": false,
			"maxTabs": 1, "maxParallelTabs": 1, "tabPolicy": map[string]any{"eviction": "reject", "restore": false}},
		"security": map[string]any{
			"allowEvaluate": false, "allowMacro": false, "allowScreencast": false, "allowDownload": false,
			"allowCookies": false, "allowUpload": false, "allowClipboard": false, "allowStateExport": false,
			"allowNetworkIntercept": false, "allowFileScheme": false, "enableActionGuards": true,
			"attach":         map[string]bool{"enabled": false, "forwardProxyAuth": false},
			"allowedDomains": []string{"*"},
			"idpi":           map[string]bool{"enabled": true, "strictMode": true, "scanContent": true, "wrapContent": true},
		},
		"autoSolver":    map[string]bool{"enabled": false, "autoTrigger": false, "triggerOnNavigate": false, "triggerOnAction": false, "llmFallback": false},
		"observability": map[string]any{"activity": map[string]bool{"enabled": false}},
	})
}

type bridge struct {
	dir, base, token string
	client           *http.Client
	cmd              *exec.Cmd
	exited           chan struct{}
}

func (e *Engine) start(ctx context.Context) (*bridge, error) {
	if e.executable == "" {
		return nil, browser.ErrUnavailable
	}
	exe, err := exec.LookPath(e.executable)
	if err != nil {
		return nil, fmt.Errorf("PinchTab not found: %w", browser.ErrUnavailable)
	}
	exe, err = filepath.Abs(exe)
	if err != nil {
		return nil, err
	}
	chrome, err := FindChrome(e.chrome)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "gcode-pinchtab-")
	if err != nil {
		return nil, err
	}
	b := &bridge{dir: dir, token: rand.Text() + rand.Text(), exited: make(chan struct{}),
		client: &http.Client{Transport: &http.Transport{MaxConnsPerHost: 1, MaxResponseHeaderBytes: 64 << 10},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	ready := false
	defer func() {
		if !ready {
			b.stop()
		}
	}()
	// Let the kernel assign the port. Read the bridge's own private registration
	// before sending any authorization header.
	cmd := exec.Command(exe, "bridge", "--bind", loopback, "--port", "0")
	cmd.Dir = dir
	cmd.Env = bridgeEnvironment(dir)
	binary, err := browserExecutable(cmd, chrome)
	if err != nil {
		return nil, err
	}
	if err := writeConfig(dir, binary, b.token); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cleanup, err := startProcess(cmd)
	if err != nil {
		return nil, fmt.Errorf("start PinchTab: %w", err)
	}
	b.cmd = cmd
	go func() {
		cmd.Wait()
		cleanup()
		close(b.exited)
	}()
	if err := b.connect(ctx); err != nil {
		return nil, err
	}
	ready = true
	return b, nil
}

func (b *bridge) connect(ctx context.Context) error {
	pattern := fmt.Sprintf("bridge-%d-*.json", b.cmd.Process.Pid)
	registry := filepath.Join(b.dir, "bridges")
	tick := time.NewTicker(40 * time.Millisecond)
	defer tick.Stop()
	for b.base == "" {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-b.exited:
			return fmt.Errorf("PinchTab bridge exited during startup: %w", browser.ErrUnavailable)
		case <-tick.C:
		}
		entries, err := os.ReadDir(registry)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if match, _ := filepath.Match(pattern, entry.Name()); !match {
				continue
			}
			data, err := os.ReadFile(filepath.Join(registry, entry.Name()))
			if err != nil {
				return err
			}
			var rec struct {
				PID                                     int
				Address, Port, CDPIdentity, BrowserType string
			}
			if err := json.Unmarshal(data, &rec); err != nil {
				return err
			}
			port, err := strconv.ParseUint(rec.Port, 10, 16)
			if err != nil || port == 0 || rec.Address != loopback || rec.PID != b.cmd.Process.Pid || rec.CDPIdentity != "" || rec.BrowserType != "cloak" {
				return fmt.Errorf("unexpected PinchTab registration: %w", browser.ErrUnavailable)
			}
			b.base = "http://" + loopback + ":" + strconv.Itoa(int(port))
			break
		}
	}
	var health struct{ Status, Version string }
	if err := b.json(ctx, "/health", nil, &health); err != nil {
		return err
	}
	if health.Status != "ok" || strings.TrimPrefix(health.Version, "v") != "0.15.2" {
		return fmt.Errorf("expected PinchTab v0.15.2: %w", browser.ErrUnavailable)
	}
	var status struct {
		Headless, PinchTabOverlaysDisabled bool
		LaunchMode                         string
		Flags                              map[string]bool
		FingerprintSeed                    string
	}
	if err := b.json(ctx, "/stealth/status", nil, &status); err != nil {
		return err
	}
	if !status.Headless || status.LaunchMode != "allocator" || !status.PinchTabOverlaysDisabled || !status.Flags["pinchtabStealthArgsDisabled"] || status.FingerprintSeed != "" {
		return fmt.Errorf("PinchTab isolation settings rejected: %w", browser.ErrUnavailable)
	}
	return nil
}

func (b *bridge) stop() error {
	b.client.CloseIdleConnections()
	if b.cmd != nil {
		b.cmd.Process.Kill()
		<-b.exited
	}
	deadline := time.Now().Add(10 * time.Second)
	for delay := 20 * time.Millisecond; ; delay = min(delay*2, 250*time.Millisecond) {
		err := os.RemoveAll(b.dir)
		if _, statErr := os.Lstat(b.dir); errors.Is(statErr, os.ErrNotExist) {
			return nil
		}
		if time.Now().After(deadline) {
			var pathErr *os.PathError
			if errors.As(err, &pathErr) {
				err = pathErr.Err
			}
			slog.Warn("PinchTab temporary directory cleanup failed", "error", err)
			return errors.New("could not remove PinchTab temporary directory")
		}
		time.Sleep(delay)
	}
}
