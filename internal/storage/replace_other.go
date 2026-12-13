//go:build !windows

package storage

import (
	"errors"
	"os"
)

func replaceJSONRoot(root *os.Root, source, target string) error {
	parent, err := root.Open(".")
	if err != nil {
		return err
	}
	if err := root.Rename(source, target); err != nil {
		return errors.Join(err, parent.Close())
	}
	// Flushing file contents does not make the replacement directory entry
	// durable. Keep the opened parent alive through rename and its fsync.
	if err := errors.Join(parent.Sync(), parent.Close()); err != nil {
		return errors.Join(ErrReplacementNotSynced, err)
	}
	return nil
}
