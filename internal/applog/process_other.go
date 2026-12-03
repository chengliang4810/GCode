//go:build !windows && !linux

package applog

func readProcessUsage() (ProcessUsage, error) { return ProcessUsage{}, nil }
