package storage

import "os"

func replaceJSONRoot(root *os.Root, source, target string) error {
	return retryReplaceWindows(root.Rename, source, target)
}
