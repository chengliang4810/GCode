package main

import (
	"gcode/internal/contracts"
	"gcode/internal/relaydial"
)

func openRemoteBackend(address, token, password string) (contracts.Service, error) {
	target, err := contracts.ParseTarget(address)
	if err != nil {
		return nil, err
	}
	target.RelayPassword = password
	return relaydial.NewClient(target, token)
}
