package distribution

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func createSignedUpdate(t *testing.T) (Config, ed25519.PrivateKey, string, manifest) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := productConfig()
	c.Version = "0.0.1-beta"
	c.Updates.PublicKey = base64.StdEncoding.EncodeToString(pub)
	c.Updates.GitHub = "example/releases"
	root := t.TempDir()
	dir := filepath.Join(root, "windows-amd64")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	body := []byte("signed update archive")
	sum := sha256.Sum256(body)
	if err := os.WriteFile(filepath.Join(dir, "gcode-0.0.1-beta-windows-amd64.tar.gz"), body, 0644); err != nil {
		t.Fatal(err)
	}
	m := manifest{Version: c.Version, Notes: "Release notes", Date: time.Now().UTC().Format(time.RFC3339),
		archive: archive{
			URL:        "https://github.com/example/releases/releases/download/v0.0.1-beta/gcode-0.0.1-beta-windows-amd64.tar.gz",
			Size:       int64(len(body)),
			Signature2: signRelease(key, "archive", "", sum),
		}}
	return c, key, root, m
}

func signRelease(key ed25519.PrivateKey, kind, from string, sum [32]byte) string {
	body := fmt.Sprintf("mygo-update-file-2\napp dev.gcode.gcode\nkind %s\ntarget windows-amd64\nversion 0.0.1-beta\nfrom %s\nsha256 %x\n", kind, from, sum)
	return base64.StdEncoding.EncodeToString(ed25519.Sign(key, []byte(body)))
}

func writeManifest(t *testing.T, root string, m manifest) {
	t.Helper()
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "windows-amd64", "update-windows-amd64.json"), data, 0644); err != nil {
		t.Fatal(err)
	}
}

func TestSignedReleaseVerification(t *testing.T) {
	c, key, root, m := createSignedUpdate(t)
	writeManifest(t, root, m)
	if err := c.CheckSigningKey(base64.StdEncoding.EncodeToString(key)); err != nil {
		t.Fatal(err)
	}
	if err := c.VerifyUpdates(filepath.Join(root, "windows-amd64"), "windows-amd64"); err != nil {
		t.Fatal(err)
	}
	if err := c.VerifyUpdates(filepath.Join(root, "darwin-arm64"), "darwin-arm64"); err == nil {
		t.Fatal("missing platform manifest accepted")
	}
}

func TestRejectUnsafeRelease(t *testing.T) {
	for _, kind := range []string{"tampered archive", "wrong size", "wrong signature", "wrong version", "wrong repository", "missing notes", "unsigned delta", "empty signature2", "wrong app", "invalid archive source"} {
		t.Run(kind, func(t *testing.T) {
			c, _, root, m := createSignedUpdate(t)
			switch kind {
			case "tampered archive":
				if err := os.WriteFile(filepath.Join(root, "windows-amd64", "gcode-0.0.1-beta-windows-amd64.tar.gz"),
					[]byte("tamper update archive"), 0644); err != nil {
					t.Fatal(err)
				}
			case "wrong size":
				m.Size++
			case "wrong signature":
				_, other, _ := ed25519.GenerateKey(rand.Reader)
				sum := sha256.Sum256([]byte("signed update archive"))
				m.Signature2 = signRelease(other, "archive", "", sum)
			case "wrong version":
				m.Version = "0.2.0"
			case "wrong repository":
				m.URL = "https://github.com/other/releases/releases/download/v0.0.1-beta/gcode-0.0.1-beta-windows-amd64.tar.gz"
			case "missing notes":
				m.Notes = ""
			case "wrong app":
				c.Identifier = "dev.gcode.mobile"
			case "empty signature2":
				m.Signature2 = ""
			case "invalid archive source":
				m.From = "0.0.0-beta"
			case "unsigned delta":
				m.Deltas = []archive{m.archive}
				m.Deltas[0].Signature2 = ""
			}
			writeManifest(t, root, m)
			if err := c.VerifyUpdates(filepath.Join(root, "windows-amd64"), "windows-amd64"); err == nil {
				t.Fatal("invalid release accepted")
			}
		})
	}
}

func TestRejectIncorrectSigningKey(t *testing.T) {
	c, key, _, _ := createSignedUpdate(t)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	corrupt := append([]byte(nil), key...)
	corrupt[len(corrupt)-1] ^= 1
	for _, text := range []string{"", "invalid", base64.StdEncoding.EncodeToString(other), base64.StdEncoding.EncodeToString(corrupt)} {
		if err := c.CheckSigningKey(text); err == nil {
			t.Fatal("invalid or mismatched signing key accepted")
		}
	}
}

func TestSignedDeltaSource(t *testing.T) {
	c, key, root, m := createSignedUpdate(t)
	dir := filepath.Join(root, "windows-amd64")
	body := []byte("delta")
	sum := sha256.Sum256(body)
	for _, from := range []string{"0.0.0-beta", "0.0.0"} {
		name := "gcode-" + from + "-to-0.0.1-beta-windows-amd64.delta"
		if err := os.WriteFile(filepath.Join(dir, name), body, 0600); err != nil {
			t.Fatal(err)
		}
		m.Deltas = []archive{{
			From: from, URL: "https://github.com/example/releases/releases/download/v0.0.1-beta/" + name,
			Size: int64(len(body)), Signature2: signRelease(key, "delta", "0.0.0-beta", sum),
		}}
		writeManifest(t, root, m)
		if err := c.VerifyUpdates(dir, "windows-amd64"); (err == nil) != (from == "0.0.0-beta") {
			t.Fatalf("verify source %s: %v", from, err)
		}
	}
}
