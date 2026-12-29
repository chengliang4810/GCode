package remote

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/storage"
)

// pairingFixture is a device table on a controllable clock, so TTL and rate
// windows are exercised without waiting.
type pairingFixture struct {
	devices *Devices
	now     time.Time
}

func newPairingFixture(t *testing.T) *pairingFixture {
	t.Helper()
	fixture := &pairingFixture{devices: testDevices(t), now: time.Unix(1_700_000_000, 0).UTC()}
	fixture.devices.now = func() time.Time { return fixture.now }
	return fixture
}

func (f *pairingFixture) advance(duration time.Duration) { f.now = f.now.Add(duration) }

// TestPairingCodeRules is the table for every rule the protocol gives a pairing
// code: length, alphabet, TTL, single use, the per-origin cooldown and the
// global window. Failure output never repeats a code.
func TestPairingCodeRules(t *testing.T) {
	t.Run("shape", func(t *testing.T) {
		for range 32 {
			code, err := newPairingCode()
			if err != nil {
				t.Fatal(err)
			}
			if len(code) != pairingCodeLength || !validPairingCode(code) {
				t.Fatalf("generated a code outside the alphabet (length %d)", len(code))
			}
			for _, confusing := range "01ILOU" {
				if strings.ContainsRune(code, confusing) {
					t.Fatal("a generated code contains a character the alphabet excludes")
				}
			}
		}
		if normalizePairingCode(" abcd-efgh ") != "ABCDEFGH" {
			t.Fatal("a typed code is not normalized to the stored form")
		}
	})

	t.Run("expired", func(t *testing.T) {
		fixture := newPairingFixture(t)
		code, _, err := fixture.devices.BootstrapCode()
		if err != nil {
			t.Fatal(err)
		}
		fixture.advance(pairingCodeTTL)
		if _, _, err := fixture.devices.Pair(code, "late phone"); !errors.Is(err, ErrPairingCode) {
			t.Fatalf("an expired code answered %v, want a rejected code", err)
		}
	})

	t.Run("live until the last second", func(t *testing.T) {
		fixture := newPairingFixture(t)
		code, _, err := fixture.devices.BootstrapCode()
		if err != nil {
			t.Fatal(err)
		}
		fixture.advance(pairingCodeTTL - time.Second)
		device, _, err := fixture.devices.Pair(strings.ToLower(code), "on time phone")
		if err != nil {
			t.Fatal("a code used inside its TTL was rejected")
		}
		if device.Scope != hostauth.Admin {
			t.Fatalf("the bootstrap code granted %q, want admin", device.Scope)
		}
	})

	t.Run("single use", func(t *testing.T) {
		fixture := newPairingFixture(t)
		code, _, err := fixture.devices.IssueCode()
		if err != nil {
			t.Fatal(err)
		}
		device, token, err := fixture.devices.Pair(code, "Pixel 9")
		if err != nil {
			t.Fatal(err)
		}
		if device.Name != "Pixel 9" || device.Scope != hostauth.Control {
			t.Fatalf("a code issued by an admin device granted %+v", device)
		}
		if _, err := fixture.devices.Authorize(token); err != nil {
			t.Fatal("the token from a successful pairing did not authenticate")
		}
		if _, _, err := fixture.devices.Pair(code, "second phone"); !errors.Is(err, ErrPairingCode) {
			t.Fatalf("a consumed code answered %v, want a rejected code", err)
		}
	})

	t.Run("wrong code keeps the live one", func(t *testing.T) {
		fixture := newPairingFixture(t)
		code, _, err := fixture.devices.BootstrapCode()
		if err != nil {
			t.Fatal(err)
		}
		wrong := strings.Repeat("2", pairingCodeLength)
		if _, _, err := fixture.devices.Pair(wrong, "guessing phone"); !errors.Is(err, ErrPairingCode) {
			t.Fatalf("a wrong code answered %v", err)
		}
		if _, _, err := fixture.devices.Pair(code, "right phone"); err != nil {
			t.Fatal("a failed guess consumed the live code")
		}
	})

	t.Run("origin cooldown", func(t *testing.T) {
		fixture := newPairingFixture(t)
		code, _, err := fixture.devices.BootstrapCode()
		if err != nil {
			t.Fatal(err)
		}
		guesses := []string{"22222222", "33333333", "44444444", "55555555", "66666666"}
		for _, guess := range guesses {
			if _, _, err := fixture.devices.pairFrom("203.0.113.9", guess, "guessing phone"); !errors.Is(err, ErrPairingCode) {
				t.Fatalf("guess %d answered %v, want a rejected code", len(guess), err)
			}
		}
		var limited *pairingLimitError
		if _, _, err := fixture.devices.pairFrom("203.0.113.9", code, "correct but throttled"); !errors.As(err, &limited) {
			t.Fatalf("the sixth attempt from one origin answered %v, want a limit", err)
		}
		if limited.retryAfter > pairingSourceCooldown || limited.retryAfter <= 0 {
			t.Fatalf("origin cooldown = %v", limited.retryAfter)
		}
		// Another origin is unaffected, and the cooldown expires.
		if _, _, err := fixture.devices.pairFrom("198.51.100.4", code, "other origin"); err != nil {
			t.Fatal("a throttled origin took an unrelated origin down with it")
		}
		fixture = newPairingFixture(t)
		if _, _, err := fixture.devices.BootstrapCode(); err != nil {
			t.Fatal(err)
		}
		for range pairingFailureLimit {
			_, _, _ = fixture.devices.pairFrom("203.0.113.9", "22222222", "guessing phone")
		}
		fixture.advance(pairingSourceCooldown)
		if _, _, err := fixture.devices.pairFrom("203.0.113.9", "22222222", "after cooldown"); !errors.Is(err, ErrPairingCode) {
			t.Fatalf("a cooled-down origin answered %v, want a code check again", err)
		}
	})

	t.Run("global window", func(t *testing.T) {
		fixture := newPairingFixture(t)
		code, _, err := fixture.devices.BootstrapCode()
		if err != nil {
			t.Fatal(err)
		}
		for attempt := range pairingGlobalLimit {
			origin := "198.51.100." + strconv.Itoa(attempt)
			_, _, _ = fixture.devices.pairFrom(origin, "22222222", "guessing phone")
		}
		var limited *pairingLimitError
		if _, _, err := fixture.devices.pairFrom("192.0.2.77", code, "after the window filled"); !errors.As(err, &limited) {
			t.Fatalf("attempt %d answered %v, want the global limit", pairingGlobalLimit+1, err)
		}
		if limited.retryAfter <= 0 || limited.retryAfter > pairingGlobalWindow {
			t.Fatalf("global retry after = %v", limited.retryAfter)
		}
		fixture.advance(pairingGlobalWindow)
		if _, _, err := fixture.devices.Pair(code, "next window"); err != nil {
			t.Fatal("the global window never reopened")
		}
	})

	t.Run("device ceiling", func(t *testing.T) {
		fixture := newPairingFixture(t)
		for range maxDevices {
			code, _, err := fixture.devices.IssueCode()
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := fixture.devices.Pair(code, "device"); err != nil {
				t.Fatal(err)
			}
		}
		code, _, err := fixture.devices.IssueCode()
		if err != nil {
			t.Fatal(err)
		}
		var limited *pairingLimitError
		if _, _, err := fixture.devices.Pair(code, "device seventeen"); !errors.As(err, &limited) {
			t.Fatalf("the %dth device answered %v, want the device ceiling", maxDevices+1, err)
		}
	})
}

func TestRemovingAdminInvalidatesOutstandingInvitations(t *testing.T) {
	devices, _ := testPairedDevices(t, hostauth.Admin)
	admin := devices.List()[0]
	remoteCode, _, err := devices.issueForAdmin(admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	localCode, _, err := devices.RefreshLocalPairingCode()
	if err != nil {
		t.Fatal(err)
	}
	if err := devices.Revoke(admin.ID); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{remoteCode, localCode} {
		if _, _, err := devices.Pair(code, "Removed phone"); !errors.Is(err, ErrPairingCode) {
			t.Fatalf("old invitation accepted after removal: %v", err)
		}
	}
	if _, _, err := devices.issueForAdmin(admin.ID); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("removed admin created a new invitation: %v", err)
	}
}

// TestPairingErrorsNeverEchoTheCode checks the denial bodies: they must carry a
// typed reason and no part of the submitted code.
func TestPairingErrorsNeverEchoTheCode(t *testing.T) {
	devices := testDevices(t)
	code, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatal(err)
	}
	for _, submitted := range []string{code[:4] + "2222", strings.Repeat("2", pairingCodeLength), code[:3]} {
		_, _, err := devices.Pair(submitted, "phone")
		if err == nil {
			t.Fatal("a wrong code paired")
		}
		message := err.Error()
		if strings.Contains(message, submitted) && len(submitted) > 3 {
			t.Fatal("a pairing error repeated the submitted code")
		}
		if strings.Contains(message, "sha256") {
			t.Fatal("a pairing error exposed a token hash")
		}
	}
	if _, _, err := devices.Pair(code, "  "); !errors.Is(err, errPairingRequest) || strings.Contains(err.Error(), code) {
		t.Fatalf("a nameless pairing request answered %v", err)
	}
}

// TestPairingEndpointStatusCodes pins the HTTP contract of the exchange: a
// rejected code, a browser origin, a throttled origin and the global window each
// answer their own status with a typed body and no echo of the code.
func TestPairingEndpointStatusCodes(t *testing.T) {
	hostStore, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := host.Open(host.Options{Storage: hostStore})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	devices := testDevices(t)
	now := time.Unix(1_700_000_000, 0).UTC()
	devices.now = func() time.Time { return now }
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	post := func(origin, remote string, code string) *httptest.ResponseRecorder {
		body, err := json.Marshal(struct {
			Code       string `json:"code"`
			DeviceName string `json:"deviceName"`
		}{code, "Pixel 9"})
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, "/v1/pair", strings.NewReader(string(body)))
		request.Header.Set("Content-Type", "application/json; charset=utf-8")
		if origin != "" {
			request.Header.Set("Origin", origin)
		}
		request.RemoteAddr = remote
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}
	for _, media := range []string{"", "text/plain", "application/json-extra"} {
		request := httptest.NewRequest(http.MethodPost, "/v1/pair", strings.NewReader(`{}`))
		if media != "" {
			request.Header.Set("Content-Type", media)
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("Content-Type %q answered %d, want 415", media, recorder.Code)
		}
	}
	bootstrap, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatal(err)
	}

	if recorder := post("https://evil.example", "192.0.2.10:1234", bootstrap); recorder.Code != http.StatusForbidden {
		t.Fatalf("a browser origin answered %d, want 403", recorder.Code)
	}

	wrong := "22222222"
	rejected := post("", "192.0.2.10:1234", wrong)
	if rejected.Code != http.StatusUnauthorized {
		t.Fatalf("a wrong code answered %d, want 401", rejected.Code)
	}
	var body ProtocolError
	if err := json.Unmarshal(rejected.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error != ErrPairingCode.Error() || strings.Contains(rejected.Body.String(), wrong) || strings.Contains(rejected.Body.String(), bootstrap) {
		t.Fatalf("a rejected code leaked into the body: %+v", body)
	}

	// Four more failures throttle that origin: the sixth attempt is 429 even
	// with the correct code, and carries a Retry-After.
	for range pairingFailureLimit - 1 {
		_ = post("", "192.0.2.10:1234", wrong)
	}
	throttled := post("", "192.0.2.10:1234", bootstrap)
	if throttled.Code != http.StatusTooManyRequests {
		t.Fatalf("the sixth attempt from one origin answered %d, want 429", throttled.Code)
	}
	if throttled.Header().Get("Retry-After") == "" {
		t.Fatal("a throttled pairing answer carried no Retry-After")
	}

	// Exhausting the global window stops every origin, and the correct code
	// still works once the window reopens.
	for attempt := range pairingGlobalLimit {
		_ = post("", "198.51.100."+strconv.Itoa(attempt)+":1234", wrong)
	}
	if recorder := post("", "203.0.113.7:1234", bootstrap); recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("an exhausted global window answered %d, want 429", recorder.Code)
	}
	now = now.Add(pairingGlobalWindow)
	paired := post("", "203.0.113.7:1234", bootstrap)
	if paired.Code != http.StatusOK {
		t.Fatalf("a reopened window answered %d, want 200", paired.Code)
	}
	if got := paired.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("token response Cache-Control = %q, want no-store", got)
	}
	var accepted struct {
		Device Device `json:"device"`
		Token  string `json:"token"`
	}
	if err := json.Unmarshal(paired.Body.Bytes(), &accepted); err != nil {
		t.Fatal(err)
	}
	if accepted.Device.Name != "Pixel 9" || accepted.Device.Scope != hostauth.Admin || accepted.Token == "" {
		t.Fatalf("the exchange returned %+v", accepted.Device)
	}
	if _, err := devices.Authorize(accepted.Token); err != nil {
		t.Fatal("the token from the exchange did not authenticate")
	}
	issue := httptest.NewRequest(http.MethodPost, "/v1/pair/code", nil)
	issue.Header.Set("Authorization", "Bearer "+accepted.Token)
	issue.Header.Set(ProtocolHeader, strconv.Itoa(ProtocolVersion))
	issued := httptest.NewRecorder()
	handler.ServeHTTP(issued, issue)
	if issued.Code != http.StatusOK || issued.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("pairing code response: status %d, Cache-Control %q", issued.Code, issued.Header().Get("Cache-Control"))
	}
	if again := post("", "203.0.113.7:1234", bootstrap); again.Code != http.StatusUnauthorized {
		t.Fatalf("a consumed code answered %d, want 401", again.Code)
	}
}

func TestSeedPairingCodeReplacesExistingFile(t *testing.T) {
	directory := t.TempDir()
	path := PairingCodePath(directory)
	if err := os.WriteFile(path, []byte("placeholder\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	original, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	before, statErr := original.Stat()
	if err := errors.Join(statErr, original.Close()); err != nil {
		t.Fatal(err)
	}

	code, err := SeedPairingCode(directory)
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !after.Mode().IsRegular() || os.SameFile(before, after) {
		t.Fatal("the seed must be installed as a new regular file")
	}
	if runtime.GOOS != "windows" && after.Mode().Perm() != 0o600 {
		t.Fatalf("replacement seed permissions = %#o, want 0600", after.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !validPairingCode(code) || string(data) != code+"\n" {
		t.Fatal("the replacement seed does not contain the issued code and its newline")
	}
}

// TestPairingSeedFileRoundTrip covers the `--pair` delivery path that has no
// TTY: the code is written 0600, picked up by the next open, and the file is
// removed once the code is used.
func TestPairingSeedFileRoundTrip(t *testing.T) {
	directory := t.TempDir()
	seeded, err := SeedPairingCode(directory)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, pairingCodeFile)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("pairing-code permissions = %v, want 0600", info.Mode().Perm())
	}
	devices, err := OpenDevices(directory)
	if err != nil {
		t.Fatal(err)
	}
	// BootstrapCode must reuse the seeded code rather than print a second one.
	code, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatal(err)
	}
	if code != seeded {
		t.Fatal("the opened table did not adopt the seeded pairing code")
	}
	if _, _, err := devices.Pair(seeded, "seeded phone"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the pairing-code file survived its use")
	}

	// An expired seed is refused and deleted instead of reviving a fresh TTL.
	expired := t.TempDir()
	if _, err := SeedPairingCode(expired); err != nil {
		t.Fatal(err)
	}
	seed := filepath.Join(expired, pairingCodeFile)
	stale := time.Now().Add(-2 * pairingCodeTTL)
	if err := os.Chtimes(seed, stale, stale); err != nil {
		t.Fatal(err)
	}
	opened, err := OpenDevices(expired)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := opened.BootstrapCode(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(seed); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("an expired pairing-code file was kept")
	}
}
