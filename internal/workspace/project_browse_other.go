//go:build !unix

package workspace

import "os"

func OpenReadOnly(root *os.Root, name string) (*os.File, error) {
	return root.Open(name)
}
