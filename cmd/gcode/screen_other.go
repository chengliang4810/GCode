//go:build !windows

package main

func newSharedScreen(allowed map[string]bool) *sharedScreen { return &sharedScreen{allowed: allowed} }
