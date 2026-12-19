//go:build !unix && !windows

package agent

import "os"

func checkMutationLinks(_ *os.File, _ os.FileInfo) error { return nil }
