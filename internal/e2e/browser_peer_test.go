//go:build e2e

package e2e

import (
	"bytes"
	"fmt"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gcode/internal/browser"
)

func checkDesktopBrowserPeer(t *testing.T, binary, artifacts, endpoint, token, session, site string, client browser.Peer, appearance string) {
	t.Helper()
	data := browserTestDirectory(t)
	credential := filepath.Join(t.TempDir(), "test-device")
	if err := os.WriteFile(credential, []byte(token), 0600); err != nil {
		t.Fatal(err)
	}
	peer := startApp(t, binary, artifacts, "desktop-peer-"+appearance, data,
		"--connect", endpoint, "--token-file", credential, "--appearance", appearance, "--language", "zh-CN", "--width", "1200", "--height", "820")
	defer peer.stop()
	peer.act("back-to-conversations", "press", "")
	peer.act("sidebar-session:"+session, "press", "")
	peer.waitKey("titlebar-session-info")
	peer.act("titlebar-right-pane", "press", "")
	peer.act("host-browser", "press", "")
	peer.act("host-browser-address", "setValue", site+"/")
	peer.capture("remote-address")
	peer.await("the remote address is ready", func() error {
		tree, err := peer.client.tree()
		if err != nil {
			return err
		}
		field, _ := tree.findKey("host-browser-address")
		button, _ := tree.findKey("host-browser-go")
		status, _ := tree.findKey("host-browser-status")
		if field.Value != site+"/" || !slices.Contains(button.Actions, "press") {
			return fmt.Errorf("remote address=%q, button=%v, status=%q %q", field.Value, button.States, status.Label, status.Value)
		}
		return nil
	})
	peer.act("host-browser-go", "press", "")
	ctx := t.Context()
	ready := func(url string) {
		t.Helper()
		peer.awaitWithin(20*time.Second, "fresh remote frame for "+url, func() error {
			tree, err := peer.client.tree()
			if err != nil {
				return err
			}
			address, err := tree.findKey("host-browser-address")
			if err != nil || address.Value != url {
				return fmt.Errorf("address %q, expected %q: %v", address.Value, url, err)
			}
			enter, err := tree.findKey("host-browser-enter")
			if err != nil || slices.Contains(enter.States, "disabled") {
				status, _ := tree.findKey("host-browser-status")
				return fmt.Errorf("remote picture unavailable: %s %s, %v", status.Label, status.Value, err)
			}
			return nil
		})
	}
	ready(site + "/")
	pages, err := client.ListBrowserTabs(ctx, session)
	if err != nil || len(pages) != 1 || pages[0].Title != "Live page" {
		t.Fatalf("open remote page %v, %v", pages, err)
	}
	first := pages[0].ID
	frame, err := client.BrowserFrame(ctx, session, first, "")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(frame.Data))
	if err != nil {
		t.Fatal(err)
	}
	click := func(fraction float64) {
		t.Helper()
		r := peer.waitKey("host-browser-viewport").Bounds
		width, height := float64(cfg.Width), float64(cfg.Height)
		scaled := min(r.Width/width, r.Height/height) * height
		x, y := r.X+r.Width/2, r.Y+r.Height/2+scaled*(fraction-.5)
		for _, kind := range []string{"pointerMove", "pointerDown", "pointerUp"} {
			if err := peer.client.call("input", map[string]any{"events": []map[string]any{{"type": kind, "x": x, "y": y}}}, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	click(.25)
	ready(site + "/")
	peer.act("host-browser-text", "setValue", "Desktop 远程")
	peer.act("host-browser-send", "press", "")
	ready(site + "/")
	click(.75)
	ready(site + "/#accepted")
	pages, err = client.ListBrowserTabs(ctx, session)
	if err != nil || len(pages) != 1 || pages[0].Title != "Accepted Desktop 远程" {
		t.Fatalf("host did not receive desktop input: %v %v", pages, err)
	}
	peer.capture("remote-form")
	peer.act("host-browser-address", "setValue", site+"/next")
	peer.act("host-browser-new", "press", "")
	ready(site + "/next")
	peer.act("host-browser-tabs", "press", "")
	peer.waitKey("host-browser-tab:" + first)
	peer.captureAfterIdle("remote-tabs")
	peer.act("host-browser-tab:"+first, "press", "")
	ready(site + "/#accepted")
	peer.act("workspace-close:host-browser:"+session, "press", "")
	pages, err = client.ListBrowserTabs(ctx, session)
	if err != nil || len(pages) != 2 {
		t.Fatalf("closing viewer affected host tabs: %+v %v", pages, err)
	}
	peer.act("host-browser", "press", "")
	ready(site + "/#accepted")
	peer.act("host-browser-close", "press", "")
	ready(site + "/next")
	peer.act("host-browser-close", "press", "")
	peer.await("desktop closed host tabs", func() error {
		tabs, err := client.ListBrowserTabs(ctx, session)
		if err != nil {
			return err
		}
		if len(tabs) != 0 {
			return fmt.Errorf("remaining remote tabs %+v", tabs)
		}
		return nil
	})
}
