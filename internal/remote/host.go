package remote

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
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

// HostIdentity is the stable name a client sees before it authenticates. It
// lives in the fixed configuration entry, so switching data roots keeps it.
type HostIdentity struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	key       ed25519.PrivateKey
	CreatedAt time.Time `json:"createdAt"`
}

type hostSigningKey struct {
	Seed []byte `json:"seed"`
}

// Serialize creation within a process. The server and desktop already own
// the configuration directory lock before initializing their identity.
var hostIdentityMu sync.Mutex

// EnsureHostIdentity loads the local signing key and the public identity.
// The signing seed lives separately from host.json, which is public metadata.
func EnsureHostIdentity(configDirectory string) (HostIdentity, error) {
	hostIdentityMu.Lock()
	defer hostIdentityMu.Unlock()

	path := filepath.Join(configDirectory, "host.json")
	keyPath := filepath.Join(configDirectory, "host-signing-key.json")
	var identity HostIdentity
	data, err := os.ReadFile(path)
	if err == nil {
		if err := json.Unmarshal(data, &identity); err != nil {
			return HostIdentity{}, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return HostIdentity{}, err
	}
	key, err := loadHostKey(keyPath, identity.ID == "")
	if err != nil {
		return HostIdentity{}, err
	}
	identity.key = key
	id := HostIDForKey(identity.PublicKey())
	if identity.ID != "" && identity.ID != id {
		return HostIdentity{}, errors.New("host identity does not match its signing key")
	}
	if identity.Name == "" {
		identity.Name = defaultHostName()
	}
	if identity.ID == "" {
		identity.ID = id
		identity.CreatedAt = time.Now().UTC()
		if err := storage.WriteJSON(path, identity); err != nil {
			return HostIdentity{}, err
		}
	}
	return identity, nil
}

func loadHostKey(path string, create bool) (ed25519.PrivateKey, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		var saved hostSigningKey
		if err := json.Unmarshal(data, &saved); err != nil {
			return nil, err
		}
		if len(saved.Seed) != ed25519.SeedSize {
			return nil, errors.New("host identity has no valid signing seed")
		}
		return ed25519.NewKeyFromSeed(saved.Seed), nil
	}
	if !create || !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	if err := storage.WriteJSON(path, hostSigningKey{Seed: key.Seed()}); err != nil {
		return nil, err
	}
	return key, nil
}

// HostIDForKey derives the public routing identifier from an Ed25519 key.
func HostIDForKey(key ed25519.PublicKey) string {
	digest := sha256.Sum256(key)
	return hex.EncodeToString(digest[:])
}

func (h HostIdentity) PublicKey() ed25519.PublicKey {
	if len(h.key) != ed25519.PrivateKeySize {
		return nil
	}
	return h.key.Public().(ed25519.PublicKey)
}

func (h HostIdentity) SignRegistration(challenge []byte) ([]byte, error) {
	if len(h.key) != ed25519.PrivateKeySize {
		return nil, errors.New("host identity has no signing key")
	}
	return ed25519.Sign(h.key, challenge), nil
}

// defaultHostName is a display label only; it never has to be unique.
func defaultHostName() string {
	hostname, err := os.Hostname()
	if err != nil || strings.TrimSpace(hostname) == "" {
		return "GCode host"
	}
	return hostname
}
