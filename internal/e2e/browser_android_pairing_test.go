//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/hostrelay"
	"gcode/internal/remote"
	"gcode/internal/storage"
)

// Only an explicitly selected, disposable emulator is eligible. Never route
// test pairing or taps through ADB's current default device.
func TestDesktopBrowserAndroid(t *testing.T) {
	requireNativeDesktop(t)
	serial := os.Getenv("GCODE_BROWSER_TEST_EMULATOR")
	if serial == "" {
		t.Skip("requires a dedicated Android emulator")
	}
	if !strings.HasPrefix(serial, "emulator-") {
		t.Fatal("expected a dedicated Android emulator")
	}
	binary, artifacts := testPaths(t)
	phone := browserPhone{t: t, serial: serial}
	if name := strings.Fields(string(phone.adb("emu", "avd", "name"))); len(name) == 0 || name[0] != "GCodeBrowserQa" {
		t.Fatal("unexpected emulator")
	}
	if len(phone.adb("shell", "pm", "path", "dev.gcode.mobile")) == 0 {
		t.Fatal("install the test APK on GCodeBrowserQa first")
	}

	data := browserTestDirectory(t)
	store, err := storage.Open(storage.Options{Directory: data})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := fmt.Sprint(reserved.Addr().(*net.TCPAddr).Port)
	_, cert, err := hostrelay.TLSConfig("", "", true, store.ConfigDirectory(), reserved.Addr())
	reserved.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save("local-sharing.json", contracts.LocalSharing{Enabled: true, DirectAddress: "https://192.0.2.20:" + port}); err != nil {
		t.Fatal(err)
	}
	code, err := remote.SeedPairingCode(store.ConfigDirectory())
	if err != nil {
		t.Fatal(err)
	}
	config := store.ConfigDirectory()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	core := openProfile(t, data)
	execute(t, core, contracts.CreateSession{Name: "Browser Android"})
	closeProfile(t, core)
	submissions := make(chan string, 2)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/send" {
			select {
			case submissions <- r.URL.Query().Get("v"):
			default:
				t.Error("unexpected duplicate page submission")
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><title>Live Android</title><meta charset="utf-8">
		<style>body{margin:0}button,input{box-sizing:border-box;display:block;text-align:center;width:100%;height:50vh;border:0;font:28px sans-serif}button{background:#2577cd;color:white}</style>
		<input placeholder="输入文字"><button>确认</button>
		<script>document.querySelector('button').onclick=e=>{let v=document.querySelector('input').value;document.title='Accepted '+v;e.target.textContent=v;e.target.style.background='#138348';fetch('/send?v='+encodeURIComponent(v))}</script>`)
	}))
	defer site.Close()
	app := startApp(t, binary, artifacts, "browser-android", data, "--local")
	defer app.stop()
	app.act("back-to-conversations", "press", "")
	phone.adb("reverse", "tcp:"+port, "tcp:"+port)
	defer phone.adb("reverse", "--remove", "tcp:"+port)
	target := "https://127.0.0.1:" + port + "#sha256=" + cert.Fingerprint
	link := "gcode://connect?" + (url.Values{"host": {target}, "code": {code}, "name": {"GCode QA"}}).Encode()
	phone.adb("shell", "am start -n dev.gcode.mobile/.MainActivity -a android.intent.action.VIEW -d '"+link+"'")
	phone.tap("连接")
	var device string
	app.awaitWithin(45*time.Second, "Android pairing", func() error {
		devices, err := remote.OpenDevices(config)
		if err != nil {
			return err
		}
		grants := devices.List()
		if len(grants) != 1 {
			return fmt.Errorf("paired devices=%d", len(grants))
		}
		device = grants[0].ID
		return nil
	})
	app.act("sidebar-devices", "press", "")
	model := strings.TrimSpace(string(phone.adb("shell", "getprop", "ro.product.model")))
	if model == "" || !strings.HasSuffix(app.waitKey("remove-device-"+device).Label, " "+model) {
		t.Fatal("paired device row does not identify the Android model")
	}
	phone.tap("我的")
	phone.tap("设备管理")
	phone.wait("本机配对编号 " + device)
	phone.tap("返回")
	if runtime.GOOS == "windows" {
		app.waitChecked("screen-grant-"+device, false)
		phone.tap("远程桌面")
		phone.wait("请在电脑「远程访问」中找到 "+device+"，打开「远程桌面」开关。", "HTTP ", "remote host", "gcode1.")
		phone.tap("返回")
		phone.wait("设备管理")
	}
	phone.tap("对话")
	grant := func(want bool) {
		t.Helper()
		key := "screen-grant-" + device
		app.waitChecked(key, !want)
		app.act(key, "press", "")
		app.waitChecked(key, want)
		app.await("screen permission saved", func() error {
			var settings struct{ ScreenDevices string }
			data, err := os.ReadFile(filepath.Join(config, "local-sharing.json"))
			if err != nil {
				return err
			}
			if err := json.Unmarshal(data, &settings); err != nil {
				return err
			}
			if (settings.ScreenDevices == device) != want {
				return fmt.Errorf("permission unchanged")
			}
			return nil
		})
	}
	grant(true)
	phone.submit(site.URL, submissions)
	grant(false)
	phone.wait("此设备未获浏览器访问权限", "电脑网页", "Accepted PageQA", "网页输入")
	t.Log("Android cleared the picture, tabs and input after revocation")
	grant(true)
	phone.wait("Accepted PageQA")
	phone.wait("电脑网页")
	if len(submissions) != 0 {
		t.Fatal("reconnecting repeated the previous submission")
	}
	t.Log("Android displayed the original tab after a new permission grant")
}

type browserPhone struct {
	t      *testing.T
	serial string
}

func (p browserPhone) adb(args ...string) []byte {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(p.t.Context(), 25*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "adb", append([]string{"-s", p.serial}, args...)...).Output()
	if err != nil {
		p.t.Fatalf("ADB %s: %v", args[0], err)
	}
	return out
}

type phoneRect struct{ x, y, right, bottom int }

func (p browserPhone) wait(label string, absent ...string) phoneRect {
	p.t.Helper()
	deadline := time.Now().Add(45 * time.Second)
	var seen []string
	for time.Now().Before(deadline) {
		data := p.adb("exec-out", "uiautomator", "dump", "/dev/tty")
		d := xml.NewDecoder(bytes.NewReader(data))
		seen = nil
		for {
			token, err := d.Token()
			if err != nil {
				break
			}
			node, ok := token.(xml.StartElement)
			if !ok || node.Name.Local != "node" {
				continue
			}
			var bounds string
			found := false
			for _, a := range node.Attr {
				switch a.Name.Local {
				case "text", "content-desc", "class":
					if a.Value == label {
						found = true
					}
					if a.Value != "" && a.Name.Local != "class" {
						seen = append(seen, a.Value)
					}
				case "bounds":
					bounds = a.Value
				}
			}
			if found {
				var r phoneRect
				if n, _ := fmt.Sscanf(bounds, "[%d,%d][%d,%d]", &r.x, &r.y, &r.right, &r.bottom); n == 4 && r.right > r.x && r.bottom > r.y {
					for _, stale := range absent {
						if bytes.Contains(data, []byte(stale)) {
							p.t.Fatalf("Android still displays %q alongside %q", stale, label)
						}
					}
					return r
				}
			}
		}
	}
	if label == "连接" || label == "Browser Android" {
		p.t.Fatalf("Android did not reach %q", label)
	}
	p.t.Fatalf("Android did not show %q, visible labels: %q", label, seen)
	return phoneRect{}
}

func (p browserPhone) tap(label string) {
	p.t.Helper()
	r := p.wait(label)
	p.adb("shell", "input", "tap", fmt.Sprint((r.x+r.right)/2), fmt.Sprint((r.y+r.bottom)/2))
}

// The test page uses two equal-height rows. The phone fits it to the
// center of the canvas and protects the window from screenshots.
func (p browserPhone) tapPage(submit bool) {
	p.t.Helper()
	r := p.wait("电脑网页")
	y := (r.y + r.bottom) / 2
	offset := min(r.right-r.x, r.bottom-r.y) / 8
	if submit {
		y += offset
	} else {
		y -= offset
	}
	p.adb("shell", "input", "tap", fmt.Sprint((r.x+r.right)/2), fmt.Sprint(y))
}

func (p browserPhone) submit(address string, submissions <-chan string) {
	p.t.Helper()
	p.tap("Browser Android")
	p.tap("电脑浏览器")
	p.tap("输入网址")
	p.tap("android.widget.EditText")
	p.adb("shell", "input", "text", address)
	p.tap("打开")
	p.wait("Live Android")
	p.tapPage(false)
	p.tap("网页输入")
	p.tap("android.widget.EditText")
	p.adb("shell", "input", "text", "PageQA")
	p.tap("输入")
	p.wait("输入到网页焦点")
	p.tap("网页输入")
	p.wait("Live Android")
	p.tapPage(true)
	select {
	case result := <-submissions:
		if result != "PageQA" {
			p.t.Fatalf("wrong form value %q", result)
		}
	case <-time.After(15 * time.Second):
		p.t.Fatal("the web page did not receive the Android submission")
	}
	p.wait("Accepted PageQA")
	p.t.Log("host received PageQA, Android displayed the new title")
}
