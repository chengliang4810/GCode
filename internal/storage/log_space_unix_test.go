//go:build !windows

package storage

import "golang.org/x/sys/unix"

var diskFullErrors = []error{unix.ENOSPC, unix.EDQUOT}
