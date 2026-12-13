package remote

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gcode/internal/storage"
)

// Device is one paired client as the host and the other clients see it. It
// never carries a credential: a token exists in plaintext only in the response
// that issues it, and the host keeps its SHA-256 in devices.json.
type Device struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Scope     Scope      `json:"scope"`
	CreatedAt time.Time  `json:"createdAt"`
	LastSeen  time.Time  `json:"lastSeen"`
	RevokedAt *time.Time `json:"revokedAt,omitempty"`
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

var errDeviceNotFound = errors.New("device not found")

// deviceRecord is what devices.json stores for one device: the public fields
// plus the hash. The token itself is never written anywhere.
type deviceRecord struct {
	Device
	TokenHash string `json:"tokenHash"`
	revoked   chan struct{}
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

// RelayGrant contains only the credential digest and scope needed to admit a
// device to an encrypted stream. The host still authorizes each inner request.
type RelayGrant struct {
	TokenHash string `json:"tokenHash"`
	Scope     Scope  `json:"scope"`
}

func (d *Devices) RelayGrants() []RelayGrant {
	d.mu.Lock()
	defer d.mu.Unlock()
	grants := make([]RelayGrant, 0, maxDevices)
	for _, record := range d.records {
		if record.RevokedAt == nil {
			grants = append(grants, RelayGrant{TokenHash: record.TokenHash, Scope: record.Scope})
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
		devices = append(devices, record.Device)
	}
	return devices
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
	sum := tokenHash(token)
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
			d.dirty = true
		} else if _, pending := d.pendingRevocations[id]; !pending {
			return errDeviceNotFound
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
	return errDeviceNotFound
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

// pairingToken is the credential a paired device sends as a bearer token. It
// names the device so the host can attribute a request without a lookup, and
// the secret half is 32 random bytes.
func newDeviceToken(deviceID string) (string, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return "", err
	}
	return "gcode1." + deviceID + "." + base64.RawURLEncoding.EncodeToString(secret), nil
}

// tokenHash is the only form in which a token reaches the disk.
// TokenHash is the stored form of a device token: the host keeps only this, so
// synchronization to a relay never carries a plaintext credential.
func TokenHash(token string) string { return tokenHash(token) }

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func newDeviceID() string { return "dev_" + strings.ToLower(rand.Text()[:8]) }
