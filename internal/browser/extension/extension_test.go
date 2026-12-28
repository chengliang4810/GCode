package extension

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gcode/internal/browser"
)

func TestExportChromeExtension(t *testing.T) {
	root := t.TempDir()
	dir, err := Export(root)
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Key             string
		Permissions     []string
		HostPermissions []string          `json:"host_permissions"`
		ContentScripts  []json.RawMessage `json:"content_scripts"`
	}
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m.Permissions, []string{"activeTab", "scripting"}) || len(m.HostPermissions)+len(m.ContentScripts) != 0 {
		t.Fatal("extension consent expanded")
	}
	key, err := base64.StdEncoding.DecodeString(m.Key)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(key)
	var id strings.Builder
	for _, v := range sum[:16] {
		id.WriteByte('a' + (v >> 4))
		id.WriteByte('a' + (v & 15))
	}
	if id.String() != ID {
		t.Fatalf("unexpected extension identity: %s", id.String())
	}
	for _, name := range []string{"popup.html", "popup.js", "popup.css", "worker.js", "policy.js", "page.js"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err != nil || info.Size() == 0 {
			t.Fatalf("missing %s: %v", name, err)
		}
	}
	script := filepath.Join(dir, "page.js")
	if err := os.WriteFile(script, []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}
	if again, err := Export(root); err != nil || again != dir {
		t.Fatalf("in-place refresh: %v", err)
	}
	if data, err := os.ReadFile(script); err != nil || string(data) != browser.ChromePageScript() {
		t.Fatal("extension did not reuse the current page logic")
	}
}
