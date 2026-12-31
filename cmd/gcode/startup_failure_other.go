//go:build !windows

package main

import (
	"fmt"
	"os"
)

func showStartupFailure(message string) {
	fmt.Fprintln(os.Stderr, message)
}
