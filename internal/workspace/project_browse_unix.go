//go:build unix

package workspace

import (
	"os"
	"syscall"
)

func OpenReadOnly(root *os.Root, name string) (*os.File, error) {
	// Do not block if a FIFO replaces a regular file before OpenFile.
	return root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
