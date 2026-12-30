//go:build !darwin && !linux && !windows

package session

func readOSVersion() string { return "" }
