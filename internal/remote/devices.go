package remote

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gcode/internal/hostauth"
	"gcode/internal/storage"
)

// Device is one paired client as the host and the other clients see it. It
// never carries a credential: a token exists in plaintext only in the response
// that issues it, and the host keeps its SHA-256 in devices.json.
type Device struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Scope     hostauth.Scope `json:"scope"`
	CreatedAt time.Time      `json:"createdAt"`
	LastSeen  time.Time      `json:"lastSeen"`
	RevokedAt *time.Time     `json:"revokedAt,omitempty"`
	Online    bool           `json:"-"`
}

const (
	devicesFormat = 1
	// devicesFileName is the file the host owns. It sits next to host.json in
	// the configuration entrance and holds nothing but hashes.
	devicesFileName = "devices.json"
	// minDeviceTokenLength is the floor the protocol document gives a device
	// token; it is checked on both sides so a truncated token never travels.
	minDeviceTokenLength = 24
	// lastSeenPersistInterval debounces the only field that changes on the hot
	// path. Authentication must not touch the disk per request, so LastSeen is
	// written at most once per interval and always flushed by a real change.
	lastSeenPersistInterval = time.Minute
)

var ErrDeviceNotFound = errors.New("device not found")

// deviceRecord is what devices.json stores for one device: the public fields
// plus the hash. The token itself is never written anywhere.
type deviceRecord struct {
	Device
	TokenHash string `json:"tokenHash"`
	revoked   chan struct{}
	terminal  chan struct{}
	streams   int
}

type devicesFile struct {
	Format  int            `json:"format"`
	Devices []deviceRecord `json:"devices"`
}

// Devices is the host's device table: every paired client, its scope and the
// SHA-256 of its token. It is safe for concurrent use and keeps the whole table
// in memory, so authorizing a request never reads the disk.
type Devices struct {
	mu      sync.Mutex
	path    string
	ledger  *idempotencyLedger
	records []deviceRecord
	changes chan<- struct{}
	// codes are the live pairing codes. They are deliberately not persisted: a
	// restart invalidates them, and the seed file is the only on-disk form.
	codes []pairingCode
	// sources tracks pairing failures per network origin (see pairing.go).
	sources map[string]*pairingSource
	// attempts is the global rolling window of pairing attempts.
	attempts []time.Time
	dirty    bool
	// pendingRevocations tracks devices blocked in memory whose revocation still
	// needs a successful write. LastSeen can also make the table dirty.
	pendingRevocations map[string]struct{}
	// persistedAt is when the table was last written; it drives the LastSeen
	// debounce in Authorize.
	persistedAt time.Time
	// writes counts successful writes. Tests assert the debounce with it.
	writes int
	now    func() time.Time
}

// OpenDevices reads the device table from the configuration entrance, creating
// it on first use. A pending pairing-code file written by SeedPairingCode is
// picked up here, so a `--pair` seed survives the startup sequence.
func OpenDevices(configDirectory string) (*Devices, error) {
	if strings.TrimSpace(configDirectory) == "" {
		return nil, errors.New("a device table needs a configuration directory")
	}
	devices := &Devices{
		path:    filepath.Join(configDirectory, devicesFileName),
		sources: make(map[string]*pairingSource),
		now:     func() time.Time { return time.Now().UTC() },
	}
	data, err := os.ReadFile(devices.path)
	switch {
	case err == nil:
		var file devicesFile
		if err := json.Unmarshal(data, &file); err != nil {
			return nil, err
		}
		if file.Format != devicesFormat {
			return nil, errors.New("devices.json has an unsupported format")
		}
		devices.records = file.Devices
	case !errors.Is(err, os.ErrNotExist):
		return nil, err
	}
	devices.persistedAt = devices.now()
	devices.mu.Lock()
	devices.loadPairingSeedLocked(devices.persistedAt)
	devices.mu.Unlock()
	return devices, nil
}

// Empty reports whether no live device is paired. Revoking every device returns
// the host to its bootstrap state, which is why a revoked table still counts as
// empty.
func (d *Devices) Empty() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.emptyLocked()
}

func (d *Devices) emptyLocked() bool {
	for _, record := range d.records {
		if record.RevokedAt == nil {
			return false
		}
	}
	return true
}

func (d *Devices) RelayGrants(hostID string) []hostauth.RelayGrant {
	d.mu.Lock()
	defer d.mu.Unlock()
	grants := make([]hostauth.RelayGrant, 0, maxDevices)
	for _, record := range d.records {
		if record.RevokedAt == nil {
			grants = append(grants, hostauth.RelayGrant{TokenHash: hostauth.TokenHash(hostauth.RelayCredential(record.TokenHash, hostID)), Scope: record.Scope})
		}
	}
	return grants
}

// List returns the live devices. Revoked devices are gone, and no token or hash
// is reachable from the result, so it is safe to encode straight to a client.
func (d *Devices) List() []Device {
	d.mu.Lock()
	defer d.mu.Unlock()
	devices := make([]Device, 0, len(d.records))
	for _, record := range d.records {
		if record.RevokedAt != nil {
			continue
		}
		device := record.Device
		device.Online = record.streams > 0
		devices = append(devices, device)
	}
	return devices
}

// NotifyChanges connects the local device list to this listener. The consumer
// reads a fresh snapshot, so multiple changes can share one notification.
func (d *Devices) NotifyChanges(ch chan<- struct{}) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.changes = ch
}

func (d *Devices) notifyLocked() {
	select {
	case d.changes <- struct{}{}:
	default:
	}
}

// Count long-lived subscriptions only. A phone may have several active at
// once, and a short request (including a handshake) isn't a connection.
func (d *Devices) trackStream(id string, delta int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range d.records {
		record := &d.records[i]
		if record.ID == id && record.RevokedAt == nil {
			online := record.streams > 0
			record.streams += delta
			if online != (record.streams > 0) {
				d.notifyLocked()
			}
			return
		}
	}
}

// Authorize resolves a bearer token to its device. Wrong, unknown and revoked
// tokens are one answer: the caller must not learn which. The comparison walks
// every record without early exit, so its cost does not depend on which device
// matched. A success refreshes LastSeen in memory and writes it at most once per
// lastSeenPersistInterval.
func (d *Devices) Authorize(token string) (Device, error) {
	if len(token) < minDeviceTokenLength {
		return Device{}, ErrUnauthorized
	}
	sum := hostauth.TokenHash(token)
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	matched := -1
	for i := range d.records {
		if subtle.ConstantTimeCompare([]byte(sum), []byte(d.records[i].TokenHash)) == 1 {
			matched = i
		}
	}
	if matched < 0 || d.records[matched].RevokedAt != nil {
		return Device{}, ErrUnauthorized
	}
	record := &d.records[matched]
	record.LastSeen = now.UTC()
	d.dirty = true
	if now.Sub(d.persistedAt) >= lastSeenPersistInterval {
		// A failed write keeps the table dirty and is retried on the next
		// opportunity; it must never turn a valid token into an error.
		_ = d.flushLocked(now)
	}
	return record.Device, nil
}

// revocationSignal subscribes to the paired device under the same lock as Revoke.
func (d *Devices) revocationSignal(id string) (<-chan struct{}, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range d.records {
		record := &d.records[i]
		if record.ID == id && record.RevokedAt == nil {
			if record.revoked == nil {
				record.revoked = make(chan struct{})
			}
			return record.revoked, true
		}
	}
	return nil, false
}

// Revoke removes one device's authority. The next request from that token fails
// without a restart, because Authorize reads this table on every call. The
// revocation holds in memory even if persisting it fails. Revoke reports the
// write error so callers can publish the new relay grants and retry persistence.
func (d *Devices) Revoke(id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	for i := range d.records {
		record := &d.records[i]
		if record.ID != id {
			continue
		}
		if record.RevokedAt == nil {
			revoked := now.UTC()
			record.RevokedAt = &revoked
			if record.revoked != nil {
				close(record.revoked)
				record.revoked = nil
			}
			if record.terminal != nil {
				close(record.terminal)
				record.terminal = nil
			}
			// A removed admin must not be able to pair again using a code it
			// issued earlier. Rotate any invitation visible on the desktop too.
			for i := len(d.codes) - 1; i >= 0; i-- {
				if d.codes[i].issuer == id || d.codes[i].local {
					d.dropCodeLocked(i)
				}
			}
			d.notifyLocked()
			d.dirty = true
		} else if _, pending := d.pendingRevocations[id]; !pending {
			return ErrDeviceNotFound
		}
		if err := d.flushLocked(now); err != nil {
			if d.pendingRevocations == nil {
				d.pendingRevocations = make(map[string]struct{})
			}
			d.pendingRevocations[id] = struct{}{}
			return err
		}
		return nil
	}
	return ErrDeviceNotFound
}

// FlushRevocations prevents a listener restart from reloading a credential
// that was already blocked in memory during a temporary write failure.
func (d *Devices) FlushRevocations() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.pendingRevocations) == 0 {
		return nil
	}
	return d.flushLocked(d.now())
}

// flushLocked writes the table when it has pending changes.
func (d *Devices) flushLocked(now time.Time) error {
	if !d.dirty {
		return nil
	}
	if err := d.writeLocked(); err != nil {
		return err
	}
	clear(d.pendingRevocations)
	d.dirty = false
	d.persistedAt = now
	return nil
}

// writeLocked atomically replaces devices.json with mode 0600 through the
// shared application-configuration writer.
func (d *Devices) writeLocked() error {
	file := devicesFile{Format: devicesFormat, Devices: make([]deviceRecord, len(d.records))}
	copy(file.Devices, d.records)
	encoded, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	if err := storage.WriteJSONBytes(d.path, encoded); err != nil {
		return err
	}
	d.writes++
	return nil
}

const deviceTokenPrefix = "gcode1."

// DeviceID is the public label for matching this client to the host's device
// list, including while offline. Authorization always checks the entire token.
func (c *Client) DeviceID() string {
	body, ok := strings.CutPrefix(c.token, deviceTokenPrefix)
	if !ok {
		return ""
	}
	id, secret, ok := strings.Cut(body, ".")
	if !ok || len(secret) != base64.RawURLEncoding.EncodedLen(32) {
		return ""
	}
	suffix, ok := strings.CutPrefix(id, "dev_")
	if !ok || len(suffix) != 8 || strings.Trim(suffix, "abcdefghijklmnopqrstuvwxyz234567") != "" {
		return ""
	}
	return id
}

func newDeviceToken(deviceID string) (string, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return "", err
	}
	return deviceTokenPrefix + deviceID + "." + base64.RawURLEncoding.EncodeToString(secret), nil
}

func newDeviceID() string { return "dev_" + strings.ToLower(rand.Text()[:8]) }
