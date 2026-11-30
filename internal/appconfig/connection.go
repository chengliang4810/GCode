// Package appconfig owns local application preferences independently of remote hosts.
package appconfig

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"

	"gcode/internal/contracts"
	"gcode/internal/remote"
	"gcode/internal/storage"
)

type Connection struct {
	URL     string `json:"url"`
	Token   string `json:"token"`
	Enabled bool   `json:"enabled"`
}
type Connections struct {
	mu     sync.Mutex
	store  *storage.Store
	config Connection
	active string
}

func OpenConnections(store *storage.Store) (*Connections, error) {
	manager := &Connections{store: store}
	// The file holds a bearer token, so it is read with the same protections
	// Save applies instead of a plain read.
	err := store.Load("connection.json", &manager.config)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err != nil {
		return nil, err
	}
	return manager, nil
}
func (m *Connections) Credentials() Connection { m.mu.Lock(); defer m.mu.Unlock(); return m.config }
func (m *Connections) Activate(address string) { m.mu.Lock(); m.active = address; m.mu.Unlock() }
func (m *Connections) ConnectionInfo(ctx context.Context) (contracts.ConnectionInfo, error) {
	if err := ctx.Err(); err != nil {
		return contracts.ConnectionInfo{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	target := ""
	if m.config.Enabled {
		target = m.config.URL
	}
	return contracts.ConnectionInfo{URL: m.config.URL, Enabled: m.config.Enabled, HasToken: m.config.Token != "", ActiveURL: m.active, Pending: target != m.active}, nil
}

// PairDevice performs the host pairing exchange and saves the credential it
// received. The token is never logged and never returned to the UI: the saved
// connection is the only place it lives.
//
// Pairing needs a direct connection. The relay authenticates a client connection
// with an already-paired device token, and pairing is what creates that token,
// so the first pairing of a desktop cannot run through the relay. A relay
// address is refused with that sentence instead of a generic failure; pointing
// the saved connection at the relay afterwards works and keeps the same token,
// because the credential belongs to the host's device table, not to a URL.
func (m *Connections) PairDevice(ctx context.Context, input contracts.PairDeviceInput) (contracts.ConnectionInfo, error) {
	if err := ctx.Err(); err != nil {
		return contracts.ConnectionInfo{}, err
	}
	address := strings.TrimSpace(input.Address)
	code := strings.TrimSpace(input.PairingCode)
	name := strings.TrimSpace(input.DeviceName)
	if address == "" {
		return contracts.ConnectionInfo{}, errors.New("enter the host address")
	}
	if len(code) != 8 {
		return contracts.ConnectionInfo{}, errors.New("enter the 8-character pairing code")
	}
	if name == "" {
		return contracts.ConnectionInfo{}, errors.New("enter a device name")
	}
	target, err := contracts.ParseTarget(address)
	if err != nil {
		return contracts.ConnectionInfo{}, err
	}
	if target.Relay {
		return contracts.ConnectionInfo{}, errors.New("pairing a new desktop needs a direct connection to the host: pair with the host's https:// address first, then switch the saved address to the relay")
	}
	client, err := remote.NewPairingClient(target.Origin)
	if err != nil {
		return contracts.ConnectionInfo{}, err
	}
	defer client.Close()
	if _, err := client.Pair(ctx, code, name); err != nil {
		return contracts.ConnectionInfo{}, err
	}
	token := client.DeviceToken()
	if err := m.ConfigureConnection(ctx, contracts.ConnectionInput{URL: target.Origin, Token: token, Enabled: true}); err != nil {
		return contracts.ConnectionInfo{}, err
	}
	return m.ConnectionInfo(ctx)
}

func (m *Connections) ConfigureConnection(ctx context.Context, input contracts.ConnectionInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	config := Connection{URL: strings.TrimSpace(input.URL), Token: input.Token, Enabled: input.Enabled}
	if input.PreserveToken {
		config.Token = m.config.Token
	}
	if input.PreserveToken && config.Enabled && config.URL != m.config.URL {
		return errors.New("enter the token when changing the remote host")
	}
	if config.Enabled {
		target, err := contracts.ParseTarget(config.URL)
		if err != nil {
			return err
		}
		config.URL = target.Raw
		if len(config.Token) < 24 {
			return errors.New("remote API token must contain at least 24 characters")
		}
	}
	if err := m.store.Save("connection.json", config); err != nil {
		return err
	}
	m.config = config
	return nil
}
