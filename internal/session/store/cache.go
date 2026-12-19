package store

import (
	"os"
)

type terminalOutputCache struct {
	output, ref, root string
	file              os.FileInfo
}

// Metadata validates the cache without re-reading an unchanged immutable output.
func SameCachedFile(a, b os.FileInfo) bool {
	return a != nil && b != nil && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}
