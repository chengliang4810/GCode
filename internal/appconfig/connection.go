// Package appconfig owns local application preferences independently of remote hosts.
package appconfig

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/relaydial"
	"gcode/internal/remote"
	"gcode/internal/storage"
)

type Connection struct {
	RelayPassword string `json:"-"`
	URL           string `json:"url"`
	Token         string `json:"token"`
	Enabled       bool   `json:"-"`
	ID            string `json:"id,omitempty"`
	Fingerprint   string `json:"fingerprint,omitempty"`
	Name          string `json:"name,omitempty"`
}

type connectionFile struct {
	Selected       string            `json:"selected,omitempty"`
	Enabled        bool              `json:"enabled"`
	Devices        []Connection      `json:"devices"`
	RelayPasswords map[string]string `json:"relayPasswords,omitempty"`
}

type Connections struct {
	mu     sync.Mutex
	store  *storage.Store
	config connectionFile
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
func (m *Connections) Credentials() Connection {
	m.mu.Lock()
	defer m.mu.Unlock()
	config, _ := m.bindingLocked(m.config.Selected)
	config.Enabled = m.config.Enabled && config.Token != ""
	return config
}

func (m *Connections) CredentialsFor(address string) (Connection, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.bindingLocked(address)
}

func (m *Connections) bindingLocked(address string) (Connection, bool) {
	for _, binding := range m.config.Devices {
		if binding.URL == address {
			if target, err := contracts.ParseTarget(address); err == nil && target.Relay {
				binding.RelayPassword = m.config.RelayPasswords[target.RelayURL]
			}
			return binding, true
		}
	}
	return Connection{}, false
}

func (m *Connections) Activate(address string) {
	m.mu.Lock()
	m.active = address
	m.mu.Unlock()
}

func (m *Connections) SelectDevice(ctx context.Context, address string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	next := m.config
	if address != "" {
		if _, ok := m.bindingLocked(address); !ok {
			return errors.New("this device has no saved pairing")
		}
		next.Selected = address
	}
	next.Enabled = address != ""
	return m.saveLocked(next)
}

func (m *Connections) saveLocked(next connectionFile) error {
	if err := m.store.Save("connection.json", next); err != nil {
		return err
	}
	m.config = next
	return nil
}

func (m *Connections) ConnectionInfo(ctx context.Context) (contracts.ConnectionInfo, error) {
	if err := ctx.Err(); err != nil {
		return contracts.ConnectionInfo{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	target := ""
	if m.config.Enabled {
		target = m.config.Selected
	}
	devices := make([]contracts.PairedConnection, 0, len(m.config.Devices))
	for _, binding := range m.config.Devices {
		devices = append(devices, contracts.PairedConnection{URL: binding.URL, Name: binding.Name})
	}
	binding, _ := m.bindingLocked(m.config.Selected)
	return contracts.ConnectionInfo{URL: m.config.Selected, Enabled: m.config.Enabled, HasToken: binding.Token != "", ActiveURL: m.active, Pending: target != m.active, Devices: devices}, nil
}

// PairDevice performs the host pairing exchange and saves the credential it
// received. The token is never logged and never returned to the UI: the saved
// connection is the only place it lives.
//
// A relay address pairs over the relay's pairing stream, which is the one route
// that accepts a device with no token yet. The host answers only POST /v1/pair
// on that stream; the code it issued is still the sole authority, and the token
// that comes back is what every later connection presents - including one saved
// against the relay address itself.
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
	if code == "" && input.RelayPassword != "" {
		return m.updateRelayPassword(ctx, address, input.RelayPassword)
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
	dial := relaydial.Direct(target)
	if target.Relay {
		target.RelayPassword = input.RelayPassword
		if target.RelayPassword == "" {
			m.mu.Lock()
			target.RelayPassword = m.config.RelayPasswords[target.RelayURL]
			m.mu.Unlock()
		}
		dial = relaydial.PairTunnel(target)
	}
	client, err := remote.NewPairingClientVia(target.Origin, dial)
	if err != nil {
		return contracts.ConnectionInfo{}, err
	}
	defer client.Close()
	if _, err := client.Pair(ctx, code, name); err != nil {
		return contracts.ConnectionInfo{}, err
	}
	token := client.DeviceToken()
	binding := Connection{URL: target.Raw, Token: token, RelayPassword: target.RelayPassword, Enabled: true, ID: target.HostID, Fingerprint: target.HostSPKI}
	if paired, err := clientForTarget(target, token); err == nil {
		exchange, cancel := context.WithTimeout(ctx, 2*time.Second)
		identity, err := paired.Identity(exchange)
		cancel()
		_ = paired.Close()
		if err == nil {
			binding.Name = identity.Name
			if !target.Relay {
				binding.ID = identity.ID
			}
		}
	}
	m.mu.Lock()
	err = m.saveBindingLocked(binding)
	m.mu.Unlock()
	if err != nil {
		return contracts.ConnectionInfo{}, err
	}
	return m.ConnectionInfo(ctx)
}

func clientForTarget(target contracts.Target, token string) (*remote.Client, error) {
	dial := relaydial.Direct(target)
	if target.Relay {
		dial = relaydial.Tunnel(target, token)
	}
	return remote.NewClientVia(target.Origin, token, dial)
}

// updateRelayPassword validates the replacement before changing the credential
// shared by this relay's saved bindings.
func (m *Connections) updateRelayPassword(ctx context.Context, address, password string) (contracts.ConnectionInfo, error) {
	target, err := contracts.ParseTarget(address)
	if err != nil {
		return contracts.ConnectionInfo{}, err
	}
	binding, ok := m.CredentialsFor(target.Raw)
	if !target.Relay || !ok {
		return contracts.ConnectionInfo{}, errors.New("a saved binding to this relay device is required")
	}
	target.RelayPassword = password
	client, err := clientForTarget(target, binding.Token)
	if err != nil {
		return contracts.ConnectionInfo{}, err
	}
	defer client.Close()
	if _, err := client.Identity(ctx); err != nil {
		return contracts.ConnectionInfo{}, err
	}
	m.mu.Lock()
	current, ok := m.bindingLocked(target.Raw)
	if !ok || current != binding {
		m.mu.Unlock()
		return contracts.ConnectionInfo{}, errors.New("the saved connection changed while checking the relay password")
	}
	binding.RelayPassword = password
	binding.Enabled = true
	err = m.saveBindingLocked(binding)
	m.mu.Unlock()
	if err != nil {
		return contracts.ConnectionInfo{}, err
	}
	return m.ConnectionInfo(ctx)
}

func (m *Connections) ConfigureConnection(ctx context.Context, input contracts.ConnectionInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !input.Enabled && input.PreserveToken {
		return m.SelectDevice(ctx, "")
	}
	target, err := contracts.ParseTarget(input.URL)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	binding := Connection{URL: target.Raw, ID: target.HostID, Fingerprint: target.HostSPKI, Token: input.Token, Enabled: input.Enabled}
	if target.Relay {
		binding.RelayPassword = input.RelayPassword
	}
	if input.PreserveToken {
		current, ok := m.bindingLocked(m.config.Selected)
		if !ok || current.URL != target.Raw {
			return errors.New("enter the token when changing the remote device")
		}
		binding = current
		binding.Enabled = input.Enabled
	}
	if len(binding.Token) < 24 {
		return errors.New("remote API token must contain at least 24 characters")
	}
	return m.saveBindingLocked(binding)
}

func (m *Connections) saveBindingLocked(binding Connection) error {
	next := m.config
	next.Devices = slices.Clone(next.Devices)
	index := slices.IndexFunc(next.Devices, func(existing Connection) bool {
		return sameDevice(existing, binding)
	})
	if index < 0 {
		next.Devices = append(next.Devices, binding)
	} else {
		next.Devices[index] = binding
	}
	if target, err := contracts.ParseTarget(binding.URL); err == nil && target.Relay && binding.RelayPassword != "" {
		passwords := make(map[string]string, len(next.RelayPasswords)+1)
		for key, value := range next.RelayPasswords {
			passwords[key] = value
		}
		passwords[target.RelayURL] = binding.RelayPassword
		next.RelayPasswords = passwords
	}
	next.Selected, next.Enabled = binding.URL, binding.Enabled
	return m.saveLocked(next)
}

// An advertised ID alone does not prove that two direct TLS peers are the same
// machine. Reuse a binding only with a matching pin or a relay-verified ID.
func sameDevice(a, b Connection) bool {
	if a.URL == b.URL {
		return true
	}
	if a.ID == "" || a.ID != b.ID {
		return false
	}
	if a.Fingerprint != "" && a.Fingerprint == b.Fingerprint {
		return true
	}
	aTarget, aErr := contracts.ParseTarget(a.URL)
	bTarget, bErr := contracts.ParseTarget(b.URL)
	return aErr == nil && bErr == nil && aTarget.Relay && bTarget.Relay
}
