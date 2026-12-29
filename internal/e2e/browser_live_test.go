//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gcode/internal/browser"
	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/hostrelay"
	"gcode/internal/relay"
	"gcode/internal/relaydial"
	"gcode/internal/remote"
	"gcode/internal/storage"
)

// Use the desktop host, its real TLS endpoint and a separately paired device.
// This verifies actual WebView pixels, not the native window's blank web holes.
func TestDesktopBrowserLive(t *testing.T) {
	requireNativeDesktop(t)
	binary, artifacts := testPaths(t)
	ctx := t.Context()
	data := browserTestDirectory(t)
	store, err := storage.Open(storage.Options{Directory: data})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	core, err := host.Open(host.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	for _, name := range []string{"Browser A", "Browser B"} {
		if err := core.CreateSession(ctx, contracts.CreateSession{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	snap, err := core.Snapshot(ctx)
	if err != nil || len(snap.Sessions) != 2 {
		t.Fatalf("opening two browser sessions: %v, count %d", err, len(snap.Sessions))
	}
	session, other := snap.Sessions[0].ID, snap.Sessions[1].ID
	devices, err := remote.OpenDevices(store.ConfigDirectory())
	if err != nil {
		t.Fatal(err)
	}
	code, _, err := devices.RefreshLocalPairingCode()
	if err != nil {
		t.Fatal(err)
	}
	device, token, err := devices.Pair(code, "Browser QA")
	if err != nil {
		t.Fatal(err)
	}
	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	origin := "https://" + reserved.Addr().String()
	public := strings.Replace(origin, "127.0.0.1", "192.0.2.20", 1)
	_, cert, err := hostrelay.TLSConfig("", "", true, store.ConfigDirectory(), reserved.Addr())
	reserved.Close()
	if err != nil {
		t.Fatal(err)
	}
	identity, err := hostauth.EnsureIdentity(store.ConfigDirectory())
	if err != nil {
		t.Fatal(err)
	}
	router, err := relay.NewServer(relay.Options{Limits: relay.DefaultLimits()})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := router.Handler()
	if err != nil {
		t.Fatal(err)
	}
	endpoint := httptest.NewServer(handler)
	defer endpoint.Close()
	defer router.Hub().Close()
	relayURL := "ws" + strings.TrimPrefix(endpoint.URL, "http")
	settings := struct {
		contracts.LocalSharing
		ScreenDevices string `json:"screenDevices"`
	}{contracts.LocalSharing{Enabled: true, Relay: relayURL, DirectAddress: origin}, device.ID}
	if err := store.Save("local-sharing.json", settings); err != nil {
		t.Fatal(err)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	target, err := contracts.ParseTarget(public + "#sha256=" + cert.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	target.Origin = origin
	client, err := relaydial.NewClient(target, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	overRelay, err := contracts.ParseTarget(relayURL + "#" + identity.ID + "@sha256=" + cert.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	viaRelay, err := relaydial.NewClient(overRelay, token)
	if err != nil {
		t.Fatal(err)
	}
	defer viaRelay.Close()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/viewport" {
			t.Logf("live viewport %s", r.URL.RawQuery)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><meta charset="utf-8"><title>Live page</title>
		<style>body{margin:0}button,input{display:block;width:100%;height:50vh;border:0;box-sizing:border-box;font:24px sans-serif;text-align:center}button{background:#2577cd;color:white}</style>
		<input aria-label="Message" placeholder="输入文字"><button>确认</button>
		<script>function report(){fetch('/viewport?'+document.visibilityState+'-'+innerWidth+'x'+innerHeight)}addEventListener('resize',report);document.addEventListener('visibilitychange',report);report()</script>
		<script>document.querySelector('button').onclick=e=>{let value=document.querySelector('input').value; document.title="Accepted "+value; e.target.style.background="#138348"; e.target.textContent=value;history.pushState(null,"","#accepted")}</script>`)
	}))
	defer site.Close()
	app := startApp(t, binary, artifacts, "browser-live", data, "--local", "--width", "1210", "--height", "820")
	defer app.stop()
	tabs := func(id string) ([]browser.Tab, error) {
		buf, err := client.BrowserTabs(ctx, id)
		if err != nil {
			return nil, err
		}
		var out []browser.Tab
		err = json.Unmarshal(buf, &out)
		return out, err
	}
	app.await("desktop browser bound to host", func() error { _, err := tabs(session); return err })
	cold, err := client.BrowserOpen(ctx, other, "", site.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	var first browser.Tab
	if err := json.Unmarshal(cold, &first); err != nil {
		t.Fatal(err)
	}
	app.awaitWithin(25*time.Second, "a phone opening the first tab before any desktop navigation", func() error {
		frame, err := client.BrowserFrame(ctx, other, first.ID, "")
		if err != nil {
			return err
		}
		preview, err := jpeg.DecodeConfig(bytes.NewReader(frame.Data))
		if err != nil {
			return err
		}
		if preview.Width < 100 || preview.Height < 100 {
			return fmt.Errorf("unexpected cold frame %dx%d", preview.Width, preview.Height)
		}
		return nil
	})
	if _, err := client.BrowserNavigate(ctx, other, first.ID, "close"); err != nil {
		t.Fatal(err)
	}
	app.act("back-to-conversations", "press", "")
	app.act("sidebar-session:"+session, "press", "")
	app.waitKey("titlebar-session-info")
	app.act("titlebar-right-pane", "press", "")
	app.act("browser", "press", "")
	addressKey := app.awaitKeyPrefix("browser-address:")
	ownID := strings.TrimPrefix(addressKey, "browser-address:")
	app.act(addressKey, "setValue", site.URL+"/")
	app.act("browser-go:"+ownID, "press", "")
	if list, err := tabs(session); err != nil || len(list) != 0 {
		t.Fatalf("private tab exposed: %v %v", list, err)
	}
	app.act("browser-more:"+ownID, "press", "")
	app.act("browser-share:"+ownID, "press", "")
	var shared browser.Tab
	var sharedFrame browser.Frame
	app.await("explicitly shared personal page", func() error {
		list, err := tabs(session)
		if err != nil {
			return err
		}
		if len(list) != 1 || list[0].ID != ownID || list[0].Title != "Live page" || list[0].Loading {
			return fmt.Errorf("waiting for shared page, tabs=%v", list)
		}
		shared = list[0]
		sharedFrame, err = client.BrowserFrame(ctx, session, ownID, "")
		return err
	})
	app.await("stationary page reuses its image across direct and relay routes", func() error {
		next, err := viaRelay.BrowserFrame(ctx, session, ownID, sharedFrame.Tag)
		if err != nil {
			return err
		}
		if sharedFrame.Tag != "" && sharedFrame.Tag == next.Tag && len(next.Data) == 0 {
			stats := router.Hub().Stats()
			if stats.Hosts != 1 || stats.Frames == 0 {
				return fmt.Errorf("no paired relay traffic: %+v", stats)
			}
			t.Logf("static page JPEG payload %d -> %d bytes after switching to relay", len(sharedFrame.Data), len(next.Data))
			return nil
		}
		sharedFrame = next
		return fmt.Errorf("no stable page picture yet")
	})
	app.act("browser-unshare:"+ownID, "press", "")
	if list, err := tabs(session); err != nil || len(list) != 0 {
		t.Fatalf("revoked public tab exposed: %v %v", list, err)
	}
	if _, err := client.BrowserFrame(ctx, session, ownID, sharedFrame.Tag); err == nil {
		t.Fatal("picture available after sharing stopped")
	}
	if _, err := viaRelay.BrowserFrame(ctx, session, ownID, sharedFrame.Tag); err == nil {
		t.Fatal("relay reused a picture after sharing stopped")
	}
	input := fmt.Sprintf(`{"revision":%d,"kind":"click","x":0.5,"y":0.25}`, shared.Revision)
	if _, err := client.BrowserInput(ctx, session, ownID, input); err == nil {
		t.Fatal("input still allowed after sharing stopped")
	}
	buf, err := client.BrowserOpen(ctx, session, "", site.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	var page browser.Tab
	if err := json.Unmarshal(buf, &page); err != nil || page.ID == "" {
		t.Fatalf("invalid tab %q: %v", buf, err)
	}
	if _, err := client.BrowserFrame(ctx, other, page.ID, ""); err == nil {
		t.Fatal("frame from unrelated session was delivered")
	}
	if _, err := client.BrowserNavigate(ctx, other, page.ID, "close"); err == nil {
		t.Fatal("closed a different conversation's page")
	}
	var revision uint64
	waitTitle := func(title string) {
		app.awaitWithin(35*time.Second, title, func() error {
			list, err := tabs(session)
			if err != nil {
				return err
			}
			if len(list) != 1 || list[0].ID != page.ID || list[0].Title != title || list[0].Loading || list[0].Revision == 0 {
				return fmt.Errorf("tabs=%+v", list)
			}
			revision = list[0].Revision
			return nil
		})
	}
	waitTitle("Live page")
	app.captureAfterIdle("browser-live")
	frame := func(name string, green bool) {
		app.awaitWithin(20*time.Second, "web page pixels "+name, func() error {
			img, err := viaRelay.BrowserFrame(ctx, session, page.ID, "")
			if err != nil {
				return err
			}
			im, err := jpeg.Decode(bytes.NewReader(img.Data))
			if err != nil {
				return err
			}
			w, h := im.Bounds().Dx(), im.Bounds().Dy()
			r, g, b, _ := im.At(w/5, h*3/4).RGBA()
			if w < 100 || h < 100 || r > 20000 || green && g <= b || !green && b <= g {
				return fmt.Errorf("%dx%d pixel=%d,%d,%d", w, h, r, g, b)
			}
			return os.WriteFile(filepath.Join(artifacts, name+".jpg"), img.Data, 0600)
		})
	}
	frame("before-input", false)
	firstRevision := revision
	for _, input := range []browser.Input{{Kind: "click", X: .5, Y: .25}, {Kind: "type", Text: "测试 GCode"}, {Kind: "click", X: .5, Y: .75}} {
		input.Revision = revision
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.BrowserInput(ctx, session, page.ID, string(body)); err != nil {
			t.Fatal(err)
		}
	}
	waitTitle("Accepted 测试 GCode")
	if revision == firstRevision {
		t.Fatal("the page version did not advance on pushState")
	}
	stale := fmt.Sprintf(`{"kind":"click","x":0.5,"y":0.25,"revision":%d}`, firstRevision)
	if _, err := client.BrowserInput(ctx, session, page.ID, stale); err == nil {
		t.Fatal("accepted input from the previous page")
	}
	frame("after-input", true)
	app.act("sidebar-session:"+other, "press", "")
	app.await("the second conversation is not displaying the first web view", func() error {
		tree, err := app.linkTree()
		if err != nil {
			return err
		}
		for _, n := range tree.Nodes {
			if n.Label == "Website address" {
				return fmt.Errorf("first browser is still visible")
			}
		}
		return nil
	})
	waitTitle("Accepted 测试 GCode")
	app.captureAfterIdle("switched")
	frame("background", true)
	if runtime.GOOS == "windows" {
		app.act("window-minimize", "press", "")
		if _, err := client.BrowserNavigate(ctx, session, page.ID, "reload"); err != nil {
			t.Fatal(err)
		}
		waitTitle("Live page")
		frame("minimized", false)
	}
	if _, err := client.BrowserNavigate(ctx, session, page.ID, "close"); err != nil {
		t.Fatal(err)
	}
	if list, err := tabs(session); err != nil || len(list) != 0 {
		t.Fatalf("tab not closed %v %v", list, err)
	}
	for _, appearance := range []string{"light", "dark"} {
		checkDesktopBrowserPeer(t, binary, artifacts, origin+"#sha256="+cert.Fingerprint, token, session, site.URL, client, appearance)
	}
}

func browserTestDirectory(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	// WebView2's renderer can finish flushing its private profile just
	// after the test window exits. Never touch another app's data.
	t.Cleanup(func() {
		limit := time.Now().Add(6 * time.Second)
		for {
			if err := os.RemoveAll(dir); err == nil {
				return
			} else if time.Now().After(limit) {
				t.Errorf("remove browser test data: %v", err)
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	return dir
}
