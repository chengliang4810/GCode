package main

import (
	"context"
	"errors"
	"gcode/internal/applog"
	"gcode/internal/hostauth"
	"gcode/internal/remote"
	"os"
	"strings"
	"sync"

	"gcode/internal/contracts"
	"gcode/internal/pairinvite"
	"gcode/internal/storage"
)

type desktopSharingFile struct {
	contracts.LocalSharing
	Password string `json:"relayPassword,omitempty"`
}

type desktopSharing struct {
	mu      sync.Mutex
	store   *storage.Store
	core    contracts.Service
	config  desktopSharingFile
	options desktopHostRelayOptions
	stop    func()
	issue   func() (pairinvite.Invitation, error)
	failure error
	closed  bool
}

func openDesktopSharing(store *storage.Store, core contracts.Service, flags desktopHostRelayOptions) (*desktopSharing, error) {
	sharing := &desktopSharing{store: store, core: core}
	err := store.Load("local-sharing.json", &sharing.config)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if errors.Is(err, os.ErrNotExist) {
		sharing.config.Relay = "wss://relay.yixi.top"
	}
	if flags.url != "" {
		sharing.config.LocalSharing = contracts.LocalSharing{Enabled: true, Relay: flags.url}
		sharing.config.Password = ""
		sharing.options = flags
	} else {
		sharing.options = sharingOptions(sharing.config)
	}
	sharing.failure = sharing.start()
	if sharing.failure != nil {
		applog.Printf(applog.Connection, "", "desktop sharing could not start: %v", sharing.failure)
	}
	return sharing, nil
}

func sharingOptions(saved desktopSharingFile) desktopHostRelayOptions {
	return desktopHostRelayOptions{terminalDevices: saved.TerminalDevices, autoLAN: saved.DirectAddress == "", screenDevices: saved.ScreenDevices, url: saved.Relay, directAddress: saved.DirectAddress, password: saved.Password}
}

func (s *desktopSharing) start() error {
	if !s.config.Enabled {
		return nil
	}
	if s.options.url == "" && !s.options.autoLAN {
		if _, err := pairinvite.DirectAddress(s.options.directAddress); err != nil {
			return err
		}
	}
	var err error
	s.stop, s.issue, err = startDesktopSharing(context.Background(), s.store.ConfigDirectory(), s.core, s.options)
	return err
}

func (s *desktopSharing) Settings() contracts.LocalSharing {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.config.LocalSharing
}

func (s *desktopSharing) Configure(input contracts.LocalSharingInput) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("desktop sharing is shutting down")
	}
	next := desktopSharingFile{LocalSharing: input.LocalSharing}
	next.Relay = strings.TrimSpace(next.Relay)
	next.DirectAddress = strings.TrimSpace(next.DirectAddress)
	if next.Relay != "" {
		target, err := contracts.ParseTarget(next.Relay + "#desktop")
		if err != nil || !target.Relay || !strings.HasPrefix(target.RelayURL, "wss://") || strings.Contains(next.Relay, "#") {
			return errors.New("enter a WSS relay address without a device ID")
		}
		next.Relay = target.RelayURL
		if next.DirectAddress != "" {
			endpoint, err := contracts.LANEndpoint(strings.TrimPrefix(next.DirectAddress, "https://"))
			if err != nil || !strings.HasPrefix(next.DirectAddress, "https://") {
				return contracts.TargetError("Enter a private HTTPS IP address with a port for the LAN route.")
			}
			next.DirectAddress = "https://" + endpoint.String()
		}
		if !input.ClearPassword {
			next.Password = input.Password
			if next.Password == "" && next.Relay == s.config.Relay {
				next.Password = s.config.Password
			}
		}
	} else if next.DirectAddress != "" {
		address, err := pairinvite.DirectAddress(next.DirectAddress)
		if err != nil {
			return err
		}
		next.DirectAddress = address
	}
	if len(input.Revoke) == 0 && next == s.config && s.failure == nil && s.options == sharingOptions(next) {
		return nil
	}
	previous, previousOptions := s.config, s.options
	// The same direct port may need to be rebound after applying settings.
	s.closeLocked()
	s.config, s.options = next, sharingOptions(next)
	var err error
	if len(input.Revoke) > 0 {
		var d *remote.Devices
		d, err = remote.OpenDevices(s.store.ConfigDirectory())
		if err == nil {
			for _, id := range input.Revoke {
				if err = d.Revoke(id); err != nil {
					break
				}
			}
		}
	}
	if err == nil {
		err = s.start()
	}
	if err == nil {
		err = s.store.Save("local-sharing.json", next)
	}
	if err != nil {
		s.closeLocked()
		s.config, s.options = previous, previousOptions
		// A path used only to write a fresh secret during initial CLI startup
		// should not be reopened while restoring a listener.
		s.options.pairCodeFile = ""
		s.failure = s.start()
		return errors.Join(err, s.failure)
	}
	s.failure = nil
	return nil
}

func (s *desktopSharing) Invite() (pairinvite.Invitation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failure != nil {
		return pairinvite.Invitation{}, s.failure
	}
	if s.issue == nil {
		return pairinvite.Invitation{}, pairinvite.ErrDisabled
	}
	return s.issue()
}

func (s *desktopSharing) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.closeLocked()
}

func (s *desktopSharing) closeLocked() {
	if s.stop != nil {
		s.stop()
	}
	s.stop, s.issue = nil, nil
}

func deviceAllowlist(ids string) map[string]bool {
	allowed := map[string]bool{}
	for _, id := range strings.Fields(ids) {
		allowed[id] = true
	}
	return allowed
}

func (s *desktopSharing) DeviceGrants() ([]contracts.DeviceGrant, error) {
	d, err := remote.OpenDevices(s.store.ConfigDirectory())
	if err != nil {
		return nil, err
	}
	settings := s.Settings()
	allowed := deviceAllowlist(settings.TerminalDevices)
	screens := deviceAllowlist(settings.ScreenDevices)
	var grants []contracts.DeviceGrant
	for _, device := range d.List() {
		if hostauth.Allows(device.Scope, hostauth.Control) {
			grants = append(grants, contracts.DeviceGrant{ID: device.ID, Name: device.Name, Screen: screens[device.ID], Terminal: allowed[device.ID]})
		}
	}
	return grants, nil
}
