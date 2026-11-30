package remote

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// HostIdentity is the stable name a client sees before it authenticates. It
// lives in the fixed configuration entry, so switching data roots keeps it.
type HostIdentity struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
}

// EnsureHostIdentity reads the entry's host identity, creating it on first use.
// The file is 0600: it is not a credential, but it names the machine that owns
// every session, so it stays with the other configuration files.
func EnsureHostIdentity(configDirectory string) (HostIdentity, error) {
	path := filepath.Join(configDirectory, "host.json")
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		var identity HostIdentity
		if err := json.Unmarshal(data, &identity); err != nil {
			return HostIdentity{}, err
		}
		if identity.ID == "" {
			return HostIdentity{}, errors.New("host identity has no id")
		}
		if identity.Name == "" {
			identity.Name = defaultHostName()
		}
		return identity, nil
	case errors.Is(err, os.ErrNotExist):
		identity := HostIdentity{ID: shortID(), Name: defaultHostName(), CreatedAt: time.Now().UTC()}
		encoded, err := json.MarshalIndent(identity, "", "  ")
		if err != nil {
			return HostIdentity{}, err
		}
		if err := os.WriteFile(path, encoded, 0o600); err != nil {
			return HostIdentity{}, err
		}
		return identity, nil
	default:
		return HostIdentity{}, err
	}
}

// shortID keeps the handshake body small and the identity readable.
func shortID() string { return strings.ToLower(rand.Text()[:8]) }

// defaultHostName is a display label only; it never has to be unique.
func defaultHostName() string {
	hostname, err := os.Hostname()
	if err != nil || strings.TrimSpace(hostname) == "" {
		return "GCode host"
	}
	return hostname
}
