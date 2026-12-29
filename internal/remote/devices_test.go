package remote

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gcode/internal/hostauth"
)

// testDevices opens an empty device table in a fresh configuration directory.
func testDevices(t testing.TB) *Devices {
	t.Helper()
	devices, err := OpenDevices(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return devices
}

// testDeviceToken pairs one device at the given scope and returns its token.
// Admin is granted only by the bootstrap path, so an admin device must be the
// first one on a table. Failure messages name the scope only: a pairing code
// never reaches test output, which keeps it out of CI logs and evidence.
func testDeviceToken(t testing.TB, devices *Devices, scope hostauth.Scope) string {
	t.Helper()
	var code string
	if scope == hostauth.Admin {
		issued, _, err := devices.BootstrapCode()
		if err != nil {
			t.Fatalf("a %s device could not request a pairing code: %v", scope, err)
		}
		code = issued
	} else {
		code = testIssueScopedCode(t, devices, scope)
	}
	_, token, err := devices.Pair(code, string(scope)+" test device")
	if err != nil {
		t.Fatalf("a %s device could not pair: %v", scope, err)
	}
	return token
}

// testIssueScopedCode issues a code for an explicit scope. It exists because
// IssueCode deliberately grants control only; the authorization matrix still
// needs a genuinely read-only device to test against.
func testIssueScopedCode(t testing.TB, devices *Devices, scope hostauth.Scope) string {
	t.Helper()
	devices.mu.Lock()
	defer devices.mu.Unlock()
	code, _, err := devices.issueLocked(devices.now(), scope, false)
	if err != nil {
		t.Fatalf("a %s device could not request a pairing code: %v", scope, err)
	}
	return code
}

// testPairedDevices returns a device table holding one device at scope, plus the
// token that device authenticates with.
func testPairedDevices(t testing.TB, scope hostauth.Scope) (*Devices, string) {
	t.Helper()
	devices := testDevices(t)
	return devices, testDeviceToken(t, devices, scope)
}

func TestClientDeviceIDOnlyExposesThePublicPairingLabel(t *testing.T) {
	devices, token := testPairedDevices(t, hostauth.Control)
	id := devices.List()[0].ID
	client := &Client{token: token}
	if client.DeviceID() != id {
		t.Fatal("public client label must match the server entry")
	}
	for _, invalid := range []string{
		"", id, strings.TrimPrefix(token, deviceTokenPrefix), token + ".extra",
		strings.Replace(token, id, "private", 1), strings.Replace(token, id, "dev_a!!aaaaa", 1),
		strings.Replace(token, id, "dev_aaaaaaa", 1), deviceTokenPrefix + id + ".",
	} {
		client.token = invalid
		if client.DeviceID() != "" {
			t.Fatal("never render an unknown token format as a device label")
		}
	}
}

// TestDeviceLifecyclePersistsHashedTokens covers the whole device table: the
// bootstrap code pairs the first admin device, the token survives a reopen, the
// file holds a hash rather than the token, and a revocation removes authority.
func TestDeviceLifecyclePersistsHashedTokens(t *testing.T) {
	directory := t.TempDir()
	devices, err := OpenDevices(directory)
	if err != nil {
		t.Fatal(err)
	}
	if !devices.Empty() || len(devices.List()) != 0 {
		t.Fatal("a new device table is not empty")
	}
	if err := devices.Revoke("dev_missing"); err == nil {
		t.Fatal("revoking an unknown device succeeded")
	}

	code, expires, err := devices.BootstrapCode()
	if err != nil {
		t.Fatal(err)
	}
	if remaining := time.Until(expires); remaining > pairingCodeTTL || remaining < pairingCodeTTL-time.Minute {
		t.Fatalf("bootstrap code expires in %v, want %v", time.Until(expires), pairingCodeTTL)
	}
	device, token, err := devices.Pair(code, "First phone")
	if err != nil {
		t.Fatal(err)
	}
	if device.Name != "First phone" || device.Scope != hostauth.Admin || device.ID == "" {
		t.Fatalf("paired device = %+v", device)
	}
	if len(token) < minDeviceTokenLength || !strings.HasPrefix(token, "gcode1."+device.ID+".") {
		t.Fatal("the paired token does not name its device")
	}
	if devices.Empty() {
		t.Fatal("a paired device left the table empty")
	}
	if _, _, err := devices.BootstrapCode(); err == nil {
		t.Fatal("a paired host still handed out a bootstrap code")
	}

	listed := devices.List()
	if len(listed) != 1 || listed[0].ID != device.ID || listed[0].RevokedAt != nil {
		t.Fatalf("device list = %+v", listed)
	}

	// The token must work after a restart: the host only ever stored its hash.
	reopened, err := OpenDevices(directory)
	if err != nil {
		t.Fatal(err)
	}
	authorized, err := reopened.Authorize(token)
	if err != nil {
		t.Fatal("a stored device token stopped working after reopening the table")
	}
	if authorized.ID != device.ID || authorized.Scope != hostauth.Admin {
		t.Fatalf("reopened device = %+v", authorized)
	}
	for _, rejected := range []string{"", "short", token + "x", strings.Repeat("f", len(token))} {
		if _, err := reopened.Authorize(rejected); err == nil {
			t.Fatal("the table authorized a token it never issued")
		}
	}

	if err := reopened.Revoke(device.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.Authorize(token); err == nil {
		t.Fatal("a revoked device token still authenticated")
	}
	if !reopened.Empty() || len(reopened.List()) != 0 {
		t.Fatal("a revoked device stayed listed")
	}
	if err := reopened.Revoke(device.ID); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("revoking an already persisted revocation = %v, want device not found", err)
	}
	reopened, err = OpenDevices(directory)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.Authorize(token); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("the persisted revocation did not survive reopening")
	}
}

func TestDeviceRevokeRetriesFailedPersistence(t *testing.T) {
	devices, token := testPairedDevices(t, hostauth.Admin)
	device := devices.List()[0]
	path := devices.path
	// An ordinary file cannot be a parent directory. Only this test table's
	// write destination changes, and the original temp store stays intact.
	devices.path = filepath.Join(path, devicesFileName)

	for range 2 {
		if err := devices.Revoke(device.ID); err == nil || errors.Is(err, ErrDeviceNotFound) {
			t.Fatalf("revocation with an unavailable store = %v, want a write failure", err)
		}
		if _, err := devices.Authorize(token); !errors.Is(err, ErrUnauthorized) {
			t.Fatal("the in-memory revocation did not hold after a write failure")
		}
		if len(devices.RelayGrants("test")) != 0 {
			t.Fatal("the relay grant remained after a failed revocation write")
		}
	}

	devices.path = path
	if err := devices.Revoke(device.ID); err != nil {
		t.Fatalf("persisting a pending revocation: %v", err)
	}
	if err := devices.Revoke(device.ID); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("revoking an already persisted revocation = %v, want device not found", err)
	}
	reopened, err := OpenDevices(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.Authorize(token); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("the retried revocation did not survive reopening")
	}
}

// TestDeviceFileIsPrivateAndHashOnly checks the on-disk shape: 0600, and the
// plaintext token appears nowhere in it.
func TestDeviceFileIsPrivateAndHashOnly(t *testing.T) {
	directory := t.TempDir()
	devices, err := OpenDevices(directory)
	if err != nil {
		t.Fatal(err)
	}
	code, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatal(err)
	}
	device, token, err := devices.Pair(code, "Pixel 9")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, devicesFileName)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("devices.json permissions = %v, want 0600", info.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), token) {
		t.Fatal("devices.json contains the plaintext device token")
	}
	if !strings.Contains(string(data), hostauth.TokenHash(token)) || !strings.Contains(string(data), device.ID) {
		t.Fatal("devices.json does not store the token hash for its device")
	}
}

// TestDeviceAuthorizeDebouncesLastSeenWrites keeps authentication off the disk
// path: a burst of authenticated requests writes the table at most once per
// interval, and never reads it.
func TestDeviceAuthorizeDebouncesLastSeenWrites(t *testing.T) {
	devices := testDevices(t)
	now := time.Unix(1_700_000_000, 0).UTC()
	devices.now = func() time.Time { return now }
	token := testDeviceToken(t, devices, hostauth.Admin)
	writes := devices.writes

	for range 1_000 {
		now = now.Add(20 * time.Millisecond)
		if _, err := devices.Authorize(token); err != nil {
			t.Fatal(err)
		}
	}
	if devices.writes != writes {
		t.Fatalf("1,000 authenticated requests wrote the device table %d times", devices.writes-writes)
	}
	now = now.Add(lastSeenPersistInterval)
	if _, err := devices.Authorize(token); err != nil {
		t.Fatal(err)
	}
	if devices.writes != writes+1 {
		t.Fatalf("the deferred LastSeen write happened %d times, want 1", devices.writes-writes)
	}
}
