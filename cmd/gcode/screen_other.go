//go:build !windows

package main

import "gcode/internal/remote"

func newSharedScreen(map[string]bool) remote.ScreenService { return nil }
