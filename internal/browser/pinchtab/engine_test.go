package pinchtab

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/browser"
)

func TestInputConstraints(t *testing.T) {
	e := New("", "")
	target := browser.Target{SessionID: "test", Automated: true}
	for _, input := range []browser.Input{
		{Kind: "type", Selector: "e1", Text: strings.Repeat("a", 64<<10+1)},
		{Kind: "type", Selector: "e1", Text: "a\x00"},
		{Kind: "type", Selector: "e1", Text: "\xff"},
		{Kind: "click", Selector: strings.Repeat("a", 4097)},
		{Kind: "click", Selector: " "},
		{Kind: "key", Key: "Ctrl+V"},
		{Kind: "key", Key: "x"},
		{Kind: "scroll", DY: 101},
		{Kind: "scroll", DX: math.NaN()},
		{Kind: "scroll", X: -1, DY: 1},
		{Kind: "scroll"},
	} {
		_, want := browser.InputScript(input)
		_, err := e.Input(t.Context(), target, input)
		if want == nil || err == nil || err.Error() != want.Error() {
			t.Fatalf("%s validation = %v, want %v", input.Kind, err, want)
		}
	}
	for _, input := range []browser.Input{{Kind: "key", Key: "Space"}, {Kind: "type", Selector: "e1", Text: strings.Repeat("a", 64<<10)}} {
		if _, err := e.Input(t.Context(), target, input); !errors.Is(err, browser.ErrTab) {
			t.Fatalf("valid %s rejected: %v", input.Kind, err)
		}
	}
}

func TestFindChrome(t *testing.T) {
	if _, err := FindChrome(filepath.Join(t.TempDir(), "missing.exe")); !errors.Is(err, browser.ErrUnavailable) {
		t.Fatalf("missing executable: %v", err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if path, err := FindChrome(exe); err != nil || path != exe {
		t.Fatalf("explicit path = %q, %v", path, err)
	}
}

func TestTargetAndAddress(t *testing.T) {
	ctx := t.Context()
	e := New("", "")
	defer e.Shutdown()
	for _, target := range []browser.Target{{SessionID: "chat"}, {Automated: true}, {SessionID: " \t", Automated: true}} {
		_, openErr := e.Open(ctx, target, "http://127.0.0.1/")
		_, readErr := e.Read(ctx, target, true)
		_, inputErr := e.Input(ctx, target, browser.Input{Kind: "click", Selector: "e0"})
		_, navErr := e.Navigate(ctx, target, browser.Reload)
		_, captureErr := e.Capture(ctx, target)
		_, evalErr := e.Evaluate(ctx, target, "")
		_, consoleErr := e.Console(ctx, target)
		for _, err := range []error{openErr, readErr, inputErr, navErr, captureErr, evalErr, consoleErr, e.Close(ctx, target)} {
			if !errors.Is(err, browser.ErrTab) {
				t.Fatalf("invalid target %+v: %v", target, err)
			}
		}
	}
	target := browser.Target{SessionID: "chat", Automated: true}
	for _, addr := range []string{"file:///x", "data:text/plain,x", "javascript:void(0)", "about:blank", "chrome://settings", "//example.org", "http:opaque", "http:///empty", "https://user@localhost", "https://localhost\\@example.org", "https://localhost:bad", "https://:40/"} {
		if _, err := e.Open(ctx, target, addr); err == nil || errors.Is(err, browser.ErrUnavailable) {
			t.Errorf("invalid address reached browser %q: %v", addr, err)
		}
	}
	for _, addr := range []string{"http://localhost:9876/", "https://example.org/?q=x#top", "http://[::1]:8080"} {
		if !validURL(addr) {
			t.Errorf("rejected valid URL %q", addr)
		}
	}
	_, evalErr := e.Evaluate(ctx, target, "")
	_, consoleErr := e.Console(ctx, target)
	_, navErr := e.Navigate(ctx, target, browser.TakeOver)
	for _, err := range []error{evalErr, consoleErr, navErr} {
		if !errors.Is(err, browser.ErrUnsupported) {
			t.Fatalf("unsupported operation: %v", err)
		}
	}
	if _, err := e.Open(ctx, target, "http://localhost"); !errors.Is(err, browser.ErrUnavailable) {
		t.Errorf("missing executable: %v", err)
	}
	if len(e.sessions) != 0 || len(e.slots) != 0 {
		t.Fatal("failed start retained session")
	}
}

func TestForkAndShutdown(t *testing.T) {
	root := New("", "")
	defer root.Shutdown()
	old, current := root.Fork(), root.Fork()
	defer current.Shutdown()
	if old.slots != current.slots || cap(old.slots) != maxSessions {
		t.Fatal("independent process limits")
	}
	target := browser.Target{SessionID: "same", Automated: true}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := old.Open(canceled, target, "http://localhost"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	old.Shutdown()
	old.Shutdown()
	if _, err := old.Open(t.Context(), target, "http://localhost"); !errors.Is(err, browser.ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := current.Read(t.Context(), target, false); !errors.Is(err, browser.ErrTab) {
		t.Fatal(err)
	}
	if current.closed || root.closed || len(root.slots) != 0 {
		t.Fatal("shutdown affected other engines")
	}
}

func TestLaunchConfig(t *testing.T) {
	dir := t.TempDir()
	if err := writeConfig(dir, "stock-chrome", "unit-test"); err != nil {
		t.Fatal(err)
	}
	buf, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Server   struct{ Bind, Token, StateDir string }
		Profiles struct{ BaseDir, DefaultProfile string }
		Browser  struct {
			DefaultTarget string
			Targets       map[string]struct {
				Binary string
				Cloak  struct{ DisableDefaultStealthArgs bool }
			}
		}
		InstanceDefaults struct {
			Mode                string
			Humanize, NoRestore bool
			MaxTabs             int
		}
		Security   map[string]any
		AutoSolver map[string]bool
	}
	if err := json.Unmarshal(buf, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Bind != loopback || cfg.Server.StateDir != dir || cfg.Server.Token != "unit-test" || cfg.Profiles.BaseDir != filepath.Join(dir, "profiles") || cfg.Profiles.DefaultProfile != "isolated" {
		t.Fatal("invalid private config")
	}
	if cfg.InstanceDefaults.Mode != "headless" || cfg.InstanceDefaults.Humanize || !cfg.InstanceDefaults.NoRestore || cfg.InstanceDefaults.MaxTabs != 1 {
		t.Fatal("invalid instance mode")
	}
	target := cfg.Browser.Targets[cfg.Browser.DefaultTarget]
	if len(cfg.Browser.Targets) != 1 || target.Binary != "stock-chrome" || !target.Cloak.DisableDefaultStealthArgs {
		t.Fatal("invalid Chrome target")
	}
	for _, key := range []string{"allowEvaluate", "allowMacro", "allowScreencast", "allowDownload", "allowCookies", "allowUpload", "allowClipboard", "allowStateExport", "allowNetworkIntercept", "allowFileScheme"} {
		if cfg.Security[key] != false {
			t.Errorf("%s not disabled", key)
		}
	}
	if cfg.Security["attach"].(map[string]any)["enabled"] != false {
		t.Fatal("external attach enabled")
	}
	for key, enabled := range cfg.AutoSolver {
		if enabled {
			t.Errorf("unexpected automation enabled: %s", key)
		}
	}
	for _, key := range []string{"PINCHTAB_TOKEN", "PINCHTAB_CONFIG", "CHROME_USER_DATA_DIR", "HTTP_PROXY", "CDP_URL", "DISPLAY", "DBUS_SESSION_BUS_ADDRESS"} {
		t.Setenv(key, "unrelated")
	}
	if strings.Contains(strings.Join(bridgeEnvironment(dir), "\n"), "unrelated") {
		t.Fatal("inherited external browser settings")
	}
}
