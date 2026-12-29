package remote

import (
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gcode/internal/hostauth"
	"gcode/internal/storage"
)

const (
	// pairingCodeTTL is how long one code stays live. Ten minutes is short
	// enough that a leaked code is only a short window and long enough for a
	// human to type it on a phone.
	pairingCodeTTL = 600 * time.Second
	// pairingCodeLength counts characters without the display dash.
	pairingCodeLength = 8
	// pairingAlphabet is Crockford Base32 without the characters that get
	// confused when read aloud: no I, L, O, U and no 0 or 1.
	pairingAlphabet = "23456789ABCDEFGHJKMNPQRSTVWXYZ"
	// pairingCodeFile is the seed file a `--pair` start writes when it has no
	// TTY to print on. It never reaches journald by design.
	pairingCodeFile = "pairing-code"
	// maxPairingCodes bounds the in-memory set: an admin device cannot grow it.
	maxPairingCodes = 8
	// pairingFailureLimit is how many consecutive failures from one origin are
	// tolerated before that origin is throttled.
	pairingFailureLimit = 5
	// pairingSourceCooldown is how long a throttled origin stays blocked.
	pairingSourceCooldown = 15 * time.Minute
	// pairingGlobalLimit caps attempts per host, not per origin: the global
	// window is what stops a distributed brute force.
	pairingGlobalLimit  = 20
	pairingGlobalWindow = time.Minute
	// maxPairingSources bounds the per-origin map. An attacker controls the
	// source address, so the map needs a ceiling; the global window keeps
	// working when it collapses.
	maxPairingSources = 512
)

// errPairingRequest reports a malformed pairing request, as opposed to a wrong
// code. Neither answer may repeat the code: the messages below never include it.
var errPairingRequest = errors.New("pairing request is missing a code or device name")

// pairingLimitError carries the reason and, when it is time-based, how long the
// caller should wait. The response uses it for 429 and Retry-After.
type pairingLimitError struct {
	reason     string
	retryAfter time.Duration
}

func (e *pairingLimitError) Error() string { return e.reason }

// pairingCode is one live code and the authority it grants. A code is consumed
// by the first successful exchange; failures leave it live.
type pairingCode struct {
	code     string
	issuer   string
	scope    hostauth.Scope
	expires  time.Time
	fromFile bool
	local    bool
}

// pairingSource is one origin's pairing history. Failures are consecutive:
// a success clears them.
type pairingSource struct {
	failures     int
	blockedUntil time.Time
	seen         time.Time
}

// BootstrapCode returns the code the first device pairs with, granting admin.
// It is only available while no live device exists, and it reuses a code that a
// seed file already handed to the operator instead of handing out a second one.
func (d *Devices) BootstrapCode() (string, time.Time, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	d.pruneCodesLocked(now)
	if !d.emptyLocked() {
		return "", time.Time{}, errors.New("a device is already paired; issue a code from an admin device")
	}
	for _, code := range d.codes {
		if code.fromFile {
			return code.code, code.expires, nil
		}
	}
	return d.issueLocked(now, hostauth.Admin, false)
}

// IssueCode issues a control-scoped invitation from the host.
func (d *Devices) IssueCode() (string, time.Time, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.issueLocked(d.now(), hostauth.Control, false)
}

func (d *Devices) issueForAdmin(id string) (string, time.Time, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, record := range d.records {
		if record.ID == id && record.RevokedAt == nil && hostauth.Allows(record.Scope, hostauth.Admin) {
			code, expiry, err := d.issueLocked(d.now(), hostauth.Control, false)
			if err == nil {
				d.codes[len(d.codes)-1].issuer = id
			}
			return code, expiry, err
		}
	}
	return "", time.Time{}, ErrUnauthorized
}

// RefreshLocalPairingCode replaces the invitation shown on the local console
// or desktop. Its privileges are determined under the device table lock.
func (d *Devices) RefreshLocalPairingCode() (string, time.Time, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	d.pruneCodesLocked(now)
	scope := hostauth.Control
	if d.emptyLocked() {
		scope = hostauth.Admin
	}
	code, expiry, err := d.issueLocked(now, scope, false)
	if err != nil {
		return "", time.Time{}, err
	}
	d.codes[len(d.codes)-1].local = true
	for i := len(d.codes) - 2; i >= 0; i-- {
		if d.codes[i].local || d.codes[i].scope == hostauth.Admin {
			d.dropCodeLocked(i)
		}
	}
	return code, expiry, nil
}

func (d *Devices) issueLocked(now time.Time, scope hostauth.Scope, fromFile bool) (string, time.Time, error) {
	code, err := newPairingCode()
	if err != nil {
		return "", time.Time{}, err
	}
	for len(d.codes) >= maxPairingCodes {
		d.dropCodeLocked(0)
	}
	expires := now.Add(pairingCodeTTL)
	d.codes = append(d.codes, pairingCode{code: code, scope: scope, expires: expires, fromFile: fromFile})
	return code, expires, nil
}

// Pair consumes a code and returns the new device plus its token. The token is
// returned exactly once and is never written in plaintext; the same code fails
// the second time because the first success removes it.
func (d *Devices) Pair(code, name string) (Device, string, error) {
	return d.pairFrom("", code, name)
}

// pairFrom is Pair from a known network origin. source is the caller's host
// address as the listener saw it; it is never taken from a client header. An
// empty source only counts against the global window.
func (d *Devices) pairFrom(source, code, name string) (Device, string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Device{}, "", errPairingRequest
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	d.pruneCodesLocked(now)
	if err := d.chargeAttemptLocked(source, now); err != nil {
		return Device{}, "", err
	}
	normalized := normalizePairingCode(code)
	matched := -1
	for i := range d.codes {
		if subtle.ConstantTimeCompare([]byte(normalized), []byte(d.codes[i].code)) == 1 {
			matched = i
		}
	}
	if matched < 0 {
		d.recordFailureLocked(source, now)
		return Device{}, "", ErrPairingCode
	}
	if d.liveDevicesLocked() >= maxDevices {
		return Device{}, "", &pairingLimitError{reason: "device limit reached"}
	}
	pending := d.codes[matched]
	if pending.scope == hostauth.Admin && !d.emptyLocked() {
		d.dropCodeLocked(matched)
		return Device{}, "", ErrPairingCode
	}
	id := newDeviceID()
	token, err := newDeviceToken(id)
	if err != nil {
		return Device{}, "", err
	}
	record := deviceRecord{
		Device: Device{
			ID:        id,
			Name:      name,
			Scope:     pending.scope,
			CreatedAt: now.UTC(),
			LastSeen:  now.UTC(),
		},
		TokenHash: hostauth.TokenHash(token),
	}
	d.records = append(d.records, record)
	d.dirty = true
	if err := d.flushLocked(now); err != nil {
		// The token was never handed out, so the device must not survive the
		// failed write: a client holding a token the host forgot on restart is
		// worse than a retry.
		d.records = d.records[:len(d.records)-1]
		return Device{}, "", err
	}
	d.dropCodeLocked(matched)
	d.clearFailuresLocked(source)
	d.notifyLocked()
	return record.Device, token, nil
}

// Drop the consumed or expired code, and the seed file with it: the file is
// deleted when the code is used and when it expires, whichever comes first.
func (d *Devices) dropCodeLocked(index int) {
	if index < 0 || index >= len(d.codes) {
		return
	}
	code := d.codes[index]
	d.codes = append(d.codes[:index], d.codes[index+1:]...)
	if code.fromFile {
		_ = os.Remove(d.seedPath())
	}
}

func (d *Devices) pruneCodesLocked(now time.Time) {
	live := d.codes[:0]
	for _, code := range d.codes {
		if now.Before(code.expires) {
			live = append(live, code)
			continue
		}
		if code.fromFile {
			_ = os.Remove(d.seedPath())
		}
	}
	d.codes = live
}

// chargeAttemptLocked applies the global window and the per-origin cooldown,
// then records this attempt. Attempts are counted before the code is examined,
// so a flood of wrong guesses is what fills the window.
func (d *Devices) chargeAttemptLocked(source string, now time.Time) error {
	window := d.attempts[:0]
	for _, at := range d.attempts {
		if now.Sub(at) < pairingGlobalWindow {
			window = append(window, at)
		}
	}
	d.attempts = window
	if len(d.attempts) >= pairingGlobalLimit {
		oldest := d.attempts[0]
		return &pairingLimitError{reason: "too many pairing attempts", retryAfter: pairingGlobalWindow - now.Sub(oldest)}
	}
	if origin := d.sources[source]; origin != nil && source != "" {
		if now.Before(origin.blockedUntil) {
			return &pairingLimitError{reason: "too many pairing attempts from this address", retryAfter: origin.blockedUntil.Sub(now)}
		}
	}
	d.attempts = append(d.attempts, now)
	if source != "" {
		d.touchSourceLocked(source, now)
	}
	return nil
}

func (d *Devices) touchSourceLocked(source string, now time.Time) {
	if len(d.sources) >= maxPairingSources {
		if _, known := d.sources[source]; !known {
			// The map is a defence against one address, not an audit log; when
			// it fills up under a distributed attack, dropping it keeps the
			// global window authoritative.
			clear(d.sources)
		}
	}
	origin := d.sources[source]
	if origin == nil {
		origin = &pairingSource{}
		d.sources[source] = origin
	}
	origin.seen = now
}

func (d *Devices) recordFailureLocked(source string, now time.Time) {
	if source == "" {
		return
	}
	origin := d.sources[source]
	if origin == nil {
		origin = &pairingSource{}
		d.sources[source] = origin
	}
	origin.failures++
	origin.seen = now
	if origin.failures >= pairingFailureLimit {
		origin.failures = 0
		origin.blockedUntil = now.Add(pairingSourceCooldown)
	}
}

func (d *Devices) clearFailuresLocked(source string) {
	if source == "" {
		return
	}
	if origin := d.sources[source]; origin != nil {
		origin.failures = 0
	}
}

func (d *Devices) liveDevicesLocked() int {
	live := 0
	for _, record := range d.records {
		if record.RevokedAt == nil {
			live++
		}
	}
	return live
}

// SeedPairingCode atomically installs a one-time code at <configDirectory>/pairing-code (0600)
// for the `--pair` path that has no TTY to print on, and returns the plaintext
// for the TTY path. Call it before OpenDevices: opening the device table picks
// the seed up, and the file is removed once the code is used or has expired.
func SeedPairingCode(configDirectory string) (string, error) {
	if strings.TrimSpace(configDirectory) == "" {
		return "", errors.New("a pairing code needs a configuration directory")
	}
	code, err := newPairingCode()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(configDirectory, 0o700); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(configDirectory)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err := storage.WriteBytesRoot(root, pairingCodeFile, []byte(code+"\n")); err != nil {
		return "", err
	}
	return code, nil
}

// loadPairingSeedLocked consumes a pending seed file at startup. The file's own
// age bounds the TTL, so a seed left behind by a host that never started cannot
// come back with a fresh ten minutes. An expired or malformed seed is deleted.
func (d *Devices) loadPairingSeedLocked(now time.Time) {
	info, err := os.Stat(d.seedPath())
	if err != nil {
		return
	}
	data, err := os.ReadFile(d.seedPath())
	if err != nil {
		return
	}
	code := normalizePairingCode(string(data))
	expires := info.ModTime().Add(pairingCodeTTL)
	if !now.Before(expires) || !validPairingCode(code) {
		_ = os.Remove(d.seedPath())
		return
	}
	for _, live := range d.codes {
		if live.code == code {
			return
		}
	}
	d.codes = append(d.codes, pairingCode{code: code, scope: hostauth.Admin, expires: expires, fromFile: true})
}

func (d *Devices) seedPath() string { return filepath.Join(filepath.Dir(d.path), pairingCodeFile) }

// newPairingCode draws an unbiased code. Bytes above the largest multiple of the
// alphabet size are rejected so every character is equally likely.
func newPairingCode() (string, error) {
	limit := 256 / len(pairingAlphabet) * len(pairingAlphabet)
	var code strings.Builder
	var sample [1]byte
	for code.Len() < pairingCodeLength {
		if _, err := rand.Read(sample[:]); err != nil {
			return "", err
		}
		if int(sample[0]) >= limit {
			continue
		}
		code.WriteByte(pairingAlphabet[int(sample[0])%len(pairingAlphabet)])
	}
	return code.String(), nil
}

// normalizePairingCode accepts the shape a human types: lower or upper case,
// with or without the display dash or spaces.
func normalizePairingCode(raw string) string {
	var code strings.Builder
	for _, char := range strings.ToUpper(strings.TrimSpace(raw)) {
		switch char {
		case '-', ' ', '_':
			continue
		}
		code.WriteRune(char)
	}
	return code.String()
}

func validPairingCode(code string) bool {
	if len(code) != pairingCodeLength {
		return false
	}
	for _, char := range code {
		if !strings.ContainsRune(pairingAlphabet, char) {
			return false
		}
	}
	return true
}

// PairingCodePath is where a non-TTY host leaves its bootstrap code. Callers
// that print a path (the CLI, the deployment guide) must not re-derive it.
func PairingCodePath(configDirectory string) string {
	return filepath.Join(configDirectory, pairingCodeFile)
}
