//go:build unix

package agent

import (
	"errors"
	"os"
	"syscall"
)

func checkMutationLinks(_ *os.File, info os.FileInfo) error {
	if stat, ok := info.Sys().(*syscall.Stat_t); ok && stat.Nlink > 1 {
		return errors.New("cannot atomically replace a file with multiple hard links")
	}
	return nil
}
