package main

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"

	"gcode/internal/applog"
	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/pairinvite"
	"gcode/internal/remote"
	"gcode/internal/storage"
)

type desktopSharingFile struct {
	contracts.LocalSharing
	desktopDeviceGrants
	Password string `json:"relayPassword,omitempty"`
}

type desktopDeviceGrants struct {
	TerminalDevices string `json:"terminalDevices,omitempty"`
	ScreenDevices   string `json:"screenDevices,omitempty"`
}

type desktopSharing struct {
	mu      sync.Mutex
	store   *storage.Store
	core    *host.Host
	config  desktopSharingFile
	options desktopHostRelayOptions
	stop    func()
	issue   func() (pairinvite.Invitation, error)
	failure error
	closed  bool
	screen  *sharedScreen
	host    *remote.Server
	changed chan struct{}
}

func openDesktopSharing(store *storage.Store, core *host.Host, flags desktopHostRelayOptions) (*desktopSharing, error) {
	sharing := &desktopSharing{store: store, core: core, changed: make(chan struct{}, 1)}
	err := store.Load("local-sharing.json", &sharing.config)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if errors.Is(err, os.ErrNotExist) {
		sharing.config.Relay = "wss://relay.yixi.top"
	}
	if flags.url != "" {
		sharing.config.Enabled = true
		sharing.config.Relay = flags.url
		sharing.config.DirectAddress = ""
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
	return desktopHostRelayOptions{autoLAN: saved.DirectAddress == "", url: saved.Relay, directAddress: saved.DirectAddress, password: saved.Password}
}

func (s *desktopSharing) start() error {
	devices, err := remote.OpenDevices(s.store.ConfigDirectory())
	if err != nil {
		return err
	}
	devices.NotifyChanges(s.changed)
	s.host = &remote.Server{Core: s.core, Devices: devices}
	if !s.config.Enabled {
		return nil
	}
	if s.options.url == "" && !s.options.autoLAN {
		if _, err := pairinvite.DirectAddress(s.options.directAddress); err != nil {
			return err
		}
	}
	devices.SetTerminalDevices(deviceAllowlist(s.config.TerminalDevices))
	s.screen = newSharedScreen(deviceAllowlist(s.config.ScreenDevices))
	s.stop, s.issue, err = startDesktopSharing(context.Background(), s.store.ConfigDirectory(), s.host, s.options, s.screen)
	return err
}

// A device switch never commits other fields in the open settings form or
// interrupts the listener, terminals and conversations already using it.
func (s *desktopSharing) SetScreenEnabled(id string, enabled bool) error {
	return s.setGrant(id, func(next *desktopDeviceGrants) {
		next.ScreenDevices = updateGrant(next.ScreenDevices, id, enabled)
	})
}

func (s *desktopSharing) SetTerminalEnabled(id string, enabled bool) error {
	return s.setGrant(id, func(next *desktopDeviceGrants) {
		next.TerminalDevices = updateGrant(next.TerminalDevices, id, enabled)
	})
}

func (s *desktopSharing) setGrant(id string, update func(*desktopDeviceGrants)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("desktop sharing is shutting down")
	}
	if s.host == nil {
		return s.failure
	}
	if !slices.ContainsFunc(s.host.Devices.List(), func(d remote.Device) bool {
		return d.ID == id && hostauth.Allows(d.Scope, hostauth.Control)
	}) {
		return errors.New("该设备未配对或没有控制权限")
	}
	next := s.config.desktopDeviceGrants
	update(&next)
	return s.saveGrants(next)
}

func updateGrant(value, id string, enabled bool) string {
	ids := strings.Fields(value)
	if enabled == slices.Contains(ids, id) {
		return value
	}
	if enabled {
		ids = append(ids, id)
	} else {
		ids = slices.DeleteFunc(ids, func(v string) bool { return v == id })
	}
	return strings.Join(ids, " ")
}

func (s *desktopSharing) saveGrants(next desktopDeviceGrants) error {
	if s.config.desktopDeviceGrants == next {
		return nil
	}
	// Command-line relay overrides belong to this process only.
	var saved desktopSharingFile
	if err := s.store.Load("local-sharing.json", &saved); errors.Is(err, os.ErrNotExist) {
		saved.Relay = "wss://relay.yixi.top"
	} else if err != nil {
		return err
	}
	saved.desktopDeviceGrants = next
	if err := s.store.Save("local-sharing.json", saved); err != nil {
		return err
	}
	if s.screen != nil {
		if s.config.ScreenDevices != next.ScreenDevices {
			s.screen.setAllowed(deviceAllowlist(next.ScreenDevices))
		}
		if s.config.TerminalDevices != next.TerminalDevices {
			s.host.Devices.SetTerminalDevices(deviceAllowlist(next.TerminalDevices))
			s.core.TerminalAccessChanged()
		}
	}
	s.config.desktopDeviceGrants = next
	return nil
}

func (s *desktopSharing) RemoveDevice(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("desktop sharing is shutting down")
	}
	if s.host == nil {
		return s.failure
	}
	// A retry may only need to finish saving the local permission lists.
	if err := s.host.RevokeDevice(id); err != nil && !errors.Is(err, remote.ErrDeviceNotFound) {
		return err
	}
	next := s.config.desktopDeviceGrants
	next.ScreenDevices = updateGrant(next.ScreenDevices, id, false)
	next.TerminalDevices = updateGrant(next.TerminalDevices, id, false)
	return s.saveGrants(next)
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
	next := desktopSharingFile{LocalSharing: input.LocalSharing, desktopDeviceGrants: s.config.desktopDeviceGrants}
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
	if next == s.config && s.failure == nil && s.options == sharingOptions(next) {
		return nil
	}
	if s.host != nil {
		if err := s.host.Devices.FlushRevocations(); err != nil {
			return err
		}
	}
	previous, previousOptions := s.config, s.options
	// The same direct port may need to be rebound after applying settings.
	s.closeLocked()
	s.config, s.options = next, sharingOptions(next)
	err := s.start()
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
	issue, failure := s.issue, s.failure
	s.mu.Unlock()
	if failure != nil {
		return pairinvite.Invitation{}, failure
	}
	if issue == nil {
		return pairinvite.Invitation{}, pairinvite.ErrDisabled
	}
	return issue()
}

func (s *desktopSharing) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.host != nil {
		if err := s.host.Devices.FlushRevocations(); err != nil {
			applog.Printf(applog.Connection, "", "could not save pending device revocations: %v", err)
		}
	}
	s.closeLocked()
}

func (s *desktopSharing) closeLocked() {
	if s.screen != nil {
		s.screen.setAllowed(nil)
		s.screen = nil
	}
	if s.stop != nil {
		s.stop()
	}
	s.stop, s.issue = nil, nil
	s.host = nil
}

func deviceAllowlist(ids string) map[string]bool {
	allowed := map[string]bool{}
	for _, id := range strings.Fields(ids) {
		allowed[id] = true
	}
	return allowed
}

func (s *desktopSharing) DeviceChanges() <-chan struct{} { return s.changed }

func (s *desktopSharing) DeviceGrants() ([]contracts.DeviceGrant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.host == nil {
		return nil, s.failure
	}
	allowed := deviceAllowlist(s.config.TerminalDevices)
	screens := deviceAllowlist(s.config.ScreenDevices)
	var grants []contracts.DeviceGrant
	for _, device := range s.host.Devices.List() {
		control := hostauth.Allows(device.Scope, hostauth.Control)
		grants = append(grants, contracts.DeviceGrant{
			ID: device.ID, Name: device.Name, Online: device.Online, CanControl: control,
			Screen: control && screens[device.ID], Terminal: control && allowed[device.ID],
		})
	}
	return grants, nil
}
