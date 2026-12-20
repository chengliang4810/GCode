package distribution

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (c Config) publicKey() (ed25519.PublicKey, error) {
	key, err := base64.StdEncoding.DecodeString(c.Updates.PublicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("invalid updates.publicKey")
	}
	return ed25519.PublicKey(key), nil
}

// CheckSigningKey fails before a release build can silently omit its updates.
func (c Config) CheckSigningKey(text string) error {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text))
	if err != nil || len(key) != ed25519.PrivateKeySize {
		return fmt.Errorf("a valid MYGO_UPDATER_PRIVATE_KEY is required for release builds")
	}
	derived := ed25519.NewKeyFromSeed(key[:ed25519.SeedSize])
	if base64.StdEncoding.EncodeToString(derived) != base64.StdEncoding.EncodeToString(key) ||
		base64.StdEncoding.EncodeToString(derived.Public().(ed25519.PublicKey)) != c.Updates.PublicKey {
		return fmt.Errorf("update signing key does not match updates.publicKey")
	}
	return nil
}

type archive struct {
	URL        string `json:"url"`
	Size       int64  `json:"size"`
	Signature2 string `json:"signature2"`
	From       string `json:"from,omitempty"`
}

type manifest struct {
	Version string `json:"version"`
	Notes   string `json:"notes"`
	Date    string `json:"date"`
	archive
	Deltas []archive `json:"deltas"`
}

func (c Config) VerifyUpdates(dir, platform string) error {
	key, err := c.publicKey()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(dir, "update-"+platform+".json"))
	if err != nil {
		return err
	}
	var m manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	if m.Version != c.Version || strings.TrimSpace(m.Notes) == "" {
		return fmt.Errorf("%s: update version or release notes are missing or incorrect", platform)
	}
	if _, err := time.Parse(time.RFC3339, m.Date); err != nil {
		return fmt.Errorf("%s: invalid update date", platform)
	}
	if m.From != "" {
		return fmt.Errorf("unexpected source version for full update")
	}
	if err := c.verifyArchive(dir, platform, "archive", key, m.archive); err != nil {
		return err
	}
	for _, delta := range m.Deltas {
		if delta.From == "" || strings.ContainsAny(delta.From, "/\\?# \r\n") {
			return fmt.Errorf("invalid delta source version")
		}
		if err := c.verifyArchive(dir, platform, "delta", key, delta); err != nil {
			return err
		}
	}
	return nil
}

func (c Config) verifyArchive(dir, platform, kind string, key ed25519.PublicKey, file archive) error {
	name := "gcode-" + c.Version + "-" + platform + ".tar.gz"
	if kind == "delta" {
		name = "gcode-" + file.From + "-to-" + c.Version + "-" + platform + ".delta"
	}
	expected := "https://github.com/" + c.Updates.GitHub + "/releases/download/v" + c.Version + "/" + name
	if file.URL != expected {
		return fmt.Errorf("%s: unexpected update URL", name)
	}
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	defer f.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, f)
	if err != nil {
		return err
	}
	if size <= 0 || size != file.Size {
		return fmt.Errorf("%s: update archive size mismatch", name)
	}
	// MyGo internal/update.File.Statement is not exposed by the build tool.
	statement := fmt.Appendf(nil, "mygo-update-file-2\napp %s\nkind %s\ntarget %s\nversion %s\nfrom %s\nsha256 %x\n", c.Identifier, kind, platform, c.Version, file.From, hash.Sum(nil))
	sig, err := base64.StdEncoding.DecodeString(file.Signature2)
	if err != nil || !ed25519.Verify(key, statement, sig) {
		return fmt.Errorf("%s: update signature2 verification failed", name)
	}
	return nil
}
