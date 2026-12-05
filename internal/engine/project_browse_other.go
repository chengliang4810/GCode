//go:build !unix

package engine

import "os"

func openWorkspaceReadFile(root *os.Root, name string) (*os.File, error) {
	return root.Open(name)
}
