package relay

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// ReadPassword reads the optional relay secret without putting it on the command line.
func ReadPassword(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read relay password file: %w", err)
	}
	password := strings.TrimRight(string(data), "\r\n")
	if password == "" {
		return "", errors.New("relay password file is empty")
	}
	return password, nil
}
