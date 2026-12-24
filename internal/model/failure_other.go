//go:build !windows

package model

func winsockUnavailable(error, bool) bool { return false }
