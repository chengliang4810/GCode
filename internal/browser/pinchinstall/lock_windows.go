package pinchinstall

import (
	"errors"
	"os"
)

func tryLock(root *os.Root) (*os.File, error) {
	// The kernel also removes the exclusive lock when the installer exits abruptly.
	const deleteOnClose = 0x04000000 // FILE_FLAG_DELETE_ON_CLOSE
	f, err := root.OpenFile(".install.lock", os.O_CREATE|os.O_EXCL|os.O_RDWR|deleteOnClose, 0600)
	if errors.Is(err, os.ErrExist) {
		return nil, nil
	}
	return f, err
}
