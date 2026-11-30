//go:build !darwin && !windows

package desktop

import "github.com/egoist/mygo"

func configureIslandWindow(window *mygo.Window) {}
