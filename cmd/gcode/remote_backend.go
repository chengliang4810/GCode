package main

import (
	"gcode/internal/contracts"
	"gcode/internal/relaydial"
	"gcode/internal/remote"
)

// openRemoteBackend builds the backend for a saved remote connection.
//
// The saved address decides how the host is reached, not what is stored: a relay
// address (wss://relay.example:27656#host-id) gets a tunnel dialer, and every
// request then opens one relay stream and runs the host's own TLS inside it. An
// https:// address is the explicitly chosen debug path and keeps net/http's
// dialer, so a direct connection stays a plain TCP connection to the host port.
func openRemoteBackend(address, token, password string) (contracts.Service, error) {
	target, err := contracts.ParseTarget(address)
	if err != nil {
		return nil, err
	}
	dial := relaydial.Direct(target)
	if target.Relay {
		target.RelayPassword = password
		dial = relaydial.Tunnel(target, token)
	}
	return remote.NewClientVia(target.Origin, token, dial)
}
