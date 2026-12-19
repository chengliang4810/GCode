//go:build !windows

package storage

import (
	"os"
	"syscall"
)

const journalOpenFlags = syscall.O_NONBLOCK

func singleJournalLink(_ *os.File, info os.FileInfo) (bool, error) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Nlink == 1, nil
}
