//go:build e2e

package e2e

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"gcode/internal/remote"
)

// A zero-height frame still exposes all of its buttons to accessibility.
// Exercise a real finger tap, not an accessibility press or a scripted click.
func TestAndroidHTMLRender(t *testing.T) {
	serial := os.Getenv("GCODE_HTML_TEST_EMULATOR")
	if serial == "" {
		t.Skip("requires a disposable GCodeHTML emulator")
	}
	if !strings.HasPrefix(serial, "emulator-") {
		t.Fatal("expected an Android emulator")
	}
	phone := browserPhone{t: t, serial: serial}
	if name := strings.Fields(string(phone.adb("emu", "avd", "name"))); len(name) == 0 || !strings.HasPrefix(name[0], "GCodeHTML") {
		t.Fatal("use a dedicated GCodeHTML emulator")
	}
	if len(phone.adb("shell", "pm", "path", "dev.gcode.mobile")) == 0 {
		t.Fatal("install the test APK first")
	}
	data := t.TempDir()
	_, _, calls := publishWeeklyChart(t, data, false)
	core := openProfile(t, data)
	devices, err := remote.OpenDevices(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	code, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatal(err)
	}
	handler, err := (remote.Server{Core: core, Devices: devices, Meta: remote.HostMeta{ID: "local", Name: "GCode", TLS: true}}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	defer server.CloseClientConnections()
	pin := sha256.Sum256(server.Certificate().RawSubjectPublicKeyInfo)
	target := server.URL + "#sha256=" + hex.EncodeToString(pin[:])
	endpoint, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	port := "tcp:" + endpoint.Port()
	phone.adb("reverse", port, port)
	defer phone.adb("reverse", "--remove", port)
	link := "gcode://connect?" + (url.Values{"host": {target}, "code": {code}, "name": {"GCode HTML QA"}}).Encode()
	phone.adb("shell", "am start -n dev.gcode.mobile/.MainActivity -a android.intent.action.VIEW -d '"+link+"'")
	defer phone.adb("shell", "am", "force-stop", "dev.gcode.mobile")
	phone.tap("连接")
	phone.tap("每周访问趋势")
	phone.wait("本周 · 访问次数")
	phone.tap("查看上周")
	phone.wait("上周 · 访问次数", "本周 · 访问次数")
	phone.wait("查看本周", "查看上周")
	t.Log("touch switched the chart to last week")
	phone.tap("重新加载页面")
	phone.wait("本周 · 访问次数", "上周 · 访问次数")
	phone.wait("查看上周", "查看本周")
	if calls.Load() != 2 {
		t.Fatalf("model replayed %d calls", calls.Load())
	}
	t.Log("reload restored this week without a model call")
}
